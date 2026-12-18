package pdf

import (
	"log/slog"
	"strings"
)

// mermaidWaitJS waits for Mermaid diagrams to finish rendering before the page
// is printed, and resolves to one of:
//
//   - "none":        the document has no diagrams;
//   - "ok":          every diagram became an SVG (or was marked as failed by
//     the page's own asset-failure handler);
//   - "unavailable": the Mermaid library never loaded;
//   - "timeout":     the library loaded but rendering did not finish in 15s.
//
// The page's load event has already fired when this runs, and a <script> the
// page inserts while it is being parsed delays that event, so by now the
// library has either run or failed. If window.mermaid.render is still missing
// after a short grace period it is not coming (offline, CDN blocked); polling for
// the full 15 seconds — on each of the two print passes — only made an
// unreachable CDN cost half a minute per PDF.
const mermaidWaitJS = `(function() {
	var els = document.querySelectorAll('.mermaid');
	if (els.length === 0) return 'none';
	var maxWait = 15000, grace = 1000, interval = 100, elapsed = 0;
	function settled(el) {
		return el.querySelector('svg') !== null ||
			el.getAttribute('data-mdpress-asset-error') === 'true';
	}
	// An element with id="mermaid" (the anchor of a "Mermaid" heading) is
	// also window.mermaid, so look for the library's API, not the name.
	function loaded() {
		return typeof (window.mermaid && window.mermaid.render) === 'function';
	}
	return new Promise(function(resolve) {
		function check() {
			var done = true;
			els.forEach(function(el) { if (!settled(el)) done = false; });
			if (done) return resolve('ok');
			if (!loaded() && elapsed >= grace) return resolve('unavailable');
			elapsed += interval;
			if (elapsed >= maxWait) return resolve('timeout');
			setTimeout(check, interval);
		}
		check();
	});
})()`

// reportMermaidStatus logs the outcome of mermaidWaitJS. A library that never
// loaded is worth one warning per Generator — the diagrams print as source
// text — rather than one per print pass.
func (g *Generator) reportMermaidStatus(raw string) {
	status := strings.Trim(raw, `"`)
	switch status {
	case "none", "ok":
		if status == "ok" {
			slog.Debug("mermaid rendering status", slog.String("result", status))
		}
	case "unavailable":
		if g.mermaidWarned.CompareAndSwap(false, true) {
			slog.Warn("Mermaid diagrams are printed as source: the Mermaid library could not be loaded (offline, or the CDN is blocked)")
		}
	default:
		slog.Warn("Mermaid diagrams did not finish rendering before printing", slog.String("result", status))
	}
}
