package crossref

import (
	"strings"
	"testing"

	"github.com/yeasy/mdpress/pkg/utils"
)

// TestNewResolver tests creating a new resolver
func TestNewResolver(t *testing.T) {
	r := NewResolver()
	if r == nil {
		t.Fatal("NewResolver returned nil")
	}
	refs := r.GetAllReferences()
	if len(refs) != 0 {
		t.Errorf("new resolver should have no references, got %d", len(refs))
	}
}

// TestRegisterFigure tests registering figure references
func TestRegisterFigure(t *testing.T) {
	r := NewResolver()

	n1 := r.RegisterFigure("fig1", "第一张图")
	if n1 != 1 {
		t.Errorf("first figure number should be 1, got %d", n1)
	}

	n2 := r.RegisterFigure("fig2", "第二张图")
	if n2 != 2 {
		t.Errorf("second figure number should be 2, got %d", n2)
	}

	// Re-registering the same ID should return the same number
	n1again := r.RegisterFigure("fig1", "重复注册")
	if n1again != 1 {
		t.Errorf("re-registration should return original number 1, got %d", n1again)
	}
}

// TestRegisterTable tests registering table references
func TestRegisterTable(t *testing.T) {
	r := NewResolver()

	n1 := r.RegisterTable("tab1", "表格一")
	n2 := r.RegisterTable("tab2", "表格二")

	if n1 != 1 || n2 != 2 {
		t.Errorf("table numbering error: got %d, %d, want 1, 2", n1, n2)
	}
}

// TestRegisterSection tests registering section references
func TestRegisterSection(t *testing.T) {
	r := NewResolver()
	r.RegisterSection("intro", "简介", 1)
	r.RegisterSection("background", "背景", 2)
	r.RegisterSection("details", "细节", 2)

	ref, err := r.Resolve("intro")
	if err != nil {
		t.Fatalf("failed to resolve 'intro': %v", err)
	}
	if ref.Type != typeSection {
		t.Errorf("wrong reference type: got %v, want %v", ref.Type, typeSection)
	}
}

// TestResolve tests reference resolution
func TestResolve(t *testing.T) {
	r := NewResolver()
	r.RegisterFigure("fig_arch", "架构图")
	r.RegisterTable("tab_compare", "对比表")
	r.RegisterSection("ch1", "第一章", 1)

	tests := []struct {
		id       string
		wantType referenceType
		wantErr  bool
	}{
		{"fig_arch", typeFigure, false},
		{"tab_compare", typeTable, false},
		{"ch1", typeSection, false},
		{"nonexistent", "", true},
	}

	for _, tt := range tests {
		ref, err := r.Resolve(tt.id)
		if tt.wantErr {
			if err == nil {
				t.Errorf("Resolve(%q) should return an error", tt.id)
			}
			continue
		}
		if err != nil {
			t.Errorf("Resolve(%q) returned unexpected error: %v", tt.id, err)
			continue
		}
		if ref.Type != tt.wantType {
			t.Errorf("Resolve(%q).Type = %v, want %v", tt.id, ref.Type, tt.wantType)
		}
	}
}

// TestProcessHTML tests reference replacement in HTML
func TestProcessHTML(t *testing.T) {
	r := NewResolverForLanguage("zh-CN")
	r.RegisterFigure("fig1", "示例图")
	r.RegisterTable("tab1", "示例表")

	input := "如 {{ref:fig1}} 所示，详见 {{ref:tab1}}。"
	result := r.ProcessHTML(input)

	if strings.Contains(result, "{{ref:fig1}}") {
		t.Error("figure reference was not replaced")
	}
	if strings.Contains(result, "{{ref:tab1}}") {
		t.Error("table reference was not replaced")
	}
	if !strings.Contains(result, "图1") {
		t.Error("result should contain '图1'")
	}
	if !strings.Contains(result, "表1") {
		t.Error("result should contain '表1'")
	}
	if !strings.Contains(result, `href="#fig1"`) {
		t.Error("result should contain fig1 anchor link")
	}
}

