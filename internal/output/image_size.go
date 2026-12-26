package output

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/gif" // Registers the header readers imageSizeOf uses.
	_ "image/jpeg"
	_ "image/png"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/pkg/utils"
)

// imageSize is the size in CSS pixels a browser gives an image without any
// styling.
type imageSize struct{ width, height int }

var (
	siteImageTagPattern = regexp.MustCompile(`<img\b[^>]*>`)
	// sizedImagePattern matches the attributes with which an author decides
	// how large an image is. Such a tag is left as written.
	sizedImagePattern = regexp.MustCompile(`(?i)\s(?:height|class|id|srcset|sizes)\s*=`)
	imageStylePattern = regexp.MustCompile(`(?i)(\sstyle\s*=\s*)(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	// plainImageStylePattern matches a style that says how wide an image is or
	// where it stands. The height still follows from its proportions.
	plainImageStylePattern = regexp.MustCompile(`(?i)^(?:\s*(?:(width)\s*:\s*[\d.]+(?:px|%)|zoom\s*:\s*[\d.]+%?|(?:margin(?:-[a-z]+)?|display|float|vertical-align)\s*:\s*[\w.% -]+)\s*(?:;|$))*\s*$`)
	percentPattern         = regexp.MustCompile(`^\d+(?:\.\d+)?%$`)
	// imageWidthPattern captures a width the author chose, in pixels.
	imageWidthPattern = regexp.MustCompile(`(?i)\swidth\s*=\s*["']?([^\s"'>]*)`)
	// cssImagePattern finds rules for images. A rule such as
	// "img { max-height: 20em }" assumes the width follows the height, which a
	// width attribute would prevent, distorting the image.
	cssImagePattern = regexp.MustCompile(`(?i)\bimg\b`)
	// pageStylesImagesPattern finds pages whose own markup chooses or styles
	// images. Inline drawings bring styles too, but only for their own parts.
	pageStylesImagesPattern = regexp.MustCompile(`(?is)<picture\b|<style\b[^>]*>[^<]*(?:\bimg\b|\*)`)
)

// addImageSizes writes the published images' own width and height on their
// tags, so a browser reserves the space before an image arrives and the text
// below does not jump. The stylesheet still scales the image down to the
// column, keeping its proportions.
func (a *assetExtractor) addImageSizes(html string) string {
	if a.imagesStyled || !strings.Contains(html, "<img") || pageStylesImagesPattern.MatchString(html) {
		return html
	}
	return siteImageTagPattern.ReplaceAllStringFunc(html, func(tag string) string {
		if sizedImagePattern.MatchString(tag) {
			return tag
		}
		m := utils.ImgSrcRegex.FindStringSubmatch(tag)
		if m == nil {
			return tag
		}
		known, ok := a.sizes.Load(path.Base(m[2]))
		if !ok {
			return tag
		}
		size := known.(imageSize)
		// A width that is a share of the column needs the proportions, which
		// only a style can give. "auto" has the image's own win once it is there.
		ratio := fmt.Sprintf("aspect-ratio:auto %d / %d", size.width, size.height)
		if style := imageStylePattern.FindStringSubmatchIndex(tag); style != nil {
			text := ""
			for at := 4; at < 10; at += 2 {
				if style[at] >= 0 {
					text = tag[style[at]:style[at+1]]
				}
			}
			own := plainImageStylePattern.FindStringSubmatch(text)
			if own == nil {
				return tag
			}
			if own[1] != "" {
				return tag[:style[2]] + ` style="` + ratio + ";" + text + `"` + tag[style[1]:]
			}
		}
		if width := imageWidthPattern.FindStringSubmatch(tag); width != nil {
			// The height that goes with the author's width.
			if percentPattern.MatchString(width[1]) {
				if imageStylePattern.MatchString(tag) {
					return tag
				}
				return `<img style="` + ratio + `"` + tag[len("<img"):]
			}
			pixels, err := strconv.Atoi(width[1])
			if err != nil || pixels <= 0 {
				return tag
			}
			height := max(1, (pixels*size.height+size.width/2)/size.width)
			return fmt.Sprintf(`<img height="%d"`, height) + tag[len("<img"):]
		}
		return fmt.Sprintf(`<img width="%d" height="%d"`, size.width, size.height) + tag[len("<img"):]
	})
}

// imageSizeOf reads the size from an image's header. It reports false for a
// format or a file whose displayed size the header alone does not settle.
func imageSizeOf(data []byte, ext string) (imageSize, bool) {
	var size imageSize
	// A browser goes by the content of a file, not by its name.
	if len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		ext = ".webp"
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif":
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return size, false
		}
		size = imageSize{config.Width, config.Height}
		switch format {
		case "jpeg":
			// Browsers turn a photo upright: 5 to 8 lie on their side.
			if jpegOrientation(data) >= 5 {
				size = imageSize{size.height, size.width}
			}
		case "png":
			// Not every browser turns these.
			if pngOrientation(data) >= 5 {
				return size, false
			}
		}
	case ".webp":
		size = webpSize(data)
	case ".svg":
		size = svgSize(data)
	}
	return size, size.width > 0 && size.height > 0
}

