package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only .svg and extensionless files are sniffed for inlining; a raster
// extension is trusted without reading the file.
func TestTryInlineCJKSVGOnlySniffsSVGOrNoExtension(t *testing.T) {
	dir := t.TempDir()
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="80"><text>中文</text></svg>`)
	for name, inlined := range map[string]bool{
		"badge.svg":  true,
		"badge.SVG":  true,
		"badge":      true,
		"badge.png":  false,
		"badge.jpeg": false,
		"badge.webp": false,
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, svg, 0o644); err != nil {
			t.Fatal(err)
		}
		out := tryInlineCJKSVG(path, `<img src="`+name+`">`)
		if got := strings.Contains(out, "<svg"); got != inlined {
			t.Errorf("%s: inlined = %v, want %v", name, got, inlined)
		}
	}
}
