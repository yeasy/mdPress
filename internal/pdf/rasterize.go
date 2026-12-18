package pdf

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// rasterizeTimeout bounds drawing one image once the tab is open.
const rasterizeTimeout = 30 * time.Second

// RasterizeSVG draws an SVG document as a PNG of width × height pixels, in
// b when it is non-nil and otherwise in a Chrome started for the call. The
// SVG must be self-contained: it is opened as a data: URL.
func RasterizeSVG(ctx context.Context, b *Browser, svg []byte, width, height int) ([]byte, error) {
	if width <= 0 || height <= 0 {
		return nil, errors.New("rasterize SVG: the image has no size")
	}
	if b == nil {
		started, err := StartBrowser(ctx, defaultTimeout)
		if err != nil {
			return nil, err
		}
		defer started.Close()
		b = started
	}
	tabCtx, closeTab, err := b.NewTab(ctx, defaultTimeout)
	if err != nil {
		return nil, err
	}
	defer closeTab()
	runCtx, cancel := context.WithTimeout(tabCtx, rasterizeTimeout)
	defer cancel()

	var png []byte
	err = chromedp.Do(runCtx,
		chromedp.EmulateViewport(int64(width), int64(height)),
		chromedp.Navigate("data:image/svg+xml;base64,"+base64.StdEncoding.EncodeToString(svg)),
		func(ctx context.Context, t *chromedp.Target) (chromedp.Void, error) {
			res, err := cdp.Call(ctx, t, page.CaptureScreenshot, page.CaptureScreenshotParams{
				Format:      page.CaptureScreenshotFormatPng,
				FromSurface: new(true),
				Clip:        &page.Viewport{Width: float64(width), Height: float64(height), Scale: 1},
			})
			if err != nil {
				return chromedp.Void{}, err
			}
			png = res.Data
			return chromedp.Void{}, nil
		},
	)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("rasterize SVG: %w", err)
	}
	return png, nil
}
