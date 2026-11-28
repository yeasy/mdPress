package pdf

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

// Browser is a running headless Chrome that several Generate calls can share.
//
// Starting Chrome costs about a second and a few hundred megabytes; a build
// that prints more than one PDF (one per language, or a PDF plus a print
// edition) otherwise pays that for every document. Start one Browser for the
// build, pass it to each Generator with WithBrowser, and Close it at the end:
//
//	b, err := pdf.StartBrowser(ctx, timeout)
//	if err != nil { ... }
//	defer b.Close()
//	g := pdf.NewGenerator(pdf.WithBrowser(b), ...)
//	err = g.Generate(ctx, html, out)
//
// Each Generate opens its own tab, so calls may run concurrently. Canceling a
// Generate call's context closes only its tab; the browser lives until Close
// or until the context passed to StartBrowser is canceled.
type Browser struct {
	ctx         context.Context // first tab; new tabs are created from it
	chromePath  string
	runtimeDirs chromiumRuntimeDirs
	output      *syncBuffer

	closeOnce sync.Once
	shutdown  func()
}

// StartBrowser launches Chrome and waits up to startTimeout for it to accept
// DevTools commands. Canceling ctx kills the browser.
func StartBrowser(ctx context.Context, startTimeout time.Duration) (*Browser, error) {
	if startTimeout <= 0 {
		startTimeout = defaultTimeout
	}
	chromePath, err := resolveChromiumPath()
	if err != nil {
		return nil, fmt.Errorf("resolve Chrome path: %w", err)
	}
	runtimeDirs, err := prepareChromiumRuntimeDirs()
	if err != nil {
		return nil, fmt.Errorf("failed to prepare Chrome runtime directories: %w", err)
	}
	output := &syncBuffer{}
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, chromiumAllocatorOptions(chromePath, runtimeDirs, output)...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	shutdown := func() {
		browserCancel()
		allocCancel()
		runtimeDirs.cleanup()
	}
	if err := waitForTab(ctx, browserCtx, startTimeout); err != nil {
		shutdown()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("failed to start Chrome at %q: %w", chromePath, err)
	}
	if release := trackBrowser(browserCtx); release != nil {
		inner := shutdown
		shutdown = func() {
			inner()
			release()
		}
	}
	return &Browser{
		ctx:         browserCtx,
		chromePath:  chromePath,
		runtimeDirs: runtimeDirs,
		output:      output,
		shutdown:    shutdown,
	}, nil
}

// Close shuts the browser down and removes its runtime directories. It is
// safe to call more than once.
func (b *Browser) Close() {
	if b == nil {
		return
	}
	b.closeOnce.Do(b.shutdown)
}

// NewTab opens a new tab in the browser for callers other than the PDF
// generator (the build-time Mermaid renderer). It waits at most startTimeout
// for the tab to be ready. Canceling ctx closes the tab, not the browser; so
// does calling the returned close function, which is safe to call more than
// once.
func (b *Browser) NewTab(ctx context.Context, startTimeout time.Duration) (context.Context, func(), error) {
	if b == nil || b.ctx.Err() != nil {
		return nil, nil, errors.New("the shared Chrome browser has already been closed")
	}
	if startTimeout <= 0 {
		startTimeout = defaultTimeout
	}
	tabCtx, tabCancel := chromedp.NewContext(b.ctx)
	stop := context.AfterFunc(ctx, tabCancel)
	closeTab := func() {
		stop()
		tabCancel()
	}
	if err := waitForTab(ctx, tabCtx, startTimeout); err != nil {
		closeTab()
		return nil, nil, err
	}
	return tabCtx, closeTab, nil
}

// WithBrowser makes the generator print in b instead of starting its own
// Chrome for every call. The caller owns b and must Close it.
func WithBrowser(b *Browser) GeneratorOption {
	return func(g *Generator) { g.browser = b }
}

// waitForTab starts the tab behind tabCtx, waiting at most limit and giving up
// when ctx is canceled.
//
// chromedp allocates the browser on the first Run and ties the browser's
// lifetime to that Run's context, so a deadline on the Run itself killed the
// whole browser that long after startup: a book that needed longer died
// mid-print with a bare "context canceled" and the second print pass found
// nothing to talk to. Bound the wait rather than the browser; the goroutine
// ends when tabCtx is canceled.
func waitForTab(ctx, tabCtx context.Context, limit time.Duration) error {
	startErr := make(chan error, 1)
	go func() { startErr <- chromedp.Do(tabCtx) }()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case err := <-startErr:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return &printTimeoutError{stage: "starting Chrome", limit: limit}
	}
}

// renderSession is the tab a single Generate call prints in, plus what its
// error paths need to know about the browser behind it.
type renderSession struct {
	tabCtx      context.Context
	chromePath  string
	runtimeDirs chromiumRuntimeDirs
	output      *syncBuffer
	shared      bool // the tab lives in a Browser the caller owns
	close       func()
}

// openRenderSession returns a tab to print in: a new tab of the shared
// browser when one was configured, otherwise a freshly started Chrome owned by
// this call. A nil session means nothing could be started (the error says
// why); a non-nil session with an error means Chrome was found but failed to
// start, and the session's details feed the caller's fallback and diagnostics.
func (g *Generator) openRenderSession(ctx context.Context) (*renderSession, error) {
	if b := g.browser; b != nil {
		if b.ctx.Err() != nil {
			return nil, errors.New("the shared Chrome browser has already been closed")
		}
		tabCtx, tabCancel := chromedp.NewContext(b.ctx)
		// Canceling this call closes its tab, not the shared browser.
		stop := context.AfterFunc(ctx, tabCancel)
		sess := &renderSession{
			tabCtx:      tabCtx,
			chromePath:  b.chromePath,
			runtimeDirs: b.runtimeDirs,
			output:      b.output,
			shared:      true,
			close: func() {
				stop()
				tabCancel()
			},
		}
		return sess, waitForTab(ctx, tabCtx, g.timeout)
	}

	chromePath, err := resolveChromiumPath()
	if err != nil {
		return nil, fmt.Errorf("resolve Chrome path: %w", err)
	}
	runtimeDirs, err := prepareChromiumRuntimeDirs()
	if err != nil {
		return nil, fmt.Errorf("failed to prepare Chrome runtime directories: %w", err)
	}
	output := &syncBuffer{}
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, chromiumAllocatorOptions(chromePath, runtimeDirs, output)...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	sess := &renderSession{
		tabCtx:      browserCtx,
		chromePath:  chromePath,
		runtimeDirs: runtimeDirs,
		output:      output,
	}
	release := func() {}
	sess.close = func() {
		release()
		browserCancel()
		allocCancel()
		runtimeDirs.cleanup()
	}
	if err := waitForTab(ctx, browserCtx, g.timeout); err != nil {
		return sess, err
	}
	// Remember which process chromedp started so a hard exit — a user
	// pressing Ctrl+C a second time — can take Chrome down with it instead of
	// leaving a headless browser running against a book nobody is waiting for.
	if r := trackBrowser(browserCtx); r != nil {
		release = r
	}
	return sess, nil
}
