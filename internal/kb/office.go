package kb

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// OfficeText extracts visible document text without invoking Office or reading
// embedded objects. Only the main document part of a DOCX is opened.
func OfficeText(ctx context.Context, ext string, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	switch ext {
	case ".docx":
		return docxText(ctx, data)
	case ".rtf":
		return rtfText(ctx, data)
	default:
		return "", fmt.Errorf("unsupported Office document type %q", ext)
	}
}

func docxText(ctx context.Context, data []byte) (string, error) {
	// Guard both compressed input and expanded XML before reading any entry.
	if len(data) > 100<<20 {
		return "", errors.New("DOCX exceeds 100 MiB")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	if len(z.File) > 4096 {
		return "", errors.New("too many DOCX entries")
	}
	for _, entry := range z.File {
		if entry.Name != "word/document.xml" {
			continue
		}
		n := entry.UncompressedSize64
		if n > 32<<20 || (n > 1<<20 && n/max(1, entry.CompressedSize64) > 100) {
			return "", errors.New("DOCX document XML exceeds decompression limits")
		}
		r, err := entry.Open()
		if err != nil {
			return "", err
		}
		defer r.Close()
		return docxXML(ctx, io.LimitReader(r, (32<<20)+1))
	}
	return "", errors.New("missing word/document.xml in DOCX")
}

func docxXML(ctx context.Context, r io.Reader) (string, error) {
	d := xml.NewDecoder(r)
	var out, paragraph, cell strings.Builder
	var row []string
	var rows [][]string
	var prefix string
	var tableDepth int
	var text, document bool
	depth := 0
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if out.Len() > 32<<20 {
			return "", errors.New("DOCX text exceeds 32 MiB")
		}
		tok, err := d.Token()
		if err == io.EOF {
			if !document {
				return "", errors.New("missing DOCX document element")
			}
			return strings.TrimSpace(out.String()), nil
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 256 {
				return "", errors.New("DOCX XML nesting too deep")
			}
			switch t.Name.Local {
			case "document":
				document = true
			case "del", "moveFrom", "delText", "instrText", "fldSimple", "commentReference", "drawing", "object":
				if err := d.Skip(); err != nil {
					return "", err
				}
				depth--
			case "tbl":
				tableDepth++
			case "pStyle":
				for _, a := range t.Attr {
					if a.Name.Local == "val" {
						if level := docxHeadingLevel(a.Value); level > 0 {
							prefix = strings.Repeat("#", level) + " "
						}
					}
				}
			case "numPr":
				if prefix == "" {
					prefix = "- "
				}
			case "t":
				text = true
			case "tab":
				paragraph.WriteByte('\t')
			case "br", "cr":
				paragraph.WriteByte('\n')
			}
		case xml.CharData:
			if text {
				paragraph.Write(t)
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "t":
				text = false
			case "p":
				body := strings.TrimSpace(paragraph.String())
				if tableDepth > 0 {
					if cell.Len() > 0 {
						cell.WriteByte(' ')
					}
					cell.WriteString(body)
				} else if body != "" {
					out.WriteString(prefix)
					out.WriteString(body)
					out.WriteString("\n\n")
				}
				paragraph.Reset()
				prefix = ""
			case "tc":
				if tableDepth == 1 {
					value := strings.Join(strings.Fields(cell.String()), " ")
					row = append(row, strings.ReplaceAll(value, "|", "\\|"))
					cell.Reset()
				}
			case "tr":
				if tableDepth == 1 && len(row) > 0 {
					rows = append(rows, row)
					row = nil
				}
			case "tbl":
				tableDepth--
				if tableDepth == 0 && len(rows) > 0 {
					if err := writeDOCXTable(&out, rows); err != nil {
						return "", err
					}
					rows = nil
				}
			}
		}
	}
}

func docxHeadingLevel(style string) int {
	style = strings.ToLower(strings.TrimSpace(style))
	if style == "title" {
		return 1
	}
	for _, name := range []string{"heading", "标题"} {
		if number, ok := strings.CutPrefix(style, name); ok {
			if level, err := strconv.Atoi(strings.TrimSpace(number)); err == nil {
				return min(max(level, 1), 6)
			}
		}
	}
	return 0
}

// Bound the rectangular expansion of a ragged table before padding its rows.
func writeDOCXTable(out *strings.Builder, rows [][]string) error {
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	if width > (1<<20)/len(rows) {
		return errors.New("DOCX table exceeds the cell limit")
	}
	for i, row := range rows {
		out.WriteString("| ")
		out.WriteString(strings.Join(row, " | "))
		out.WriteString(" |")
		out.WriteString(strings.Repeat("  |", width-len(row)))
		out.WriteByte('\n')
		if i == 0 {
			out.WriteString("|")
			out.WriteString(strings.Repeat(" --- |", width))
			out.WriteByte('\n')
		}
	}
	out.WriteByte('\n')
	return nil
}
