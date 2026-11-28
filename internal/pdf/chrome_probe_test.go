package pdf

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

var chromeProbe struct {
	once sync.Once
	err  error
}

// requireChrome skips the test unless a real Chrome can be started here.
// Finding a binary is not enough: CI sandboxes and some containers have Chrome
// installed but cannot launch it (no user namespaces, no /dev/shm, ...), so
// the probe actually starts a headless browser once per test binary.
func requireChrome(t *testing.T) {
	t.Helper()
	chromeProbe.once.Do(func() {
		chromePath, err := resolveChromiumPath()
		if err != nil {
			chromeProbe.err = err
			return
		}
		runtimeDirs, err := prepareChromiumRuntimeDirs()
		if err != nil {
			chromeProbe.err = err
			return
		}
		defer runtimeDirs.cleanup()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var out syncBuffer
		allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, chromiumAllocatorOptions(chromePath, runtimeDirs, &out)...)
		defer allocCancel()
		browserCtx, browserCancel := chromedp.NewContext(allocCtx)
		defer browserCancel()
		_, chromeProbe.err = chromedp.Run(browserCtx, chromedp.Navigate("about:blank"))
	})
	if chromeProbe.err != nil {
		t.Skipf("Chrome cannot be started here: %v", chromeProbe.err)
	}
}
