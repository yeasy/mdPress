package pdf

import (
	"fmt"
	"image"
	_ "image/jpeg" // Decode only dimensions of local cover art.
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/yeasy/mdpress/pkg/utils"
)

var coverLabel = regexp.MustCompile(`(?i)\bcover\b|封面`)

// ReadmeCover moves a book's own labeled front cover from its introductory
// chapter to the first sheet. Only inspect images already resolved by the PDF
// asset pass. A README can also contain badges, diagrams and other books.
func ReadmeCover(body, root, title, pageSize string) (art, remaining string) {
	z := html.NewTokenizer(strings.NewReader(body))
	offset := 0
	linkStart := -1
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return "", body
		}
		start := offset
		offset += len(z.Raw())
		if kind == html.TextToken && linkStart >= 0 && strings.TrimSpace(body[start:offset]) == "" {
			continue
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			linkStart = -1
			continue
		}
		tag := z.Token()
		if tag.Data == "a" {
			linkStart = start
			continue
		}
		if tag.Data != "img" {
			linkStart = -1
			continue
		}
		var src, alt string
		for _, attr := range tag.Attr {
			switch attr.Key {
			case "src":
				src = attr.Val
			case "alt":
				alt = attr.Val
			}
		}
		fit := coverImageFit(src, alt, root, title, pageSize)
		if fit == "" {
			linkStart = -1
			continue
		}
		art = fmt.Sprintf(`<img src="%s" alt="%s" style="width:100%%;height:100%%;max-height:none;object-fit:%s">`, html.EscapeString(src), html.EscapeString(alt), fit)
		// Preserve a cover-only link, but leave neighboring links and text
		// intact. Splice the original bytes rather than reserializing the book.
		if linkStart >= 0 {
			tail := strings.TrimLeft(body[offset:], " \t\n\r")
			if strings.HasPrefix(tail, "</a>") {
				art = body[linkStart:start] + art + "</a>"
				start = linkStart
				offset = len(body) - len(tail) + len("</a>")
			}
		}
		if strings.HasSuffix(body[:start], "<p>") && strings.HasPrefix(body[offset:], "</p>") {
			start -= len("<p>")
			offset += len("</p>")
		}
		return art, body[:start] + body[offset:]
	}
}

func coverImageFit(src, alt, root, title, pageSize string) string {
	rel, ok := strings.CutPrefix(src, AssetURLPrefix)
	if !ok || !coverLabel.MatchString(alt) {
		return ""
	}
	rel, err := url.PathUnescape(rel)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	// A custom filename is unambiguous when the label names this book.
	name := strings.ToLower(filepath.Base(rel))
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if stem != "cover" && stem != "封面" && (title == "" || !strings.Contains(strings.ToLower(alt), strings.ToLower(title))) {
		return ""
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return ""
	}
	file, ok := resolveAssetPath(abs, rel)
	if !ok {
		return ""
	}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".jpg", ".jpeg", ".png":
	default:
		return ""
	}
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	size, _, err := image.DecodeConfig(f)
	if err != nil || size.Width <= 0 || size.Height <= 0 {
		return ""
	}
	// Trim at most 3.5% from either edge (a 3:4 front on A4 loses 2.9%).
	// Show the whole image when fitting it to the sheet would cut off more.
	page := utils.GetPageDimensions(pageSize)
	ratio := float64(size.Width) * page.Height / (float64(size.Height) * page.Width)
	if ratio < 0.93 || ratio > 1/0.93 {
		return "contain"
	}
	return "cover"
}
