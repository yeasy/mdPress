package mermaid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"

	"github.com/yeasy/mdpress/internal/pdf"
)

// fontFamily is the font stack diagrams are laid out and drawn with. It is
// the stack the client-side loaders have always configured, so a diagram
// looks the same whether it was drawn at build time or in the reader's
// browser, and CJK labels find a face on every platform.
const fontFamily = `"PingFang SC","Hiragino Sans GB","Microsoft YaHei","Noto Sans SC","Noto Sans CJK SC","Source Han Sans SC",sans-serif,-apple-system`

// setupJS configures Mermaid on the render page and defines the function each
// diagram is drawn with. The settings are part of every cache key (see
// configFingerprint), so changing them re-renders cached diagrams.
//
//   - securityLevel 'strict' sanitizes labels and disables click handlers,
//     as every client-side loader in mdpress does.
//   - htmlLabels false draws labels as SVG <text> instead of HTML inside
//     <foreignObject>. ePub reading systems, Typst and the SVG sanitizer all
//     need that, and text in SVG prints reliably.
//   - a label's <b> and <strong> would show as tags in SVG text. Two invisible
//     characters mark the words through the layout, and then they turn bold.
//   - suppressErrorRendering keeps Mermaid from drawing its "Syntax error"
//     bomb picture; the error message is reported to the author instead.
//   - the Gantt "today" line is off: a book is not read on the day it was
//     built, and the line would make every build of the same source differ.
//   - Math.random is reseeded before every diagram (layouts and generated
//     ids such as gitGraph commit hashes use it), so the same source always
//     produces the same picture.
const setupJS = `(function() {
	var seed = 1;
	Math.random = function() {
		seed |= 0; seed = seed + 0x6D2B79F5 | 0;
		var t = Math.imul(seed ^ seed >>> 15, 1 | seed);
		t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t;
		return ((t ^ t >>> 14) >>> 0) / 4294967296;
	};
	var font = ` + "`" + fontFamily + "`" + `;
	mermaid.initialize({
		startOnLoad: false,
		securityLevel: 'strict',
		theme: 'default',
		htmlLabels: false,
		flowchart: { htmlLabels: false },
		suppressErrorRendering: true,
		deterministicIds: true,
		gantt: { todayMarker: 'off' },
		fontFamily: font,
		themeVariables: { fontFamily: font }
	});
	var boldWords = function(svg) {
		var bold = false;
		return svg.replace(/(<tspan[^>]*) font-weight="normal"([^>]*>)([^<]*)<\/tspan>/g, function(all, before, after, text) {
			return text.split(/([\u2063\u2064])/).map(function(part) {
				if (part === '\u2063') bold = true;
				else if (part === '\u2064') bold = false;
				else if (part) return before + ' font-weight="' + (bold ? 'bold' : 'normal') + '"' + after + part + '</tspan>';
				return '';
			}).join('');
		}).replace(/[\u2063\u2064]/g, '');
	};
	window.__mdpressRender = async function(id, source, s) {
		seed = s;
		source = source.replace(/<(b|strong)>(.*?)<\/\1>/gi, '\u2063$2\u2064');
		try {
			var out = await mermaid.render(id, source);
			return JSON.stringify({ svg: boldWords(out.svg) });
		} catch (e) {
			var msg = String((e && (e.message || e.str)) || e);
			return JSON.stringify({ error: msg });
		} finally {
			['d' + id, id, 'i' + id].forEach(function(x) {
				var el = document.getElementById(x);
				if (el) el.remove();
			});
		}
	};
	return typeof mermaid.render === 'function' ? 'ok' : 'no render';
})()`

// chromeEngine draws diagrams in one headless Chrome tab that has the
// vendored Mermaid loaded. It is not safe for concurrent use; the Renderer
// serializes calls.
type chromeEngine struct {
	tabCtx   context.Context
	closeTab func()
	browser  *pdf.Browser // started for this engine; nil when shared
}

// newChromeEngine opens a render tab in shared, or in a Chrome started for
// the engine when shared is nil, and loads Mermaid into it. Canceling ctx
// closes the tab (and the engine's own browser).
func newChromeEngine(ctx context.Context, shared *pdf.Browser, startTimeout time.Duration) (Engine, error) {
	b := shared
	var owned *pdf.Browser
	if b == nil {
		var err error
		b, err = pdf.StartBrowser(ctx, startTimeout)
		if err != nil {
			return nil, err
		}
		owned = b
	}
	tabCtx, closeTab, err := b.NewTab(ctx, startTimeout)
	if err != nil {
		owned.Close()
		return nil, err
	}
	e := &chromeEngine{tabCtx: tabCtx, closeTab: closeTab, browser: owned}
	setupCtx, cancel := context.WithTimeout(tabCtx, startTimeout)
	defer cancel()
	if err := e.setup(setupCtx); err != nil {
		e.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("load Mermaid into Chrome: %w", err)
	}
	return e, nil
}

