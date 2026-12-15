package pdf

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadmeCover(t *testing.T) {
	root := t.TempDir()
	write := func(name string, w, h int) {
		t.Helper()
		target := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	write("en/cover.png", 90, 120)
	write("_images/open-source-cover.png", 90, 120)
	write("画 册.png", 90, 220)
	const prefix = "<p>Before &amp; after</p>"
	const suffix = `<p><img src="/__mdpress_assets/printed.jpg" alt="Printed edition cover"></p>`
	for _, tc := range []struct{ name, title, markup, want string }{
		{"English", "AI for Beginners", `<p><img alt="Cover of AI for Beginners" src="/__mdpress_assets/en/cover.png" width="210"></p>`, "cover"},
		{"Docker", "Docker 从入门到实践", `<img src="/__mdpress_assets/_images/open-source-cover.png" alt="《Docker 从入门到实践》开源版封面">`, "cover"},
		{"linked", "AI & ML", `<p><a href="https://example.org/">
<img src="/__mdpress_assets/en/cover.png" alt="AI &amp; ML cover" />
</a></p>`, "cover"},
		{"nonstandard filename", "示例", `<img src="/__mdpress_assets/%E7%94%BB%20%E5%86%8C.png" alt="示例封面">`, "contain"},
		{"unrelated", "Example", `<img src="/__mdpress_assets/en/cover.png" alt="Example diagram">`, ""},
		{"print edition", "Docker Practice", `<img src="/__mdpress_assets/%E7%94%BB%20%E5%86%8C.png" alt="Cover of Docker Container Technology in Action">`, ""},
		{"remote", "Example", `<img src="https://example.org/cover.png" alt="Example cover">`, ""},
		{"data", "Example", `<img src="data:image/png;base64,abc" alt="Example cover">`, ""},
		{"missing", "Example", `<img src="/__mdpress_assets/missing.png" alt="Example cover">`, ""},
		{"traversal", "Example", `<img src="/__mdpress_assets/%2E%2E/en/cover.png" alt="Example cover">`, ""},
		{"encoded markup", "Example", `<pre>&lt;img src="/__mdpress_assets/en/cover.png" alt="Example cover"&gt;</pre>`, ""},
		{"SVG", "Example", `<svg><text>Example cover</text></svg>`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := prefix + tc.markup + suffix
			art, remaining := ReadmeCover(original, root, tc.title, "A4")
			if tc.want == "" {
				if art != "" || remaining != original {
					t.Fatalf("unexpected cover %q or edited body %q", art, remaining)
				}
				return
			}
			if !strings.Contains(art, "object-fit:"+tc.want) || strings.Contains(art, "210") || remaining != prefix+suffix {
				t.Errorf("got %s and %s", art, remaining)
			}
			if tc.name == "linked" && (!strings.Contains(art, `href="https://example.org/"`) || !strings.Contains(art, "AI &amp; ML cover")) {
				t.Errorf("lost link or alt: %s", art)
			}
		})
	}
}
