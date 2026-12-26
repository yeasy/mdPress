package assets

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// book lays out a book root with a chapter directory and a file outside the
// root, and returns the root, the chapter directory and the outside file.
func book(t *testing.T) (root, chapterDir, outside string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "book")
	chapterDir = filepath.Join(root, "ch")
	for _, dir := range []string{chapterDir, filepath.Join(root, "assets")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	outside = filepath.Join(base, "secret.png")
	for _, file := range []string{
		filepath.Join(chapterDir, "ok.png"),
		filepath.Join(chapterDir, "pic two.png"),
		filepath.Join(root, "assets", "shared.png"),
		outside,
	} {
		if err := os.WriteFile(file, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, chapterDir, outside
}

func TestResolve(t *testing.T) {
	root, chapterDir, _ := book(t)
	for _, tt := range []struct {
		name, root, chapterDir, src string
		want                        string
		err                         error
	}{
		{"beside the chapter", root, chapterDir, "ok.png", filepath.Join(chapterDir, "ok.png"), nil},
		{"decoded name with a space", root, chapterDir, Decode("pic%20two.png"), filepath.Join(chapterDir, "pic two.png"), nil},
		{"shared folder above the chapter", root, chapterDir, "../assets/shared.png", filepath.Join(root, "assets", "shared.png"), nil},
		{"chapter directory relative to the root", root, "ch", "ok.png", filepath.Join(chapterDir, "ok.png"), nil},
		{"root defaults to the chapter directory", "", chapterDir, "../assets/shared.png", "", ErrOutsideRoot},
		{"missing", root, chapterDir, "missing.png", "", ErrNotFound},
		{"leaves the root", root, chapterDir, "../../secret.png", "", ErrOutsideRoot},
		{"absolute", root, chapterDir, filepath.Join(chapterDir, "ok.png"), "", ErrRooted},
		{"site root", root, chapterDir, "/assets/shared.png", "", ErrRooted},
		{"drive letter", root, chapterDir, `C:\x.png`, "", ErrRooted},
		{"UNC", root, chapterDir, `\\server\share\x.png`, "", ErrRooted},
		{"backslash root", root, chapterDir, `\assets\x.png`, "", ErrRooted},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.root, "", tt.chapterDir, tt.src)
			if !errors.Is(err, tt.err) || got != tt.want {
				t.Errorf("Resolve(%q, %q, %q) = %q, %v; want %q, %v", tt.root, tt.chapterDir, tt.src, got, err, tt.want, tt.err)
			}
			if err != nil && !Unresolved(err) {
				t.Errorf("Unresolved(%v) = false", err)
			}
		})
	}
}

// A reference that names nothing beside the chapter is looked up from the
// book's own directory, under the same bounds.
func TestResolveFromTheBookDirectory(t *testing.T) {
	root, chapterDir, _ := book(t)
	if err := os.WriteFile(filepath.Join(root, "ok.png"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, root, bookDir, src, want string
		err                            error
	}{
		{"from the book", root, root, "assets/shared.png", filepath.Join(root, "assets", "shared.png"), nil},
		{"beside the chapter first", root, root, "ok.png", filepath.Join(chapterDir, "ok.png"), nil},
		{"in neither place", root, root, "assets/missing.png", "", ErrNotFound},
		{"no way out of the root", root, root, "../secret.png", "", ErrNotFound},
		{"a wider root stays out of reach", filepath.Dir(root), root, "secret.png", "", ErrNotFound},
		{"no book directory", root, "", "assets/shared.png", "", ErrNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.root, tt.bookDir, chapterDir, tt.src)
			if !errors.Is(err, tt.err) || got != tt.want {
				t.Errorf("Resolve(%q) = %q, %v; want %q, %v", tt.src, got, err, tt.want, tt.err)
			}
		})
	}
}

// A link inside the book that points out of it must not publish the file it
// points at, whether it links the file itself or a directory above it.
func TestResolveRefusesSymlinksOutOfTheRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	root, chapterDir, outside := book(t)
	if err := os.Symlink(outside, filepath.Join(chapterDir, "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(chapterDir, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "assets"), filepath.Join(chapterDir, "inside")); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"link.png", "elsewhere/secret.png", "elsewhere/missing.png"} {
		if got, err := Resolve(root, "", chapterDir, src); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("Resolve(%q) = %q, %v; want ErrOutsideRoot", src, got, err)
		}
	}
	// A link that stays inside the root is followed, and the result keeps
	// the spelling the chapter used.
	want := filepath.Join(chapterDir, "inside", "shared.png")
	if got, err := Resolve(root, "", chapterDir, "inside/shared.png"); err != nil || got != want {
		t.Errorf("Resolve(inside/shared.png) = %q, %v; want %q", got, err, want)
	}
}

// A book reached through a linked directory still resolves its own files.
func TestResolveThroughALinkedRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	root, _, _ := book(t)
	linked := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(root, linked); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(linked, "ch", "ok.png")
	if got, err := Resolve(linked, "", filepath.Join(linked, "ch"), "ok.png"); err != nil || got != want {
		t.Errorf("Resolve = %q, %v; want %q", got, err, want)
	}
}

func TestIsRooted(t *testing.T) {
	for src, want := range map[string]bool{
		"":             false,
		"x.png":        false,
		"../x.png":     false,
		"/x.png":       true,
		`\x.png`:       true,
		`\\host\x.png`: true,
		"C:x.png":      true,
		"c:/x.png":     true,
		"1:x.png":      false,
		// Drive-relative on Windows, so never chapter-relative anywhere.
		"a:b/logo.png": true,
		// A colon later in the name is an ordinary character.
		"shot 10:14.png": false,
	} {
		if got := IsRooted(src); got != want {
			t.Errorf("IsRooted(%q) = %v, want %v", src, got, want)
		}
	}
}

func TestDecode(t *testing.T) {
	for src, want := range map[string]string{
		"pic%20two.png": "pic two.png",
		"100%.png":      "100%.png",
		"plain.png":     "plain.png",
	} {
		if got := Decode(src); got != want {
			t.Errorf("Decode(%q) = %q, want %q", src, got, want)
		}
	}
}
