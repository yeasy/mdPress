package utils

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// CSS lets any character be written as an escape: "\69" or "\000069 " is "i",
// "\:" is ":". The sanitizers look for names such as "@import" and "url(", so
// "@\69 mport" or "\75 rl(" used to slip past them while meaning exactly the
// same thing to the browser. The helpers here undo escapes before checking.

// readCSSEscape decodes the escape that starts at s[i] (a backslash). It
// returns the decoded text and the index just past the escape. A backslash
// before a newline is a line continuation and decodes to nothing.
func readCSSEscape(s string, i int) (string, int) {
	j := i + 1
	if j >= len(s) {
		return "", j
	}
	if s[j] == '\n' || s[j] == '\r' || s[j] == '\f' {
		if s[j] == '\r' && j+1 < len(s) && s[j+1] == '\n' {
			return "", j + 2
		}
		return "", j + 1
	}
	if !isHexDigit(s[j]) {
		r, size := utf8.DecodeRuneInString(s[j:])
		return string(r), j + size
	}
	var code rune
	k := j
	for k < len(s) && k-j < 6 && isHexDigit(s[k]) {
		code = code*16 + rune(hexValue(s[k]))
		k++
	}
	// One whitespace character after a hex escape belongs to the escape.
	if k < len(s) {
		switch s[k] {
		case ' ', '\t', '\n', '\f':
			k++
		case '\r':
			k++
			if k < len(s) && s[k] == '\n' {
				k++
			}
		}
	}
	if code == 0 || code > utf8.MaxRune || (code >= 0xD800 && code <= 0xDFFF) {
		code = utf8.RuneError
	}
	return string(code), k
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexValue(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

// decodeCSSEscapes replaces every escape in s with the character it stands for.
func decodeCSSEscapes(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		text, next := readCSSEscape(s, i)
		b.WriteString(text)
		i = next
	}
	return b.String()
}

// stripCSSComments removes /* ... */ comments the way the browser's tokenizer
// finds them: "/*" inside a quoted string or an unquoted url(...) is text, not
// a comment. Treating `content:"/*"` as a comment start used to hide the rest
// of a stylesheet from the checks while the browser still applied it. An
// unterminated comment runs to the end, as it does for the browser.
func stripCSSComments(s string) string {
	if !strings.Contains(s, "/*") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return b.String()
			}
			i += 2 + end + 2
		case c == '"' || c == '\'':
			j := cssStringEnd(s, i)
			b.WriteString(s[i:j])
			i = j
		case c == '\\':
			// An escaped "/" or quote is an ordinary character.
			j := min(i+2, len(s))
			b.WriteString(s[i:j])
			i = j
		case (c == 'u' || c == 'U') && len(s)-i >= 4 && strings.EqualFold(s[i:i+4], "url("):
			j := cssURLTokenEnd(s, i+4)
			b.WriteString(s[i:j])
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// cssStringEnd returns the index just past the string that starts with the
// quote at s[i]. Like the browser, an escaped quote does not end it and an
// unescaped newline does (a "bad string").
func cssStringEnd(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case q:
			return j + 1
		case '\\':
			j++
		case '\n', '\r', '\f':
			return j
		}
	}
	return len(s)
}

// cssURLTokenEnd returns the index just past an unquoted url( ... ) whose
// argument starts at s[start]; everything up to the ")" is part of the URL,
// "/*" included. A quoted argument is an ordinary function call, so start is
// returned and the caller reads the string itself.
func cssURLTokenEnd(s string, start int) int {
	k := start
	for k < len(s) && (s[k] == ' ' || s[k] == '\t' || s[k] == '\n' || s[k] == '\r' || s[k] == '\f') {
		k++
	}
	if k < len(s) && (s[k] == '"' || s[k] == '\'') {
		return start
	}
	for ; k < len(s); k++ {
		switch s[k] {
		case '\\':
			k++
		case ')':
			return k + 1
		}
	}
	return len(s)
}

