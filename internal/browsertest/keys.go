// Package browsertest provides shared actions for browser tests.
package browsertest

import (
	"context"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// Keys types into the focused element, one key at a time.
func Keys(keys string, modifiers ...chromedp.Modifier) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		for _, r := range keys {
			events := kb.Encode(r)
			down, up := events[0], events[len(events)-1]
			for _, m := range modifiers {
				down.Modifiers |= int64(m)
				up.Modifiers |= int64(m)
			}
			// A separate char command can land in a newly focused editor
			// after the previous field already handled and canceled keydown.
			// Keep text on keydown so Chromium honors preventDefault.
			if events[1].Type == kb.KeyChar && down.Modifiers&^int64(kb.ModifierShift) == 0 {
				down.Text = events[1].Text
				down.UnmodifiedText = events[1].UnmodifiedText
			}
			for _, event := range []*input.DispatchKeyEventParams{down, up} {
				if _, err := cdp.Call(ctx, target, input.DispatchKeyEvent, *event); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
