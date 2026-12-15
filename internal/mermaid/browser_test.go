package mermaid

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/pdf"
)

var sharedChrome struct {
	once    sync.Once
	browser *pdf.Browser
	err     error
}

// requireChrome returns a running Chrome shared by the browser tests,
// skipping in -short mode and wherever Chrome cannot actually start (CI
// sandboxes have the binary but cannot launch it).
func requireChrome(t *testing.T) *pdf.Browser {
	t.Helper()
	if testing.Short() {
		t.Skip("browser test skipped in -short mode")
	}
	sharedChrome.once.Do(func() {
		sharedChrome.browser, sharedChrome.err = pdf.StartBrowser(context.Background(), 30*time.Second)
	})
	if sharedChrome.err != nil {
		t.Skipf("Chrome cannot be started here: %v", sharedChrome.err)
	}
	return sharedChrome.browser
}

func TestMain(m *testing.M) {
	if os.Getenv(fakeHelperEnv) == "1" {
		runFakeHelper()
		return
	}
	code := m.Run()
	if sharedChrome.browser != nil {
		sharedChrome.browser.Close()
	}
	if code != 0 {
		os.Exit(code)
	}
}

var browserDiagrams = map[string]struct{ source, label string }{
	"flowchart": {"flowchart LR\n  A[Start] --> B{Is it?}\n  B -->|Yes| C[OK]\n  B -->|No| D[中文节点]", "中文节点"},
	"sequence":  {"sequenceDiagram\n  Alice->>Bob: Hello Bob\n  Note over Alice,Bob: set online = true", "set online = true"},
	"class":     {"classDiagram\n  class Animal {\n    <<interface>>\n    +eat() void\n  }\n  Animal <|-- Duck", "Duck"},
	"state":     {"stateDiagram-v2\n  [*] --> Still\n  Still --> Moving\n  Moving --> [*]", "Moving"},
	"gantt":     {"gantt\n  title Plan\n  dateFormat YYYY-MM-DD\n  section A\n  Task one :a1, 2024-01-01, 30d", "Task one"},
	"pie":       {"pie title Pets\n  \"Dogs\" : 386\n  \"Cats\" : 85", "Dogs"},
	"er":        {"erDiagram\n  CUSTOMER ||--o{ ORDER : places", "CUSTOMER"},
}

var textPattern = regexp.MustCompile(`<text[^>]*>([\s\S]*?)</text>`)

func TestBrowserRendersDiagramTypes(t *testing.T) {
	b := requireChrome(t)
	resetCaches(t)
	r := New(Options{Browser: b})
	defer r.Close()
	for name, d := range browserDiagrams {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			svg, err := r.RenderSVG(context.Background(), d.source, "mermaid-"+name)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %d bytes in %v", name, len(svg), time.Since(start))
			if !strings.HasPrefix(svg, `<svg id="mermaid-`+name+`"`) {
				t.Errorf("output does not start with the diagram's <svg>: %.200s", svg)
			}
			low := strings.ToLower(svg)
			for _, bad := range []string{"<script", "<foreignobject", "mmdc"} {
				if strings.Contains(low, bad) {
					t.Errorf("output contains %q", bad)
				}
			}
			var texts strings.Builder
			for _, m := range textPattern.FindAllStringSubmatch(svg, -1) {
				texts.WriteString(m[1])
			}
			if !strings.Contains(texts.String(), d.label) {
				t.Errorf("label %q is not drawn as SVG <text>", d.label)
			}
		})
	}
}

