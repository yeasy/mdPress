package pdfimport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
)

// Stream a bounded grayscale rendering to a local Tesseract install. The OCR
// tool receives no file names, no source PDF, and no document metadata.
func recognize(ctx context.Context, worker pdfium.Pdfium, page requests.Page) (string, error) {
	exe, err := exec.LookPath("tesseract")
	if err != nil {
		return "", nil
	}
	objects, err := worker.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: page})
	if err == nil && objects.Count == 0 {
		return "", nil
	}
	render, err := worker.RenderPageInPixels(&requests.RenderPageInPixels{
		Page: page, Width: 2400, Height: 2400, ImageFormat: requests.RenderImageFormatGrayscale,
	})
	if err != nil {
		return "", fmt.Errorf("render for OCR: %w", err)
	}
	defer render.Cleanup()
	if gray, ok := render.Result.RenderedImage.(*image.Gray); ok && blank(gray) {
		return "", nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, render.Result.RenderedImage); err != nil {
		return "", err
	}
	lang := strings.TrimSpace(os.Getenv("MDPRESS_OCR_LANG"))
	if lang == "" {
		lang = "eng+chi_sim"
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "stdin", "stdout", "-l", lang)
	cmd.Stdin = &buf
	cmd.WaitDelay = 2 * time.Second
	var out ocrOutput
	cmd.Stdout = &out
	err = cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("local Tesseract OCR failed (check language data for %q): %w", lang, err)
	}
	return out.text.String(), nil
}

func blank(gray *image.Gray) bool {
	// PDFium pads each row to its stride. The padding may be black.
	for y := range gray.Rect.Dy() {
		start := y * gray.Stride
		for _, v := range gray.Pix[start : start+gray.Rect.Dx()] {
			if v != 255 {
				return false
			}
		}
	}
	return true
}

type ocrOutput struct {
	text strings.Builder
}

func (out *ocrOutput) Write(p []byte) (int, error) {
	if out.text.Len()+len(p) > maxPageChars*utf8.UTFMax {
		return 0, errors.New("excessive OCR output")
	}
	return out.text.Write(p)
}