// setup blocks every network request from the tab (Mermaid needs none, and a
// diagram must not be able to reach the network at build time), then loads
// the vendored library and the render function.
func (e *chromeEngine) setup(ctx context.Context) error {
	return chromedp.Do(ctx,
		chromedp.Navigate("about:blank"),
		func(ctx context.Context, t *chromedp.Target) (chromedp.Void, error) {
			if _, err := cdp.Call(ctx, t, network.Enable, network.EnableParams{}); err != nil {
				return chromedp.Void{}, fmt.Errorf("enable network domain: %w", err)
			}
			blocked := []*network.BlockPattern{}
			// URLPattern syntax: a bare "http://*" leaves the path at its
			// default and only matches "/", so port and path are spelled out.
			for _, scheme := range []string{"http", "https", "ws", "wss", "ftp"} {
				blocked = append(blocked, &network.BlockPattern{URLPattern: scheme + "://*:*/*", Block: true})
			}
			blocked = append(blocked, &network.BlockPattern{URLPattern: "file://*/*", Block: true})
			if _, err := cdp.Call(ctx, t, network.SetBlockedURLs, network.SetBlockedURLsParams{URLPatterns: blocked}); err != nil {
				return chromedp.Void{}, fmt.Errorf("block network: %w", err)
			}
			if _, err := evaluate(ctx, t, string(script)+"\n;'loaded'", false); err != nil {
				return chromedp.Void{}, err
			}
			v, err := evaluate(ctx, t, setupJS, false)
			if err != nil {
				return chromedp.Void{}, err
			}
			if v != "ok" {
				return chromedp.Void{}, fmt.Errorf("mermaid setup returned %q", v)
			}
			return chromedp.Void{}, nil
		},
	)
}

// renderResult is what __mdpressRender returns.
type renderResult struct {
	SVG   string `json:"svg"`
	Error string `json:"error"`
}

// Render draws one diagram and returns Mermaid's SVG markup. A Mermaid error
// (a syntax error, an unknown diagram type) is returned as *DiagramError.
func (e *chromeEngine) Render(ctx context.Context, id, source string, seed uint32) (string, error) {
	runCtx, cancel := context.WithCancel(e.tabCtx)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		var c context.CancelFunc
		runCtx, c = context.WithDeadline(runCtx, deadline)
		defer c()
	}

	args, err := json.Marshal([]any{id, source, seed})
	if err != nil {
		return "", err
	}
	expr := "window.__mdpressRender.apply(null, " + string(args) + ")"
	raw, err := chromedp.Run(runCtx, func(ctx context.Context, t *chromedp.Target) (string, error) {
		return evaluate(ctx, t, expr, true)
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", err
	}
	return decodeRender(raw)
}

// decodeRender reads what __mdpressRender returned.
func decodeRender(raw string) (string, error) {
	var res renderResult
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		return "", fmt.Errorf("decode Mermaid result: %w", err)
	}
	if res.Error != "" {
		return "", &DiagramError{Message: cleanErrorMessage(res.Error)}
	}
	if res.SVG == "" {
		return "", &DiagramError{Message: "Mermaid produced no output"}
	}
	return res.SVG, nil
}

// Close closes the tab, and the browser when the engine started it.
func (e *chromeEngine) Close() {
	if e.closeTab != nil {
		e.closeTab()
	}
	e.browser.Close()
}

// evaluate runs expr in the page and returns its string result. With await,
// a returned promise is awaited first.
func evaluate(ctx context.Context, t *chromedp.Target, expr string, await bool) (string, error) {
	params := runtime.EvaluateParams{Expression: expr, ReturnByValue: new(true)}
	if await {
		params.AwaitPromise = new(true)
	}
	res, err := cdp.Call(ctx, t, runtime.Evaluate, params)
	if err != nil {
		return "", err
	}
	if res.ExceptionDetails != nil {
		msg := res.ExceptionDetails.Text
		if res.ExceptionDetails.Exception != nil && res.ExceptionDetails.Exception.Description != "" {
			msg = res.ExceptionDetails.Exception.Description
		}
		return "", errors.New(firstLine(msg))
	}
	if res.Result == nil || len(res.Result.Value) == 0 {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(res.Result.Value, &s); err != nil {
		return string(res.Result.Value), nil
	}
	return s, nil
}

// cleanErrorMessage turns Mermaid's multi-line parser message into one line:
//
//	Parse error on line 2:
//	...lowchart LR  A --> (
//	----------------------^
//	Expecting 'AMP', 'COLON', …, got 'PS'
//
// The caret line only makes sense under the excerpt in a monospaced block,
// so it is dropped; what remains is joined with spaces and capped.
func cleanErrorMessage(msg string) string {
	var kept []string
	for line := range strings.SplitSeq(strings.TrimSpace(msg), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.Trim(line, "-^") == "" {
			continue
		}
		kept = append(kept, line)
		if len(kept) == 4 {
			break
		}
	}
	out := strings.Join(kept, " ")
	const maxLen = 300
	if len(out) > maxLen {
		cut := maxLen
		for cut > 0 && out[cut]&0xC0 == 0x80 {
			cut--
		}
		out = out[:cut] + "…"
	}
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
