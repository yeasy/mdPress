package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // Register the decoders of the pictures a cover can be.
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"

	"github.com/yeasy/mdpress/pkg/utils"
)

// ThumbnailWidth is enough for a cover 240 points wide on a dense screen.
const ThumbnailWidth = 480

// maxPixels keeps a damaged or hostile picture from filling the memory.
const maxPixels = 60_000_000

// ErrNoThumbnail is returned for a cover that is shown as it is: an SVG, or any
// cover while caches are off.
var ErrNoThumbnail = errors.New("the cover has no small copy")

// Thumbnail returns the file of a small JPEG copy of a cover. It is made once
// for each state of the cover and kept in the cache of mdPress, because covers
// are often drawn for print and a shelf shows many of them at once.
func Thumbnail(cover string) (string, error) {
	if utils.CacheDisabled() {
		return "", ErrNoThumbnail
	}
	info, err := os.Stat(cover)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(cover)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d\x00%s\x00%d\x00%d", ThumbnailWidth, real, info.Size(), info.ModTime().UnixNano()))
	key := hex.EncodeToString(sum[:16])
	file := filepath.Join(utils.CacheRootDir(), "covers", key[:2], key+".jpg")
	if info, err := os.Stat(file); err == nil && info.Size() > 0 {
		return file, nil
	}
	data, err := os.ReadFile(cover)
	if err != nil {
		return "", err
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width <= 0 || size.Height <= 0 || size.Width > maxPixels/size.Height {
		return "", ErrNoThumbnail
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", ErrNoThumbnail
	}
	var small bytes.Buffer
	if err := jpeg.Encode(&small, shrink(picture, ThumbnailWidth), &jpeg.Options{Quality: 86}); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	return file, utils.WriteFileAtomic(file, small.Bytes(), 0o644)
}

// shrink scales a picture down to a width on white paper. Each pixel is the
// mean of those it covers, which keeps the small type of a cover legible.
func shrink(picture image.Image, width int) *image.RGBA {
	bounds := picture.Bounds()
	paper := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(paper, paper.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(paper, paper.Bounds(), picture, bounds.Min, draw.Over)
	if bounds.Dx() <= width {
		return paper
	}
	height := max(1, bounds.Dy()*width/bounds.Dx())
	small := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		top, bottom := y*bounds.Dy()/height, max((y+1)*bounds.Dy()/height, y*bounds.Dy()/height+1)
		for x := range width {
			left, right := x*bounds.Dx()/width, max((x+1)*bounds.Dx()/width, x*bounds.Dx()/width+1)
			var r, g, b, n int
			for row := top; row < bottom; row++ {
				line := paper.Pix[row*paper.Stride+left*4 : row*paper.Stride+right*4]
				for i := 0; i < len(line); i += 4 {
					r, g, b, n = r+int(line[i]), g+int(line[i+1]), b+int(line[i+2]), n+1
				}
			}
			small.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), 255}) //nolint:gosec // Means of bytes.
		}
	}
	return small
}
