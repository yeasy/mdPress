// Package bookicon makes the small picture that stands for a book in a browser
// tab: a piece of its cover or, without one, an emoji of its own.
package bookicon

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"image"
	"image/color"
	_ "image/gif"  // covers may be GIFs
	_ "image/jpeg" // or JPEGs
	"image/png"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/pkg/utils"
)

// emoji are easy to tell apart at 16 pixels, by their color and shape.
var emoji = []string{
	"🦊", "🐼", "🐳", "🐙", "🦋", "🐝", "🐢", "🦁", "🐸", "🐧", "🦄", "🦉",
	"🐨", "🦀", "🐥", "🦖", "🐠", "🐞", "🐯", "🐰", "🍄", "🌵", "🌻", "🍉",
	"🍋", "🍓", "🥑", "🍩", "🎈", "🚀", "🌈", "⛵",
}

// Emoji returns the emoji of the book with the given title. It is always the
// same one, so the book can be told by it.
func Emoji(title string) string {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(strings.TrimSpace(title)))
	return emoji[hash.Sum32()%uint32(len(emoji))] //nolint:gosec // The list is short.
}

// FromEmoji draws an emoji as an icon.
func FromEmoji(emoji string) Icon {
	return Icon{[]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><text x="50" y="82" font-size="86" text-anchor="middle">` + emoji + `</text></svg>`), "image/svg+xml", ".svg"}
}

// CoverFile returns the name of the cover picture in a book's folder, or "".
func CoverFile(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	// The names on disk: a file system can take Cover.png for cover.png.
	files := map[string]bool{}
	for _, entry := range entries {
		files[entry.Name()] = !entry.IsDir()
	}
	for _, name := range []string{
		"cover.png", "cover.jpg", "cover.jpeg", "cover.svg",
		"Cover.png", "Cover.jpg", "Cover.jpeg",
	} {
		if files[name] {
			return name
		}
	}
	return ""
}

var (
	picture    = regexp.MustCompile(`!\[([^\]\n]*)\]\(\s*<?([^)\s>]+)|<img\b[^>]*>`)
	attribute  = regexp.MustCompile(`\b(src|alt)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	coverLabel = regexp.MustCompile(`(?i)\bcover\b|封面`)
)

// Cover returns the file of a book's cover, or "": the configured one, a file
// called cover in the book's folder, or the picture that its README labels as
// the cover, by the rule of pdf.ReadmeCover. The README may show a picture from
// anywhere below root, which the languages of a book share.
func Cover(dir, root, configured, title string) string {
	if configured = strings.TrimSpace(configured); configured != "" {
		if utils.IsExternalAssetRef(configured) {
			return ""
		}
		return coverBelow(dir, dir, configured)
	}
	if name := CoverFile(dir); name != "" {
		return coverBelow(dir, dir, name)
	}
	readmePath := filepath.Join(dir, "README.md")
	if !config.IsAutomaticMarkdown(readmePath) {
		return ""
	}
	readme, err := os.ReadFile(readmePath) //nolint:gosec // The book's own file.
	if err != nil {
		return ""
	}
	for _, m := range picture.FindAllSubmatch(readme[:min(len(readme), 64<<10)], -1) {
		alt, src := string(m[1]), string(m[2])
		for _, a := range attribute.FindAllSubmatch(m[0], -1) {
			if value := html.UnescapeString(string(a[2]) + string(a[3])); string(a[1]) == "src" {
				src = value
			} else {
				alt = value
			}
		}
		if !coverLabel.MatchString(alt) {
			continue
		}
		if plain, err := url.PathUnescape(src); err == nil {
			src = plain
		}
		stem := strings.ToLower(strings.TrimSuffix(path.Base(src), path.Ext(src)))
		if stem != "cover" && stem != "封面" && (title == "" || !strings.Contains(strings.ToLower(alt), strings.ToLower(title))) {
			continue
		}
		if utils.IsExternalAssetRef(src) {
			continue
		}
		if file := coverBelow(root, dir, src); file != "" {
			return file
		}
	}
	return ""
}

// coverBelow is the file that ref names from dir, if it is one below root.
func coverBelow(root, dir, ref string) string {
	from, err := filepath.Rel(root, dir)
	if err != nil {
		return ""
	}
	file, err := utils.SafeJoin(root, filepath.Join(from, filepath.FromSlash(ref)))
	if err != nil {
		return ""
	}
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return file
}

// Icon is a picture for a browser tab.
type Icon struct {
	Data []byte
	Type string // "image/png"
	Ext  string // ".png"
}

// maxPlain is the size up to which a cover that cannot be cut is used whole.
const maxPlain = 256 << 10

// made keeps the icons of this process: a preview asks again on every change.
var made sync.Map

// FromFile makes the icon of a book from the file of its cover.
func FromFile(file string) (Icon, error) {
	info, err := os.Stat(file)
	if err != nil {
		return Icon{}, fmt.Errorf("find the cover: %w", err)
	}
	key := fmt.Sprint(file, info.Size(), info.ModTime().UnixNano())
	if icon, ok := made.Load(key); ok {
		return icon.(Icon), nil //nolint:errcheck,forcetypeassert // Only icons are stored.
	}
	if info.Size() > maxFile {
		return Icon{}, errors.New("the cover file is too large")
	}
	data, err := os.ReadFile(file) //nolint:gosec // The caller has checked the path.
	if err != nil {
		return Icon{}, fmt.Errorf("read the cover: %w", err)
	}
	var icon Icon
	switch ext := strings.ToLower(filepath.Ext(file)); ext {
	case ".png", ".jpg", ".jpeg", ".gif":
		cut, err := fromCover(data)
		if err != nil {
			return Icon{}, err
		}
		icon = Icon{cut, "image/png", ".png"}
	case ".svg", ".webp":
		if len(data) > maxPlain {
			return Icon{}, errors.New("the cover cannot be made smaller")
		}
		icon = Icon{data, map[string]string{".svg": "image/svg+xml", ".webp": "image/webp"}[ext], ext}
	default:
		return Icon{}, fmt.Errorf("%s is no picture for a tab", ext)
	}
	made.Store(key, icon)
	return icon, nil
}