// TestProcessHTMLUnknownRef tests that unknown references are preserved
func TestProcessHTMLUnknownRef(t *testing.T) {
	r := NewResolver()
	input := "参见 {{ref:unknown_id}} 了解更多。"
	result := r.ProcessHTML(input)

	if !strings.Contains(result, "{{ref:unknown_id}}") {
		t.Error("unknown reference should preserve original placeholder")
	}
}

// TestProcessHTMLNoRefs tests HTML without references
func TestProcessHTMLNoRefs(t *testing.T) {
	r := NewResolver()
	input := "<p>这是一段普通文本，没有引用。</p>"
	result := r.ProcessHTML(input)
	if result != input {
		t.Errorf("HTML without references should not be modified: got %q", result)
	}
}

// TestAddCaptions tests adding figure and table captions
func TestAddCaptions(t *testing.T) {
	r := NewResolverForLanguage("zh-CN")
	r.RegisterFigure("fig_demo", "演示图")
	r.RegisterTable("tab_demo", "演示表")

	// Figure caption
	figHTML := `<figure id="fig_demo"><img src="demo.png"></figure>`
	result := r.AddCaptions(figHTML)
	if !strings.Contains(result, "figcaption") {
		t.Error("should add figcaption to figure")
	}
	if !strings.Contains(result, "图1") {
		t.Error("figcaption should contain '图1'")
	}

	// Table caption
	tabHTML := `<table id="tab_demo"><tr><td>data</td></tr></table>`
	result = r.AddCaptions(tabHTML)
	if !strings.Contains(result, "caption") {
		t.Error("should add caption to table")
	}
	if !strings.Contains(result, "表1") {
		t.Error("caption should contain '表1'")
	}
}

// TestAddCaptionsNoDuplicate tests that captions are not added when already present
func TestAddCaptionsNoDuplicate(t *testing.T) {
	r := NewResolver()
	r.RegisterFigure("fig1", "图一")

	html := `<figure id="fig1"><img src="a.png"><figcaption>已有标题</figcaption></figure>`
	result := r.AddCaptions(html)

	count := strings.Count(result, "figcaption")
	if count != 2 { // opening tag + closing tag
		t.Errorf("existing figcaption should be kept as-is, actual tag count %d", count)
	}
	if strings.Contains(result, "图1") {
		t.Error("should not add numbered caption when figcaption already exists")
	}
}

// TestGetAllReferences tests retrieving all references
func TestGetAllReferences(t *testing.T) {
	r := NewResolver()
	r.RegisterFigure("f1", "图1")
	r.RegisterFigure("f2", "图2")
	r.RegisterTable("t1", "表1")
	r.RegisterSection("s1", "节1", 1)

	refs := r.GetAllReferences()
	if len(refs) != 4 {
		t.Errorf("total reference count error: got %d, want 4", len(refs))
	}
}

// TestReset tests reset functionality
func TestReset(t *testing.T) {
	r := NewResolver()
	r.RegisterFigure("f1", "图1")
	r.RegisterTable("t1", "表1")
	r.RegisterSection("s1", "节1", 1)

	r.Reset()

	refs := r.GetAllReferences()
	if len(refs) != 0 {
		t.Errorf("should have no references after reset: got %d", len(refs))
	}

	// After reset, numbering should restart from 1
	n := r.RegisterFigure("f_new", "新图")
	if n != 1 {
		t.Errorf("numbering should restart from 1 after reset: got %d", n)
	}
}

// TestConcurrentAccess tests thread safety of concurrent access
func TestConcurrentAccess(t *testing.T) {
	r := NewResolver()
	done := make(chan bool, 100)

	for i := 0; i < 50; i++ {
		go func(n int) {
			r.RegisterFigure("fig_concurrent", "并发图")
			r.RegisterTable("tab_concurrent", "并发表")
			_, _ = r.Resolve("fig_concurrent")
			r.ProcessHTML("{{ref:fig_concurrent}}")
			done <- true
		}(i)
	}

	for i := 0; i < 50; i++ {
		<-done
	}

	// After all goroutines complete, verify the resolver state is consistent.
	ref, err := r.Resolve("fig_concurrent")
	if err != nil {
		t.Fatalf("fig_concurrent should be resolvable after concurrent registration: %v", err)
	}
	if ref.Title != "并发图" {
		t.Errorf("fig_concurrent title = %q, want %q", ref.Title, "并发图")
	}
	refs := r.GetAllReferences()
	if len(refs) < 2 {
		t.Errorf("expected at least 2 registered references, got %d", len(refs))
	}
}

