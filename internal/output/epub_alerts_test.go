package output

import (
	"strings"
	"testing"
)

// GFM callouts are classed markup; without the shared palette in style.css
// they rendered as plain paragraphs in every reading system.
func TestEpubStylesheetStylesCalloutsOnlyWhenUsed(t *testing.T) {
	with := NewEpubGenerator(EpubMeta{Title: "T"})
	with.AddChapter(EpubChapter{Title: "A", ID: "a", Filename: "a.xhtml",
		HTML: `<div class="alert alert-note"><p class="alert-title">Note</p><p>x</p></div>`})
	css := with.stylesheet()
	if !strings.Contains(css, ".alert-note {") {
		t.Errorf("style.css lacks callout rules for a book that uses them")
	}
	if !strings.Contains(css, ".alert { color: inherit; background: transparent;") {
		t.Error("let the reader set callout ink and paper together in night mode")
	}
	if strings.Contains(css, "data-theme") {
		t.Errorf("style.css carries dark-mode rules the reading system never triggers")
	}

	without := NewEpubGenerator(EpubMeta{Title: "T"})
	without.AddChapter(EpubChapter{Title: "A", ID: "a", Filename: "a.xhtml", HTML: "<p>x</p>"})
	if strings.Contains(without.stylesheet(), ".alert-note") {
		t.Errorf("style.css carries callout rules for a book without callouts")
	}
}