const (
	side       = 96 // enough for a tab on any screen, and for a bookmark
	maxFile    = 64 << 20
	maxPixels  = 60 << 20 // a larger picture takes too much memory to open
	cells      = 60       // the cover is judged by a grid of this many columns
	leastShare = 0.45     // of the cover's width, for a piece that is still its cover
)

// fromCover cuts a square with round corners out of a cover, as a PNG. A whole
// cover is a blur in a tab; the square is where its colors are, which is the
// picture rather than the title.
func fromCover(data []byte) ([]byte, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read the cover: %w", err)
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxPixels/config.Height {
		return nil, errors.New("the cover has too many pixels")
	}
	cover, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read the cover: %w", err)
	}
	from := focus(cover)
	icon := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			c := average(cover, piece(from, x, y, side, side))
			c.A = uint8(float64(c.A)*cornerShare(x, y) + .5)
			icon.SetNRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, icon); err != nil {
		return nil, fmt.Errorf("write the icon: %w", err)
	}
	return out.Bytes(), nil
}

// focus finds the square of a cover that holds most of its color for its size.
// A cover of one color has its middle taken.
func focus(cover image.Image) image.Rectangle {
	bounds := cover.Bounds()
	least := min(bounds.Dx(), bounds.Dy())
	cell := max(1, least/cells)
	columns, rows := bounds.Dx()/cell, bounds.Dy()/cell
	// Of every cell, its hue as Cb and Cr. The paper is what the edges show.
	hues := make([][2]float64, columns*rows)
	var paper [2]float64
	edges := 0.0
	for y := range rows {
		for x := range columns {
			c := average(cover, image.Rect(x*cell, y*cell, (x+1)*cell, (y+1)*cell).Add(bounds.Min))
			_, cb, cr := color.RGBToYCbCr(c.R, c.G, c.B)
			hue := [2]float64{float64(cb), float64(cr)}
			hues[y*columns+x] = hue
			if x == 0 || y == 0 || x == columns-1 || y == rows-1 {
				paper[0] += hue[0]
				paper[1] += hue[1]
				edges++
			}
		}
	}
	// sums[y][x] is all the color above and left of a cell.
	sums := make([][]float64, rows+1)
	sums[0] = make([]float64, columns+1)
	for y := range rows {
		sums[y+1] = make([]float64, columns+1)
		row := 0.0
		for x := range columns {
			hue := hues[y*columns+x]
			if away := math.Hypot(hue[0]-paper[0]/edges, hue[1]-paper[1]/edges); away > 8 {
				row += away
			}
			sums[y+1][x+1] = sums[y][x+1] + row
		}
	}
	whole := min(columns, rows)
	bestX, bestY, size, best := (columns-whole)/2, (rows-whole)/2, whole, 0.0
	for s := whole; s >= int(math.Ceil(float64(whole)*leastShare)); s-- {
		for y := 0; y+s <= rows; y++ {
			for x := 0; x+s <= columns; x++ {
				color := sums[y+s][x+s] - sums[y][x+s] - sums[y+s][x] + sums[y][x]
				// Dividing by the side alone favors neither the whole cover
				// nor its brightest spot.
				if score := color / float64(s); score > best+1e-9 {
					bestX, bestY, size, best = x, y, s, score
				}
			}
		}
	}
	return image.Rect(bestX*cell, bestY*cell, (bestX+size)*cell, (bestY+size)*cell).Add(bounds.Min)
}

// piece is one of the across by down parts of a rectangle.
func piece(r image.Rectangle, x, y, across, down int) image.Rectangle {
	part := image.Rect(r.Min.X+x*r.Dx()/across, r.Min.Y+y*r.Dy()/down, r.Min.X+(x+1)*r.Dx()/across, r.Min.Y+(y+1)*r.Dy()/down)
	part.Max.X, part.Max.Y = max(part.Max.X, part.Min.X+1), max(part.Max.Y, part.Min.Y+1)
	return part
}

// average mixes the pixels of a part of a picture.
func average(m image.Image, part image.Rectangle) color.NRGBA {
	var r, g, b, a, count uint64
	step := max(1, min(part.Dx(), part.Dy())/8) // some of the pixels are enough
	for y := part.Min.Y; y < part.Max.Y; y += step {
		for x := part.Min.X; x < part.Max.X; x += step {
			pr, pg, pb, pa := m.At(x, y).RGBA()
			r, g, b, a, count = r+uint64(pr), g+uint64(pg), b+uint64(pb), a+uint64(pa), count+1
		}
	}
	if a == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{uint8(r * 255 / a), uint8(g * 255 / a), uint8(b * 255 / a), uint8(a / count >> 8)} //nolint:gosec // All below 256.
}

// cornerShare is how much of an icon's pixel its round corners leave.
func cornerShare(x, y int) float64 {
	const radius = side / 6.0
	dx := math.Max(0, math.Abs(float64(x)+.5-side/2.0)-(side/2.0-radius))
	dy := math.Max(0, math.Abs(float64(y)+.5-side/2.0)-(side/2.0-radius))
	return math.Min(1, math.Max(0, radius+.5-math.Hypot(dx, dy)))
}