// jpegOrientation returns the EXIF orientation (1 to 8), or 0 without one.
func jpegOrientation(data []byte) int {
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xff; {
		marker, length := data[pos+1], int(binary.BigEndian.Uint16(data[pos+2:]))
		end := pos + 2 + length
		if marker == 0xda || length < 2 || end > len(data) {
			return 0
		}
		segment := data[pos+4 : end]
		pos = end
		tiff, ok := bytes.CutPrefix(segment, []byte("Exif\x00\x00"))
		if marker == 0xe1 && ok {
			return exifOrientation(tiff)
		}
	}
	return 0
}

// pngOrientation is jpegOrientation for a PNG, whose EXIF data may also follow
// the pixels.
func pngOrientation(data []byte) int {
	for chunk := data[8:]; len(chunk) >= 12; {
		length := int64(binary.BigEndian.Uint32(chunk))
		if length > int64(len(chunk))-12 {
			return 0
		}
		if string(chunk[4:8]) == "eXIf" {
			return exifOrientation(chunk[8 : 8+length])
		}
		chunk = chunk[12+length:]
	}
	return 0
}

// exifOrientation finds the orientation in a TIFF header's first directory: a
// count, then 12-byte entries.
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder = binary.BigEndian
	if tiff[0] == 'I' {
		order = binary.LittleEndian
	}
	start := uint64(order.Uint32(tiff[4:]))
	if start+2 > uint64(len(tiff)) {
		return 0
	}
	entries := tiff[start+2:]
	for range order.Uint16(tiff[start:]) {
		if len(entries) < 12 {
			return 0
		}
		if order.Uint16(entries) == 0x0112 {
			return int(order.Uint16(entries[8:]))
		}
		entries = entries[12:]
	}
	return 0
}

// webpSize reads the first chunk of a WebP file: a lossy or lossless frame, or
// the extended header's canvas.
func webpSize(data []byte) imageSize {
	if len(data) < 30 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return imageSize{}
	}
	chunk := data[20:]
	switch string(data[12:16]) {
	case "VP8 ":
		if !bytes.Equal(chunk[3:6], []byte{0x9d, 0x01, 0x2a}) {
			return imageSize{}
		}
		return imageSize{
			int(binary.LittleEndian.Uint16(chunk[6:]) & 0x3fff),
			int(binary.LittleEndian.Uint16(chunk[8:]) & 0x3fff),
		}
	case "VP8L":
		if chunk[0] != 0x2f {
			return imageSize{}
		}
		bits := binary.LittleEndian.Uint32(chunk[1:])
		return imageSize{int(bits&0x3fff) + 1, int(bits>>14&0x3fff) + 1}
	case "VP8X":
		if chunk[0]&0x08 != 0 {
			return imageSize{} // EXIF data may ask for the image to be turned.
		}
		uint24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
		return imageSize{uint24(chunk[4:]) + 1, uint24(chunk[7:]) + 1}
	}
	return imageSize{}
}

// svgSize returns the size a drawing states in whole pixels. One that states
// none, or a share of the page, has no size of its own.
func svgSize(data []byte) imageSize {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			return imageSize{}
		}
		root, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		var size imageSize
		if root.Name.Local != "svg" {
			return size
		}
		for _, attr := range root.Attr {
			if attr.Name.Space != "" {
				continue
			}
			pixels, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(attr.Value), "px"))
			switch attr.Name.Local {
			case "width":
				size.width = pixels
			case "height":
				size.height = pixels
			case "style":
				return imageSize{} // May set another size.
			}
		}
		return size
	}
}
