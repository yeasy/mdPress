package renderer

import (
	"html/template"
	"strings"
	"unicode"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

// Each top-level chapter owns a named page. Changing the page name forces
// a page break, so nested sections must keep their parent's name.
type runningHead struct {
	Page          int
	Book, Chapter template.CSS
}

func setRunningHeads(cfg *config.BookConfig, chapters []templateChapter) {
	if !cfg.Output.Header || cfg.IsSet("style.header") || cfg.Style.Header != (config.HeaderFooterStyle{}) {
		return
	}
	m := ResolveMargins(cfg)
	line := utils.GetPageDimensions(cfg.Style.PageSize).Width - m.Left - m.Right
	if m.Top < 12 || line < 60 {
		return
	}

	// At 8.5pt an em is about 3mm. Leave a gutter between the two labels.
	em := line / 3
	book := headLabel(cfg.Book.Title, em*0.40)
	var head *runningHead
	page := 0
	for i := range chapters {
		ch := &chapters[i]
		if ch.Depth == 0 {
			page++
			label := NumberedTitle(ch.Number, ch.Title)
			if strings.EqualFold(strings.TrimSpace(label), strings.TrimSpace(cfg.Book.Title)) {
				label = ""
			}
			head = &runningHead{
				Page:    page,
				Book:    headString(book),
				Chapter: headString(headLabel(label, em*0.50)),
			}
		}
		ch.Head = head
	}
}

// Chromium's margin boxes do not clip overflowing text. Budget a full em
// for CJK and wide letters and less for ordinary Latin text.
func headLabel(s string, budget float64) string {
	s = strings.Join(strings.Fields(s), " ")
	cut := 0
	for i, r := range s {
		if budget >= 1 {
			cut = i // Leave room for the ellipsis.
		}
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case r == ' ':
			budget -= 0.3
		case r < 128 && r != 'm' && (unicode.IsLower(r) || unicode.IsDigit(r)):
			budget -= 0.6
		case r >= 'A' && r <= 'Z' && r != 'W' && r != 'M':
			budget -= 0.8
		default:
			budget--
		}
		if budget < 0 {
			// Prefer the preceding word boundary if most of the label
			// survives. Long identifiers and CJK can still break mid-run.
			if s[cut] < 128 && s[cut] != ' ' {
				if space := strings.LastIndexByte(s[:cut], ' '); space > cut/2 {
					cut = space
				}
			}
			return strings.TrimSpace(s[:cut]) + "…"
		}
	}
	return s
}

// A quoted CSS template slot is also URL-filtered by html/template, so
// "Chapter 1: Introduction" would become "#ZgotmplZ". Emit a complete
// string token instead. headLabel already normalized newlines and tabs.
var headEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "<", `\3c `, "\x00", "�")

func headString(label string) template.CSS {
	return template.CSS(`"` + headEscape.Replace(label) + `"`)
}
