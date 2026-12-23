package browsertest

import (
	"context"
	"fmt"
	"time"

	"github.com/chromedp/chromedp"
)

// ReloadUntil waits for a condition that a page meets only if it loads quickly,
// and loads the page again when it was too slow. In two facing pages the other
// sections of a chapter stay out when they come late, so that no text changes
// under the reader, and a busy machine can be that late.
func ReloadUntil(ready string) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		var err error
		for range 5 {
			for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				// While the page is replaced there is no document to ask.
				var met bool
				if met, err = chromedp.Evaluate[bool](ready)(ctx, target); err == nil && met {
					return nil
				}
			}
			if _, reloaded := chromedp.Evaluate[chromedp.Void](`void setTimeout(() => location.reload())`)(ctx, target); reloaded != nil {
				return reloaded
			}
		}
		return fmt.Errorf("the page never met %s (last error: %w)", ready, err)
	})
}