// cssQuotedStrings returns the quoted strings in s, quotes included, as the
// tokenizer reads them: an escaped quote does not end a string and quotes
// inside comments are not strings.
func cssQuotedStrings(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return out
			}
			i += 2 + end + 2
		case c == '"' || c == '\'':
			j := cssStringEnd(s, i)
			out = append(out, s[i:j])
			i = j
		case c == '\\':
			i += 2
		default:
			i++
		}
	}
	return out
}

// unescapeCSSLetters rewrites each escape that stands for an ASCII letter as
// the letter itself and leaves every other escape alone. A letter means the
// same written either way, in a name, a string or a URL, so the stylesheet is
// unchanged while "@\69 mport" becomes "@import" for the pattern checks.
// Other escapes stay: "\31 0" or "w-1\/2" in a selector would change meaning.
func unescapeCSSLetters(css string) string {
	if !strings.Contains(css, `\`) {
		return css
	}
	var b strings.Builder
	b.Grow(len(css))
	for i := 0; i < len(css); {
		if css[i] != '\\' {
			b.WriteByte(css[i])
			i++
			continue
		}
		text, next := readCSSEscape(css, i)
		if len(text) == 1 && (text[0] >= 'a' && text[0] <= 'z' || text[0] >= 'A' && text[0] <= 'Z') {
			b.WriteString(text)
		} else {
			b.WriteString(css[i:next])
		}
		i = next
	}
	return b.String()
}

// cssResourceFunctionPattern finds the CSS functions that load a resource.
var cssResourceFunctionPattern = regexp.MustCompile(`(?i)(?:-webkit-)?image-set\(|url\(|src\(`)

// cssSchemePattern matches a URL that names a scheme ("https:", "ftp:").
var cssSchemePattern = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)

// externalCSSReference reports whether a url() argument or quoted image-set()
// string, with escapes decoded, points outside the document: at another host
// ("//host/x") or at any scheme other than data:.
func externalCSSReference(ref string) bool {
	ref = strings.Trim(strings.TrimSpace(decodeCSSEscapes(ref)), `"'`)
	ref = strings.ToLower(normalizeURLish(ref))
	if strings.HasPrefix(ref, "//") {
		return true
	}
	return cssSchemePattern.MatchString(ref) && !strings.HasPrefix(ref, "data:")
}

// cssCallEnd returns the index just past the ")" that closes the function
// whose arguments start at s[start], skipping comments, quoted strings and
// nested calls, or len(s) when it is never closed. A ")" inside a comment
// ("image-set(/*)*/ ...") does not close the call for the browser either.
func cssCallEnd(s string, start int) int {
	depth := 1
	for i := start; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			i++
		case '/':
			if i+1 < len(s) && s[i+1] == '*' {
				end := strings.Index(s[i+2:], "*/")
				if end < 0 {
					return len(s)
				}
				i += 2 + end + 1
			}
		case '"', '\'':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}

// blockExternalCSSResources replaces each url(), image-set() or src() call
// that loads something from outside the document with a comment.
func blockExternalCSSResources(css string) string {
	locs := cssResourceFunctionPattern.FindAllStringIndex(css, -1)
	if locs == nil {
		return css
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		if loc[0] < last {
			continue // inside a call already replaced
		}
		end := cssCallEnd(css, loc[1])
		args := css[loc[1]:max(loc[1], end-1)]
		external := false
		if strings.EqualFold(css[loc[0]:loc[1]], "url(") {
			external = externalCSSReference(stripCSSComments(args))
		} else {
			for _, q := range cssQuotedStrings(args) {
				if externalCSSReference(q) {
					external = true
					break
				}
			}
		}
		if !external {
			continue
		}
		b.WriteString(css[last:loc[0]])
		b.WriteString("/* blocked external url */")
		last = end
	}
	if last == 0 {
		return css
	}
	b.WriteString(css[last:])
	return b.String()
}

// normalizeCSS prepares a CSS value for the SVG sanitizer's substring checks:
// comments removed, escapes decoded, then normalizeURLish. Escaped letters are
// decoded first so stripCSSComments recognizes "\75 rl(" as url(.
func normalizeCSS(s string) string {
	return normalizeURLish(decodeCSSEscapes(stripCSSComments(unescapeCSSLetters(s))))
}
