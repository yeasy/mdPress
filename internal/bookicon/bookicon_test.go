package bookicon

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestEmojiStaysWithItsBook(t *testing.T) {
	if Emoji("书") != Emoji(" 书 ") {
		t.Error("a book has two emoji")
	}
	seen := map[string]bool{}
	for _, title := range []string{"Docker", "区块链", "Go", "提示词", "Rust", "手册", "Release", "安全"} {
		seen[Emoji(title)] = true
	}
	if len(seen) < 5 {
		t.Errorf("eight books share %d emoji", len(seen))
	}
}

// The icon is cut where the color is, not from the middle of the cover, and
// its corners are round.
func TestFromFileCutsTheColorfulPart(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 300, 400))
	draw.Draw(cover, cover.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(cover, image.Rect(20, 30, 220, 60), image.Black, image.Point{}, draw.Src) // the title
	draw.Draw(cover, image.Rect(120, 220, 270, 370), image.NewUniform(color.RGBA{200, 30, 30, 255}), image.Point{}, draw.Src)
	for name, encode := range map[string]func(*bytes.Buffer) error{
		"cover.png": func(b *bytes.Buffer) error { return png.Encode(b, cover) },
		"cover.jpg": func(b *bytes.Buffer) error { return jpeg.Encode(b, cover, nil) },
	} {
		var data bytes.Buffer
		if err := encode(&data); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(file, data.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		icon, err := FromFile(file)
		if err != nil || icon.Type != "image/png" {
			t.Fatalf("%s: %v %v", name, icon.Type, err)
		}
		drawn, err := png.Decode(bytes.NewReader(icon.Data))
		if err != nil || drawn.Bounds() != image.Rect(0, 0, side, side) {
			t.Fatalf("%s: %v", name, err)
		}
		red := 0
		for y := range side {
			for x := range side {
				if r, g, _, _ := drawn.At(x, y).RGBA(); r > 0x8000 && g < 0x6000 {
					red++
				}
			}
		}
		if red < side*side*3/4 {
			t.Errorf("%s: only %d of %d pixels show the picture", name, red, side*side)
		}
		if _, _, _, a := drawn.At(0, 0).RGBA(); a != 0 {
			t.Errorf("%s: the corner is not cut", name)
		}
	}
}

func TestFromFileRefuses(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"cover.png": "no picture", "cover.txt": "x"} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := FromFile(file); err == nil {
			t.Errorf("%s made an icon", name)
		}
	}
	if _, err := FromFile(filepath.Join(dir, "none.png")); err == nil {
		t.Error("a missing cover made an icon")
	}
}

func TestCover(t *testing.T) {
	for _, test := range []struct{ name, readme, file, want string }{
		{"a file called cover", "", "cover.jpg", "cover.jpg"},
		{"an image tag", `<a href="x"><img src="_images/cover.jpg" width="210" alt="手册封面"></a>`, "_images/cover.jpg", "_images/cover.jpg"},
		{"Markdown", "![Cover](./art/cover.png)", "art/cover.png", "art/cover.png"},
		{"another name, labeled with the title", "![手册 封面](art/front.png)", "art/front.png", "art/front.png"},
		{"another book's cover", "![别的书 封面](art/other.png)", "art/other.png", ""},
		{"no label", "![Logo](art/cover.png)", "art/cover.png", ""},
		{"a missing file", "![Cover](art/cover.png)", "", ""},
		{"outside the book", "![Cover](../cover.png)", "", ""},
		{"on the web", "![Cover](https://example.com/cover.png)", "", ""},
	} {
		dir := filepath.Join(t.TempDir(), "book")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write := func(name, text string) {
			file := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write("../cover.png", "x")
		write("README.md", "# 手册\n\n"+test.readme+"\n")
		if test.file != "" {
			write(test.file, "x")
		}
		got := Cover(dir, dir, "", "手册")
		if got != "" {
			got = below(t, dir, got)
		}
		if got != test.want {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
}

func TestCoverIgnoresWorkingReadme(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"README.md":   "---\nsource: ai-answer\n---\n![Public Cover](private.png)\n",
		"private.png": "picture",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := Cover(dir, dir, "", "Public"); got != "" {
		t.Fatalf("private picture became book cover: %q", got)
	}
	if got := Cover(dir, dir, "private.png", "Public"); got == "" {
		t.Fatal("explicitly configured picture must still work")
	}
}

func below(t *testing.T, dir, file string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(real, file)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(rel)
}

// One language of a book may show a cover from the folder of all languages.
// The configured cover comes before any other.
func TestCoverOfALanguage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "cn")
	for name, text := range map[string]string{
		"_images/cover-cn.png": "x", "cn/front.png": "x",
		"cn/README.md": `<img src="../_images/cover-cn.png" alt="手册封面">`,
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := Cover(dir, root, "", "手册"); got == "" || below(t, root, got) != "_images/cover-cn.png" {
		t.Errorf("the shared cover: %q", got)
	}
	if got := Cover(dir, dir, "", "手册"); got != "" {
		t.Errorf("a book of its own reads %q outside its folder", got)
	}
	if got := Cover(dir, root, "front.png", "手册"); got == "" || below(t, root, got) != "cn/front.png" {
		t.Errorf("the configured cover: %q", got)
	}
	for _, ref := range []string{"https://example.com/cover.png", "../_images/cover-cn.png", "none.png"} {
		if got := Cover(dir, root, ref, "手册"); got != "" {
			t.Errorf("configured %s: %q", ref, got)
		}
	}
}
