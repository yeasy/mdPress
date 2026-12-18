package pdf

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// Use the browser's wait expression with a virtual clock. Measuring Generate
// also includes starting Chrome, loading the page and writing the PDF.
func TestMermaidWaitGracePeriod(t *testing.T) {
	const fakePage = `
var window = globalThis, rendered = false, now = 0, timer;
var diagram = {
	querySelector: function() { return rendered ? {} : null; },
	getAttribute: function() { return null; }
};
var document = { querySelectorAll: function() { return [diagram]; } };
function setTimeout(callback, delay) {
	if (!(delay > 0) || timer) throw new Error('unexpected timer');
	timer = { callback: callback, at: now + delay };
}
function advanceTo(deadline) {
	while (timer && timer.at <= deadline) {
		var next = timer;
		timer = null;
		now = next.at;
		next.callback();
	}
	now = deadline;
}`
	for _, tc := range []struct {
		name, setup, before, finish, want string
	}{
		{"missing", "", "advanceTo(999)", "advanceTo(1000)", "unavailable"},
		{"loaded", "window.mermaid = {render: function() {}}", "advanceTo(1700)", "rendered = true; advanceTo(1800)", "ok"},
		// A heading "## Mermaid" gets id="mermaid", which the browser also
		// exposes as window.mermaid; that element is not the library.
		{"heading anchor", "window.mermaid = {id: 'mermaid', tagName: 'H2'}", "advanceTo(999)", "advanceTo(1000)", "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := goja.New()
			run := func(js string) goja.Value {
				t.Helper()
				v, err := vm.RunString(js)
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			run(fakePage + "\n" + tc.setup)
			wait, ok := run(mermaidWaitJS).Export().(*goja.Promise)
			if !ok {
				t.Fatal("expected a Promise for a pending diagram")
			}
			run(tc.before)
			if wait.State() != goja.PromiseStatePending {
				t.Fatalf("wait completed early: %v", wait.Result())
			}
			run(tc.finish)
			if wait.State() != goja.PromiseStateFulfilled || wait.Result().String() != tc.want {
				t.Errorf("wait state = %v, result = %v; want fulfilled with %q", wait.State(), wait.Result(), tc.want)
			}
		})
	}
}

// When the Mermaid CDN is unreachable the library never defines
// window.mermaid, so no diagram will ever turn into an SVG. The wait used to
// poll for the full 15 seconds on every print pass regardless.
func TestGenerateDoesNotWaitForMermaidThatNeverLoaded(t *testing.T) {
	requireChrome(t)
	// Port 1 on loopback refuses immediately: the offline / blocked-CDN case
	// without depending on the network.
	html := `<html><head></head><body>
<div class="mermaid">graph TD; A-->B</div>
<script>
var s = document.createElement('script');
s.src = 'http://127.0.0.1:1/mermaid.min.js';
document.body.appendChild(s);
</script>
</body></html>`
	out := filepath.Join(t.TempDir(), "out.pdf")
	g := NewGenerator(WithTimeout(60 * time.Second))

	if err := g.Generate(context.Background(), html, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !g.mermaidWarned.Load() {
		t.Error("an unreachable Mermaid CDN was not reported as unavailable")
	}
	if info, err := os.Stat(out); err != nil || info.Size() == 0 {
		t.Fatalf("no PDF written: %v", err)
	}
}

// A library that did load keeps the wait going until its diagrams render, even
// past the grace period used to detect a missing library.
func TestGenerateWaitsForLoadedMermaidToRender(t *testing.T) {
	requireChrome(t)
	html := `<html><head></head><body>
<div class="mermaid">graph TD; A-->B</div>
<script>
window.mermaid = {render: function() {}};
setTimeout(function() {
  document.querySelector('.mermaid').innerHTML = '<svg width="10" height="10"></svg>' +
    '<a href="https://example.test/mermaid-rendered">rendered</a>';
}, 1800);
</script>
</body></html>`
	out := filepath.Join(t.TempDir(), "out.pdf")
	g := NewGenerator(WithTimeout(60 * time.Second))

	if err := g.Generate(context.Background(), html, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	// The render callback adds the link, so its PDF annotation proves printing
	// waited for the callback even when Chrome was already slow to start.
	if !bytes.Contains(data, []byte("https://example.test/mermaid-rendered")) {
		t.Error("PDF printed before the Mermaid render callback added its link")
	}
	if g.mermaidWarned.Load() {
		t.Error("a loaded Mermaid library was reported as unavailable")
	}
}

func TestReportMermaidStatus(t *testing.T) {
	g := NewGenerator()
	for _, s := range []string{`"none"`, `"ok"`, `"timeout"`} {
		g.reportMermaidStatus(s)
	}
	if g.mermaidWarned.Load() {
		t.Fatal("only an unavailable library should set the warned flag")
	}
	g.reportMermaidStatus(`"unavailable"`)
	g.reportMermaidStatus(`"unavailable"`)
	if !g.mermaidWarned.Load() {
		t.Fatal("unavailable library should be reported")
	}
}
