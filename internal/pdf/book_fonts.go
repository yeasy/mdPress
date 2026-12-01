package pdf

import (
	"embed"
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"
)

const bookFontURLPrefix = "/__mdpress_fonts/"

//go:embed fonts/*.woff2
var bundledBookFonts embed.FS

// WithBookFonts serves mdPress's bundled typefaces to documents rendered by
// Generate. The document opts in to using the faces with its own stylesheet.
func WithBookFonts() GeneratorOption {
	return func(g *Generator) { g.bookFonts = true }
}

func serveBookFont(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !strings.HasSuffix(name, ".woff2") || strings.ContainsRune(name, '/') {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/woff2")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFileFS(w, r, bundledBookFonts, "fonts/"+name)
}

var bookFontURL = regexp.MustCompile(`url\("` + bookFontURLPrefix + `[a-z0-9-]+\.woff2"\)`)

// inlineBookFontURLs replaces the bundled font sources when the loopback
// listener cannot be started and Chrome has to print from a temporary file.
func inlineBookFontURLs(html string) string {
	const urlStart = `url("` + bookFontURLPrefix
	const urlEnd = `")`
	return bookFontURL.ReplaceAllStringFunc(html, func(source string) string {
		name := source[len(urlStart) : len(source)-len(urlEnd)]
		font, err := bundledBookFonts.ReadFile("fonts/" + name)
		if err != nil {
			return source
		}
		return `url("data:font/woff2;base64,` + base64.StdEncoding.EncodeToString(font) + urlEnd
	})
}