// TestEscapeHTML tests HTML escaping
func TestEscapeHTML(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", "hello"},
		{"<script>", "&lt;script&gt;"},
		{`"quoted"`, "&quot;quoted&quot;"},
		{"a&b", "a&amp;b"},
		{"it's", "it&#39;s"},
	}

	for _, tt := range tests {
		got := utils.EscapeHTML(tt.input)
		if got != tt.want {
			t.Errorf("EscapeHTML(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

// TestSectionNumbering tests hierarchical section numbering
func TestSectionNumbering(t *testing.T) {
	r := NewResolver()
	r.RegisterSection("ch1", "第一章", 1)
	r.RegisterSection("sec1_1", "第1.1节", 2)
	r.RegisterSection("sec1_2", "第1.2节", 2)
	r.RegisterSection("ch2", "第二章", 1)
	r.RegisterSection("sec2_1", "第2.1节", 2)

	ref, err := r.Resolve("ch2")
	if err != nil {
		t.Fatalf("failed to resolve ch2: %v", err)
	}
	if ref.Number != 2 {
		t.Errorf("chapter 2 number should be 2, got %d", ref.Number)
	}

	ref, err = r.Resolve("sec2_1")
	if err != nil {
		t.Fatalf("failed to resolve sec2_1: %v", err)
	}
	if ref.Number != 1 {
		t.Errorf("section 2.1 sibling number should be 1, got %d", ref.Number)
	}
}

// TestProcessHTMLSectionRef tests that section references generate links in the section 1.2 format
func TestProcessHTMLSectionRef(t *testing.T) {
	r := NewResolver()
	r.RegisterSection("intro", "简介", 1)
	r.RegisterSection("background", "背景", 2)
	r.RegisterSection("details", "细节", 2)

	// Test section reference processing
	input := "详见 {{ref:details}} 部分。"
	result := r.ProcessHTML(input)

	// Should not contain the original placeholder
	if strings.Contains(result, "{{ref:details}}") {
		t.Error("section reference placeholder should be replaced")
	}

	// Should contain section symbol and number
	if !strings.Contains(result, "§") {
		t.Error("section reference should contain the section symbol")
	}

	// Should contain hierarchical number
	if !strings.Contains(result, "1.2") {
		t.Error("section reference should contain hierarchical number 1.2")
	}

	// Should be formatted as a link
	if !strings.Contains(result, `href="#details"`) {
		t.Error("section reference should contain anchor link")
	}

	if !strings.Contains(result, `class="ref-section"`) {
		t.Error("section reference should contain correct CSS class")
	}
}

// TestRegisterSectionDeepNesting tests 4-level deep hierarchical section numbering
func TestRegisterSectionDeepNesting(t *testing.T) {
	r := NewResolver()

	// Register 4-level nested structure
	r.RegisterSection("ch1", "第一章", 1)
	r.RegisterSection("sec1_1", "第1.1节", 2)
	r.RegisterSection("subsec1_1_1", "第1.1.1小节", 3)
	r.RegisterSection("detail1_1_1_1", "第1.1.1.1条", 4)

	r.RegisterSection("ch2", "第二章", 1)
	r.RegisterSection("sec2_1", "第2.1节", 2)
	r.RegisterSection("subsec2_1_1", "第2.1.1小节", 3)
	r.RegisterSection("detail2_1_1_1", "第2.1.1.1条", 4)

	tests := []struct {
		id      string
		wantNum string
	}{
		{"ch1", "1"},
		{"sec1_1", "1.1"},
		{"subsec1_1_1", "1.1.1"},
		{"detail1_1_1_1", "1.1.1.1"},
		{"ch2", "2"},
		{"sec2_1", "2.1"},
		{"subsec2_1_1", "2.1.1"},
		{"detail2_1_1_1", "2.1.1.1"},
	}

	for _, tt := range tests {
		ref, err := r.Resolve(tt.id)
		if err != nil {
			t.Errorf("Resolve(%q) failed: %v", tt.id, err)
			continue
		}

		if ref.NumberStr != tt.wantNum {
			t.Errorf("NumberStr for %q = %q, want %q", tt.id, ref.NumberStr, tt.wantNum)
		}

		if ref.Type != typeSection {
			t.Errorf("Type for %q = %v, want %v", tt.id, ref.Type, typeSection)
		}
	}
}

// TestRegisterDuplicateSection pins that a repeated section ID is a distinct
// heading elsewhere in the book: it is numbered like any other heading (so the
// sections after it keep their numbers), while the ID keeps resolving to its
// first registration when no chapter is given.
func TestRegisterDuplicateSection(t *testing.T) {
	r := NewResolver()

	r.RegisterSection("intro", "简介", 1)
	ref1, _ := r.Resolve("intro")

	r.RegisterSection("intro", "修改后的简介", 1)
	ref2, _ := r.Resolve("intro")

	if ref1 != ref2 || ref2.Title != "简介" || ref2.Number != 1 {
		t.Errorf("repeated ID should keep resolving to the first section, got %+v", ref2)
	}

	r.RegisterSection("ch2", "第二章", 1)
	if ref3, _ := r.Resolve("ch2"); ref3.Number != 3 {
		t.Errorf("third level-1 heading should be number 3, got %d", ref3.Number)
	}
}

// TestAddCaptionsUnregistered tests adding captions for unregistered figure/table IDs
func TestAddCaptionsUnregistered(t *testing.T) {
	r := NewResolverForLanguage("zh-CN")

	// Only register fig1, not fig2 or tab1
	r.RegisterFigure("fig1", "已注册的图")

	// HTML with both registered and unregistered IDs
	html := `
	<figure id="fig1"><img src="a.png"></figure>
	<figure id="fig_unreg"><img src="b.png"></figure>
	<table id="tab_unreg"><tr><td>data</td></tr></table>
	`

	result := r.AddCaptions(html)

	// Registered ones should be processed
	if !strings.Contains(result, "figcaption") || !strings.Contains(result, "图1") {
		t.Error("registered figure should have caption added")
	}

	// Unregistered ones should remain unchanged
	if !strings.Contains(result, `id="fig_unreg"`) {
		t.Error("unregistered figure ID should be preserved")
	}

	if !strings.Contains(result, `id="tab_unreg"`) {
		t.Error("unregistered table ID should be preserved")
	}

	// Unregistered elements should not be modified
	origCount := strings.Count(html, `<figure id="fig_unreg">`)
	resultCount := strings.Count(result, `id="fig_unreg"`)
	if origCount != resultCount {
		t.Error("unregistered figures/tables should not be modified")
	}
}

// TestResolveSearchOrder tests resolution priority (figure > table > section)
func TestResolveSearchOrder(t *testing.T) {
	r := NewResolver()

	// Register different reference types with the same ID
	id := "item"

	// Though unlikely in practice, we test Resolve search order

	// Case 1: registered as figure only
	r.Reset()
	r.RegisterFigure(id, "这是一张图")
	ref, err := r.Resolve(id)
	if err != nil || ref.Type != typeFigure {
		t.Error("should find figure reference")
	}

	// Case 2: registered as table and figure; figure should be found (higher priority)
	r.Reset()
	r.RegisterTable(id, "这是一张表")
	r.RegisterFigure(id, "这是一张图")
	ref, err = r.Resolve(id)
	if err != nil || ref.Type != typeFigure {
		t.Error("when both figure and table exist, figure should be returned first")
	}

	// Case 3: registered as section
	r.Reset()
	r.RegisterSection(id, "这是一章", 1)
	ref, err = r.Resolve(id)
	if err != nil || ref.Type != typeSection {
		t.Error("should find section reference")
	}

	// Case 4: all three types (unrealistic but tests priority); figure should be returned
	r.Reset()
	r.RegisterSection(id, "章节", 1)
	r.RegisterTable(id, "表")
	r.RegisterFigure(id, "图")
	ref, err = r.Resolve(id)
	if err != nil || ref.Type != typeFigure {
		t.Error("when all three types exist, figure should be returned first")
	}
}

// TestProcessHTMLMultipleRefs tests processing multiple different reference types in a single HTML string
func TestProcessHTMLMultipleRefs(t *testing.T) {
	r := NewResolverForLanguage("zh-CN")

	// Register different reference types
	r.RegisterFigure("fig1", "架构图")
	r.RegisterFigure("fig2", "流程图")
	r.RegisterTable("tab1", "性能对比")
	r.RegisterTable("tab2", "功能列表")
	r.RegisterSection("intro", "简介", 1)
	r.RegisterSection("method", "方法", 2)

	// HTML with multiple mixed-type references
	input := `
	<p>如 {{ref:fig1}} 所示，系统架构如下。根据 {{ref:tab1}}，性能指标如下。</p>
	<p>详见 {{ref:intro}} 和 {{ref:method}} 获取更多信息。</p>
	<p>{{ref:fig2}} 展示了流程，{{ref:tab2}} 列出了所有功能。</p>
	`

	result := r.ProcessHTML(input)

	// Verify all placeholders were replaced
	if strings.Contains(result, "{{ref:") {
		t.Error("all reference placeholders should be replaced")
	}

	// Verify each type was replaced correctly
	if !strings.Contains(result, "图1") || !strings.Contains(result, "图2") {
		t.Error("both figure references should be processed")
	}

	if !strings.Contains(result, "表1") || !strings.Contains(result, "表2") {
		t.Error("both table references should be processed")
	}

	// Sections should display hierarchical numbering
	if !strings.Contains(result, "§1") || !strings.Contains(result, "§1.1") {
		t.Error("both section references should be processed")
	}

	// Verify link structure
	if !strings.Contains(result, `href="#fig1"`) || !strings.Contains(result, `href="#fig2"`) {
		t.Error("figure references should contain correct anchors")
	}

	if !strings.Contains(result, `href="#tab1"`) || !strings.Contains(result, `href="#tab2"`) {
		t.Error("table references should contain correct anchors")
	}

	if !strings.Contains(result, `href="#intro"`) || !strings.Contains(result, `href="#method"`) {
		t.Error("section references should contain correct anchors")
	}

	// Verify CSS classes are correct
	if !strings.Contains(result, `class="ref-figure"`) {
		t.Error("figure references should contain ref-figure class")
	}

	if !strings.Contains(result, `class="ref-table"`) {
		t.Error("table references should contain ref-table class")
	}

	if !strings.Contains(result, `class="ref-section"`) {
		t.Error("section references should contain ref-section class")
	}
}

// An English book must not print Chinese labels under its figures.
func TestLabelsFollowBookLanguage(t *testing.T) {
	en := NewResolver() // defaults to the book.yaml default language, en-US
	en.RegisterFigure("fig1", "Architecture")
	en.RegisterTable("tab1", "Benchmarks")

	result := en.ProcessHTML("See {{ref:fig1}} and {{ref:tab1}}.")
	if !strings.Contains(result, ">Figure 1<") || !strings.Contains(result, ">Table 1<") {
		t.Errorf("English book should use English labels, got: %s", result)
	}
	if strings.Contains(result, "图") || strings.Contains(result, "表") {
		t.Errorf("English book should not contain Chinese labels, got: %s", result)
	}

	caption := en.AddCaptions(`<figure id="fig1"><img src="a.png"></figure>`)
	if !strings.Contains(caption, "Figure 1: Architecture") {
		t.Errorf("caption should be localized, got: %s", caption)
	}

	zh := NewResolverForLanguage("zh-CN")
	zh.RegisterFigure("fig1", "架构")
	if result := zh.ProcessHTML("见 {{ref:fig1}}。"); !strings.Contains(result, ">图1<") {
		t.Errorf("Chinese book should use Chinese labels, got: %s", result)
	}
}

// Figures and tables have to be discovered from the chapter HTML; nothing in
// the build ever called RegisterFigure/RegisterTable, so figure
// cross-references and auto-captions never worked.
func TestRegisterFromHTML(t *testing.T) {
	r := NewResolver()
	chapter := `
	<figure id="fig_arch"><img src="arch.png" alt="System architecture"></figure>
	<figure id="fig_flow"><img src="flow.png"><figcaption>Request flow</figcaption></figure>
	<table id="tab_bench"><tr><td>1</td></tr></table>
	`
	r.RegisterFromHTML(chapter)

	fig, err := r.Resolve("fig_arch")
	if err != nil {
		t.Fatalf("figure should be registered: %v", err)
	}
	if fig.Number != 1 || fig.Title != "System architecture" {
		t.Errorf("figure = %+v, want number 1 titled from the alt text", fig)
	}
	if second, err := r.Resolve("fig_flow"); err != nil || second.Number != 2 || second.Title != "Request flow" {
		t.Errorf("second figure = %+v (err %v), want number 2 titled from its figcaption", second, err)
	}
	if tab, err := r.Resolve("tab_bench"); err != nil || tab.Number != 1 {
		t.Errorf("table = %+v (err %v), want number 1", tab, err)
	}

	// Registering the same chapter twice must not renumber anything.
	r.RegisterFromHTML(chapter)
	if fig, _ := r.Resolve("fig_arch"); fig.Number != 1 {
		t.Errorf("re-registering changed the figure number to %d", fig.Number)
	}

	result := r.ProcessHTML("As {{ref:fig_arch}} shows.")
	if !strings.Contains(result, `<a href="#fig_arch" class="ref-figure">Figure 1</a>`) {
		t.Errorf("figure reference should resolve, got: %s", result)
	}
}

// A placeholder that cannot be resolved is printed verbatim to the reader, so
// the caller has to be told about it.
func TestProcessHTMLWithUnresolved(t *testing.T) {
	r := NewResolver()
	r.RegisterSection("intro", "Intro", 1)

	out, unresolved := r.ProcessHTMLWithUnresolved("See {{ref:intro}}, {{ref:missing}} and {{ref:missing}}.")
	if !strings.Contains(out, "{{ref:missing}}") {
		t.Errorf("unknown placeholder should be left as-is, got: %s", out)
	}
	if len(unresolved) != 1 || unresolved[0] != "missing" {
		t.Errorf("unresolved = %v, want exactly [missing]", unresolved)
	}
}

func TestCaptionWithoutTitle(t *testing.T) {
	r := NewResolver()
	r.RegisterFromHTML(`<figure id="fig1"><img src="a.png"></figure>`)

	result := r.AddCaptions(`<figure id="fig1"><img src="a.png"></figure>`)
	if !strings.Contains(result, "<figcaption>Figure 1</figcaption>") {
		t.Errorf("untitled figure should get a bare label, got: %s", result)
	}
}

func TestReferenceAndCaptionText(t *testing.T) {
	r := NewResolverForLanguage("zh")
	r.RegisterFromHTML(`<figure id="fig-a"><img src="a.png" alt="架构"></figure><table id="tab-b"><tr><td>1</td></tr></table>`)
	r.RegisterChapterSection("a.md", "intro", "Intro", 1)
	for id, want := range map[string]string{"fig-a": "图1", "tab-b": "表1", "intro": "§1"} {
		if got, ok := r.ReferenceText("a.md", id); !ok || got != want {
			t.Errorf("ReferenceText(%q) = %q, %v; want %q", id, got, ok, want)
		}
	}
	if _, ok := r.ReferenceText("a.md", "missing"); ok {
		t.Error("an unknown id resolved")
	}
	for id, want := range map[string]string{"fig-a": "图1: 架构", "tab-b": "表1"} {
		if got, ok := r.CaptionText(id); !ok || got != want {
			t.Errorf("CaptionText(%q) = %q, %v; want %q", id, got, ok, want)
		}
	}
	if _, ok := r.CaptionText("intro"); ok {
		t.Error("a section has no caption")
	}
}