// TestBrowserDrawsBoldLabels: labels are SVG text, where <b> showed up as a
// tag in the picture.
func TestBrowserDrawsBoldLabels(t *testing.T) {
	b := requireChrome(t)
	resetCaches(t)
	r := New(Options{Browser: b})
	defer r.Close()
	boldText := regexp.MustCompile(`<tspan[^>]* font-weight="bold"[^>]*>([^<]*)</tspan>`)
	for name, tc := range map[string]struct{ source, bold, text string }{
		"flowchart": {"flowchart LR\n  A[\"<b>工具层</b><br/>注册\"] --> B[\"前<b>说明</b>后 <strong>two words</strong> end\"]", "工具层|说明|two| words", "工具层注册前说明后 two words end"},
		"sequence":  {"sequenceDiagram\n  A->>B: <b>消息</b> x", "", "消息 x"},
	} {
		t.Run(name, func(t *testing.T) {
			svg, err := r.RenderSVG(context.Background(), tc.source, "mermaid-bold-"+name)
			if err != nil {
				t.Fatal(err)
			}
			var bold []string
			for _, m := range boldText.FindAllStringSubmatch(svg, -1) {
				bold = append(bold, m[1])
			}
			if got := strings.Join(bold, "|"); got != tc.bold {
				t.Errorf("bold text = %q, want %q", got, tc.bold)
			}
			text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(strings.Join(textPattern.FindAllString(svg, -1), ""), "")
			if !strings.Contains(text, tc.text) {
				t.Errorf("label text = %q, want %q", text, tc.text)
			}
			if strings.Contains(svg, "&lt;") || strings.ContainsAny(svg, "\u2063\u2064") {
				t.Error("the diagram still holds a tag or a marker")
			}
		})
	}
}

func TestBrowserRenderIsDeterministic(t *testing.T) {
	b := requireChrome(t)
	source := "gitGraph\n  commit\n  branch develop\n  commit\n  checkout main\n  merge develop"
	var outs []string
	for range 2 {
		resetCaches(t)
		r := New(Options{Browser: b})
		// Draw something else first so the page's state differs.
		if _, err := r.RenderSVG(context.Background(), "graph TD\n  X-->Y", ""); err != nil {
			t.Fatal(err)
		}
		svg, err := r.RenderSVG(context.Background(), source, "mermaid-git")
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		outs = append(outs, svg)
	}
	if outs[0] != outs[1] {
		t.Error("the same diagram rendered differently in two sessions")
	}
}

func TestBrowserUniqueIDsAcrossChapters(t *testing.T) {
	b := requireChrome(t)
	resetCaches(t)
	r := New(Options{Browser: b})
	defer r.Close()
	// Sequence diagrams and mind maps repeat ids inside one diagram, and a
	// Sankey's gradient ids are page-global counters.
	ch := chapterHTML("sequenceDiagram\n  Alice->>Bob: Hi", "sankey-beta\nA,B,10\nA,C,5",
		"mindmap\n  root((Topic))\n    One\n    Two")
	one, err := r.RenderHTML(context.Background(), ch, "0:one.md")
	if err != nil || one.Rendered != 3 {
		t.Fatalf("one: %+v %v", one, err)
	}
	two, err := r.RenderHTML(context.Background(), ch, "1:two.md")
	if err != nil || two.Rendered != 3 {
		t.Fatalf("two: %+v %v", two, err)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(one.HTML+two.HTML, -1) {
		if seen[m[1]] {
			t.Errorf("id %q is used twice", m[1])
		}
		seen[m[1]] = true
	}
}

func TestBrowserReportsSyntaxErrors(t *testing.T) {
	b := requireChrome(t)
	resetCaches(t)
	r := New(Options{Browser: b})
	defer r.Close()
	_, err := r.RenderSVG(context.Background(), "flowchart LR\n  A --> (", "")
	var de *DiagramError
	if !errors.As(err, &de) || !strings.Contains(de.Message, "Parse error") {
		t.Fatalf("err = %v", err)
	}
	// The page still works after an error.
	if _, err := r.RenderSVG(context.Background(), "graph TD\n  A-->B", ""); err != nil {
		t.Fatalf("render after error: %v", err)
	}
}

func TestBrowserStartsItsOwnChrome(t *testing.T) {
	requireChrome(t)
	resetCaches(t)
	r := New(Options{})
	svg, err := r.RenderSVG(context.Background(), "graph TD\n  Own-->Chrome", "")
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(svg, "Chrome") {
		t.Errorf("label missing: %.300s", svg)
	}
}
