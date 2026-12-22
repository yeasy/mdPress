package linkrewrite

import (
	"strings"
	"testing"
)

func TestLinkFigureReferences(t *testing.T) {
	first := `<h2 id="a">图1-1 标题不链接</h2>` +
		`<p data-mdpress-inline="ab:1:2">再看图1-1。也见<strong>表 1-2</strong>、图2-1和图9-9，<code>图1-1</code>，<a href="x.html">图1-1</a>。</p>` +
		`<div class="mermaid">图1-1</div>` +
		`<p class="caption" data-mdpress-inline="ab:3:4"><em>图1-1 两张交易表</em></p>` +
		`<p class="caption">表 1-2 对比</p>`
	second := `<p>See Figure 2.1 and Table 7, not Figures 2.1 or Figure 2.1a. 回看图1-1。</p>` +
		`<p class="caption">图2-1 流水线</p><p class="caption"><strong>Figure 2.1</strong> Pipeline</p><p class="caption">Table 7 Results</p>`
	got := linkFigures([]string{first, second}, []string{"01/one.html", "02/two.html"})

	for _, want := range []string{
		`<h2 id="a">图1-1 标题不链接</h2>`,
		`再看<a class="figure-ref" href="#fig-1-1">图1-1</a>。`,
		`<strong><a class="figure-ref" href="#tab-1-2">表 1-2</a></strong>`,
		`<a class="figure-ref" href="../02/two.html#fig-2-1">图2-1</a>和图9-9`,
		`<code>图1-1</code>`, `<a href="x.html">图1-1</a>`, `<div class="mermaid">图1-1</div>`,
		`<p class="caption" id="fig-1-1" data-mdpress-inline="ab:3:4"><em>图1-1 两张交易表</em></p>`,
		`<p class="caption" id="tab-1-2">表 1-2 对比</p>`,
	} {
		if !strings.Contains(got[0], want) {
			t.Errorf("first chapter lacks %s\n%s", want, got[0])
		}
	}
	for _, want := range []string{
		`See <a class="figure-ref" href="#fig-2-1">Figure 2.1</a> and <a class="figure-ref" href="#tab-7">Table 7</a>, not Figures 2.1 or Figure 2.1a.`,
		`回看<a class="figure-ref" href="../01/one.html#fig-1-1">图1-1</a>。`,
		`<p class="caption" id="fig-2-1">图2-1 流水线</p><p class="caption"><strong>Figure 2.1</strong> Pipeline</p>`,
	} {
		if !strings.Contains(got[1], want) {
			t.Errorf("second chapter lacks %s\n%s", want, got[1])
		}
	}

	// In one shared document only a chapter's own captions are targets, and
	// a number two chapters both use is nobody's.
	single := linkFigures([]string{`<p>图1 与图2</p><p class="caption">图1 甲</p>`, `<p>图1</p><p class="caption">图2 乙</p>`,
		`<p>图1</p><p class="caption">图1 丙</p>`, `<p>图1 图2</p>`}, nil)
	if single[0] != `<p><a class="figure-ref" href="#fig-1">图1</a> 与图2</p><p class="caption" id="fig-1">图1 甲</p>` ||
		single[1] != `<p>图1</p><p class="caption" id="fig-2">图2 乙</p>` || single[3] != `<p>图1 图2</p>` {
		t.Errorf("single document: %q", single)
	}
	plain := []string{`<p>No figures here, 图 without a number.</p>`}
	if got := linkFigures(plain, nil); got[0] != plain[0] {
		t.Errorf("plain text changed: %s", got[0])
	}
}

func linkFigures(contents, pages []string) []string {
	figures := FindFigures(contents, pages)
	out := make([]string, len(contents))
	for i := range contents {
		out[i] = figures.Link(i, contents[i])
	}
	return out
}
