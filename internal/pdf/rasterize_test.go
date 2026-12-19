package pdf

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
)

func TestRasterizeSVG(t *testing.T) {
	if testing.Short() {
		t.Skip("starts Chrome; skipped in -short mode")
	}
	if err := CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="64" viewBox="0 0 40 64">` +
		`<rect width="40" height="64" fill="#ff0000"/><rect y="32" width="40" height="32" fill="#0000ff"/></svg>`)
	data, err := RasterizeSVG(t.Context(), nil, svg, 40, 64)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	if got := img.Bounds().Size(); got.X != 40 || got.Y != 64 {
		t.Fatalf("size = %v, want 40x64", got)
	}
	for _, p := range []struct {
		y    int
		want color.RGBA
	}{{10, color.RGBA{255, 0, 0, 255}}, {50, color.RGBA{0, 0, 255, 255}}} {
		r, g, b, a := img.At(20, p.y).RGBA()
		got := color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
		if got != p.want {
			t.Errorf("pixel at y=%d = %v, want %v", p.y, got, p.want)
		}
	}
}

func TestRasterizeSVGNeedsASize(t *testing.T) {
	if _, err := RasterizeSVG(t.Context(), nil, []byte("<svg/>"), 0, 10); err == nil {
		t.Fatal("RasterizeSVG accepted an empty size")
	}
}
