package attachment

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRewriteDownloads(t *testing.T) {
	root := t.TempDir()
	for name, value := range map[string]string{
		".gitbook/assets/check list.csv": "original",
		"manual/menu.pdf":                "original PDF",
		"static/manual/menu.pdf":         "published PDF",
		"static/kits/form.xlsx":          "spreadsheet",
		"static/install.dmg":             "disk image",
		"private.exe":                    "unpublished",
		".private/record.txt":            "private",
	} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ format, ref, content, problem string }{
		{"html", "../.gitbook/assets/check%20list.csv", "original", ""},
		{"html", "menu.pdf", "published PDF", ""},
		{"epub", "/kits/form.xlsx", "spreadsheet", ""},
		{"site", "../install.dmg", "disk image", ""},
		{"html", "../install.dmg", "", "HTTPS"},
		{"site", "../private.exe", "", "static/"},
		{"site", "../.private/record.txt", "", "public file"},
		{"epub", "../../outside.pdf", "", "inside the book"},
		{"html", "missing.csv", "", "missing.csv"},
	} {
		t.Run(tc.format+"/"+tc.ref, func(t *testing.T) {
			var got string
			_, err := Rewrite(`<a href="`+tc.ref+`">link</a>`, root, "manual", tc.format, func(f File) (string, error) {
				data, readErr := f.Bytes()
				got = string(data)
				return "result", readErr
			})
			if tc.problem != "" {
				if err == nil || !strings.Contains(err.Error(), tc.problem) {
					t.Fatalf("error = %v, want %q", err, tc.problem)
				}
				return
			}
			if err != nil || got != tc.content {
				t.Fatalf("bytes = %q; err = %v", got, err)
			}
		})
	}

	body := `<pre><code>&lt;a href="missing.csv"&gt;</code></pre>
<a href="other.html?q=x#part">page</a> <a href="https://host/sample.pdf">external</a>
<a href='/kits/form.xlsx'>deployment</a> <a href="route.php">application route</a>`
	got, err := Rewrite(body, root, "manual", "site", nil)
	if err != nil || got != body {
		t.Fatalf("unrelated links changed: %q, %v", got, err)
	}
	got, err = Rewrite(`<a class='x' href='menu.pdf' download="custom.pdf">save</a>`, root, "manual", "html", Inline)
	if err != nil || !strings.Contains(got, base64.StdEncoding.EncodeToString([]byte("published PDF"))) || !strings.Contains(got, `download="custom.pdf"`) {
		t.Fatalf("standalone download = %q, %v", got, err)
	}
}

func TestEmbeddingLimitDoesNotRestrictSites(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "large.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxEmbeddedBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"site", "html", "epub"} {
		_, err := Rewrite(`<a href="large.zip">download</a>`, root, ".", format, nil)
		if (err == nil) != (format == "site") {
			t.Errorf("%s: err = %v", format, err)
		}
	}
}

func TestAttachmentSymlinkCannotLeaveBook(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "private.csv")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "checklist.csv")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	for _, format := range []string{"site", "html", "epub"} {
		_, err := Rewrite(`<a href="checklist.csv">download</a>`, root, ".", format, func(File) (string, error) {
			t.Fatal("source outside book reached the format publisher")
			return "", nil
		})
		if err == nil {
			t.Errorf("%s: expected a diagnostic", format)
		}
	}
}
