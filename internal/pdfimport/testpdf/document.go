// Package testpdf builds small, deterministic PDF fixtures for import tests.
package testpdf

import (
	"bytes"
	"fmt"
	"strings"
)

// Document makes one page per content stream. Use /F1 for Helvetica,
// with bytes 0x80 and 0x81 mapped to 中 and 文. An empty stream is a blank page.
func Document(streams ...string) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n")
	var offsets []int
	object := func(s string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	stream := func(s string) {
		object(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s), s))
	}
	object("<< /Type /Catalog /Pages 2 0 R >>")
	var kids []string
	for i := range streams {
		kids = append(kids, fmt.Sprintf("%d 0 R", 5+i*2))
	}
	object(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)))
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 4 0 R >>")
	stream(`begincmap
1 begincodespacerange
<00> <FF>
endcodespacerange
2 beginbfchar
<80> <4E2D>
<81> <6587>
endbfchar
endcmap`)
	for i, s := range streams {
		object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 6+i*2))
		stream(s)
	}
	pos := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, n := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, pos)
	return out.Bytes()
}
