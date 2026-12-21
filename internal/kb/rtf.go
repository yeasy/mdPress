package kb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
)

type rtfGroup struct {
	ignore bool
	hidden bool
	uc     int // ANSI fallback bytes after each Unicode code unit
	codec  encoding.Encoding
}

var errBadRTF = errors.New("invalid RTF document")

// RTF uses scoped control words and two text representations. Keep adjacent
// ANSI bytes together (a character can span multiple hex escapes), and combine
// UTF-16 surrogate pairs before writing Unicode to the output.
type rtfWriter struct {
	rtfGroup
	out      strings.Builder
	raw      []byte
	high     rune
	fallback int
}

func (w *rtfWriter) flush() {
	if len(w.raw) == 0 {
		return
	}
	if w.codec == nil && utf8.Valid(w.raw) {
		w.out.Write(w.raw)
	} else {
		codec := w.codec
		if codec == nil {
			codec = charmap.Windows1252
		}
		decoded, _ := codec.NewDecoder().Bytes(w.raw)
		w.out.Write(decoded)
	}
	w.raw = w.raw[:0]
}

func (w *rtfWriter) control(word string, n int) error {
	if w.fallback > 0 {
		w.fallback--
		return nil
	}
	w.flush()
	switch word {
	case "*", "fonttbl", "colortbl", "stylesheet", "info", "pict", "object", "fldinst", "filetbl",
		"header", "footer", "annotation", "listtable", "listoverridetable", "datastore", "themedata":
		w.ignore = true
	case "v", "deleted":
		w.hidden = n != 0
	case "uc":
		if n < 0 || n > 255 {
			return errBadRTF
		}
		w.uc = n
	case "ansicpg":
		name := fmt.Sprintf("cp%d", n)
		switch n {
		case 932:
			name = "shift_jis"
		case 936:
			name = "gbk"
		case 949:
			name = "euc-kr"
		case 950:
			name = "big5"
		case 65001:
			name = "utf-8"
		}
		w.codec, _ = htmlindex.Get(name)
	}
	if w.ignore || w.hidden {
		return nil
	}
	switch word {
	case "u":
		w.fallback = w.uc
		r := rune(n & 0xffff)
		if w.high != 0 {
			w.out.WriteRune(utf16.DecodeRune(w.high, r))
			w.high = 0
		} else if r >= 0xd800 && r <= 0xdbff {
			w.high = r
		} else {
			w.out.WriteRune(r)
		}
	case "par", "line", "row", "page":
		w.out.WriteByte('\n')
	case "tab", "cell":
		w.out.WriteByte('\t')
	case "~":
		w.out.WriteByte(' ')
	case "lquote":
		w.out.WriteRune('‘')
	case "rquote":
		w.out.WriteRune('’')
	case "ldblquote":
		w.out.WriteRune('“')
	case "rdblquote":
		w.out.WriteRune('”')
	case "emdash":
		w.out.WriteRune('—')
	case "endash":
		w.out.WriteRune('–')
	}
	return nil
}

func rtfText(ctx context.Context, data []byte) (string, error) {
	data = bytes.TrimSpace(data)
	if !bytes.HasPrefix(data, []byte("{\\rtf")) {
		return "", errBadRTF
	}
	var w rtfWriter
	w.uc = 1
	var stack []rtfGroup
	for i := 0; i < len(data); {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if w.out.Len()+len(w.raw) > 32<<20 {
			return "", errors.New("RTF text exceeds 32 MiB")
		}
		c := data[i]
		i++
		switch c {
		case '\r', '\n':
			continue
		case '{':
			if len(stack) >= 256 {
				return "", errBadRTF
			}
			w.flush()
			w.fallback = 0
			stack = append(stack, w.rtfGroup)
			continue
		case '}':
			w.flush()
			w.fallback = 0
			if len(stack) == 0 {
				return "", errBadRTF
			}
			w.rtfGroup, stack = stack[len(stack)-1], stack[:len(stack)-1]
			if len(stack) == 0 && i != len(data) {
				return "", errBadRTF
			}
			continue
		case '\\':
			if i == len(data) {
				return "", errBadRTF
			}
			c = data[i]
			switch c {
			case '\\', '{', '}':
				i++
			case '\'':
				if i+3 > len(data) {
					return "", errBadRTF
				}
				v, err := strconv.ParseUint(string(data[i+1:i+3]), 16, 8)
				if err != nil {
					return "", errBadRTF
				}
				c = byte(v)
				i += 3
			default:
				word, n, end, err := rtfControl(data, i)
				if err != nil {
					return "", err
				}
				i = end
				if word == "bin" {
					if n < 0 || n > len(data)-i {
						return "", errBadRTF
					}
					i += n
				}
				if err := w.control(word, n); err != nil {
					return "", err
				}
				continue
			}
		}
		if w.fallback > 0 {
			w.fallback--
		} else if !w.ignore && !w.hidden {
			w.raw = append(w.raw, c)
		}
	}
	if len(stack) != 0 || w.out.Len() > 32<<20 {
		return "", errBadRTF
	}
	return strings.TrimSpace(w.out.String()), nil
}

func rtfControl(data []byte, start int) (string, int, int, error) {
	i := start
	for i < len(data) && (data[i] >= 'a' && data[i] <= 'z' || data[i] >= 'A' && data[i] <= 'Z') {
		i++
	}
	if i == start {
		return string(data[i]), 1, i + 1, nil
	}
	word := string(data[start:i])
	num := i
	if i < len(data) && data[i] == '-' {
		i++
	}
	for i < len(data) && data[i] >= '0' && data[i] <= '9' {
		i++
	}
	n := 1
	if i != num {
		value, err := strconv.ParseInt(string(data[num:i]), 10, 32)
		if err != nil {
			return "", 0, 0, errBadRTF
		}
		n = int(value)
	}
	if i < len(data) && data[i] == ' ' {
		i++
	}
	return word, n, i, nil
}
