package pdf

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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

	start := time.Now()
	if err := g.Generate(context.Background(), html, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("Generate took %s with an unreachable Mermaid CDN; it should give up within about a second", elapsed)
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
window.mermaid = {};
setTimeout(function() {
  document.querySelector('.mermaid').innerHTML = '<svg width="10" height="10"></svg>';
  document.title = 'rendered';
}, 1800);
</script>
</body></html>`
	out := filepath.Join(t.TempDir(), "out.pdf")
	g := NewGenerator(WithTimeout(60 * time.Second))

	start := time.Now()
	if err := g.Generate(context.Background(), html, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 1800*time.Millisecond {
		t.Errorf("Generate returned after %s, before the loaded Mermaid finished rendering", elapsed)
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
