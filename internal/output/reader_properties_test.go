package output

import (
	"strings"
	"testing"
)

func TestReaderPropertiesHTMLEscapesAndMarksKinds(t *testing.T) {
	got := readerPropertiesHTML("---\ndate: 2026-12-06\ntags: [AI, \"<b>x</b>\"]\nsummary: a & b\n---\nBody", "属性")
	for _, want := range []string{
		`<details class="page-properties" open contenteditable="false"><summary>属性</summary>`,
		`data-kind="date"><dt>date</dt><dd><time>2026-12-06</time></dd>`,
		`<span class="page-property-chip">AI</span><span class="page-property-chip">&lt;b&gt;x&lt;/b&gt;</span>`,
		`data-kind="text"><dt>summary</dt><dd>a &amp; b</dd>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("properties HTML missing %q in\n%s", want, got)
		}
	}
	if readerPropertiesHTML("# No front matter", "Properties") != "" {
		t.Error("a page without front matter got a properties card")
	}
}

func TestWithReaderPropertiesSitsUnderTheTitle(t *testing.T) {
	card := `<details class="page-properties"></details>`
	if got := withReaderProperties("\n<h1 id=\"t\">Title</h1>\n<p>Body</p>", card, true); got != "\n<h1 id=\"t\">Title</h1>"+card+"\n<p>Body</p>" {
		t.Errorf("leading heading: got %q", got)
	}
	if got := withReaderProperties("<p>Body</p>", card, false); got != card+"<p>Body</p>" {
		t.Errorf("template heading: got %q", got)
	}
	if got := withReaderProperties("<p>Body</p>", "", false); got != "<p>Body</p>" {
		t.Errorf("no properties: got %q", got)
	}
}
