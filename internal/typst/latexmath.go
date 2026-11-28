package typst

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// latexmath.go translates LaTeX math — the dialect KaTeX renders on the site
// — into native Typst math, so formulas in a Typst PDF are typeset rather
// than printed as source. It works offline: no Typst package is involved.
//
// A formula is tokenized, parsed by recursive descent and written out as
// Typst. The output is deliberately conservative, so that whatever the input
// the result compiles:
//
//   - every letter is a separate atom ("ab" is the product a·b in LaTeX but
//     an unknown variable in Typst), and atoms are separated by spaces, so no
//     two of them can merge into a Typst shorthand such as "->" or "<=";
//   - every punctuation character that means something in Typst math —
//     brackets, "/", ",", ";", ":", quotes — is backslash-escaped, so it is
//     printed as written: LaTeX does not auto-size "(" or make "/" a
//     fraction, and neither does the output;
//   - symbols are written as Unicode characters rather than Typst symbol
//     names, which have been renamed between Typst releases;
//   - anything outside the supported subset is an error, never a guess, and
//     the caller falls back to showing the formula's source.

// errMathUnsupported reports a LaTeX construct outside the supported subset.
type errMathUnsupported struct {
	construct string // e.g. `\href` or `environment "tikzcd"`
}

func (e *errMathUnsupported) Error() string {
	return "unsupported LaTeX " + e.construct
}

// errMathSyntax reports a formula that is not well-formed LaTeX.
var errMathSyntax = errors.New("malformed LaTeX")

func unsupported(format string, args ...any) error {
	return &errMathUnsupported{construct: fmt.Sprintf(format, args...)}
}

func syntaxError(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errMathSyntax}, args...)...)
}

// maxMathDepth bounds the nesting of groups and commands, so a pathological
// formula cannot exhaust the stack.
const maxMathDepth = 64

// convertLaTeXMath converts the LaTeX source of a formula to the body of a
// Typst equation (without the $ delimiters). display says whether the
// formula is display math, which only matters for \boxed.
func convertLaTeXMath(src string, display bool) (string, error) {
	toks, err := tokenizeTeX(src)
	if err != nil {
		return "", err
	}
	p := &texParser{toks: toks, display: display}
	rows, err := p.parseRows(func(t texToken) bool { return t.kind == tokEOF })
	if err != nil {
		return "", err
	}
	// A formula that consists of one alignment environment (aligned,
	// gathered, …) is written as the equation's own lines, which Typst
	// aligns at the "&" marks; nested anywhere else it is a matrix.
	if len(rows) == 1 && len(rows[0]) == 1 && len(rows[0][0]) == 1 {
		if a := rows[0][0][0]; a.lines != "" && !a.hasScripts() {
			return a.lines, nil
		}
	}
	return joinRows(rows, " & ", " \\ "), nil
}

// ---- Tokens ----

type texTokenKind uint8

const (
	tokChar    texTokenKind = iota // one character
	tokCommand                     // \name or \c; text is the name without '\'
	tokSpace                       // a run of white space
	tokOpen                        // {
	tokClose                       // }
	tokSup                         // ^
	tokSub                         // _
	tokAmp                         // &
	tokEOF
)

type texToken struct {
	kind texTokenKind
	text string
}

func (t texToken) isCommand(names ...string) bool {
	if t.kind != tokCommand {
		return false
	}
	for _, n := range names {
		if t.text == n {
			return true
		}
	}
	return false
}

func (t texToken) isChar(c string) bool { return t.kind == tokChar && t.text == c }

// tokenizeTeX splits a formula into tokens. "%" starts a comment that runs
// to the end of the line, as in TeX and KaTeX.
func tokenizeTeX(src string) ([]texToken, error) {
	var toks []texToken
	for i := 0; i < len(src); {
		switch c := src[i]; c {
		case '\\':
			if i+1 >= len(src) {
				return nil, syntaxError("trailing backslash")
			}
			j := i + 1
			for j < len(src) && isASCIILetter(src[j]) {
				j++
			}
			name := src[i+1 : j]
			if j == i+1 {
				_, size := utf8.DecodeRuneInString(src[j:])
				j += size
				name = src[i+1 : j]
				if strings.TrimSpace(name) == "" {
					name = " " // a control space, also "\" before a newline
				}
			}
			toks = append(toks, texToken{kind: tokCommand, text: name})
			i = j
		case '%':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case ' ', '\t', '\n', '\r':
			for i < len(src) && (src[i] == ' ' || src[i] == '\t' || src[i] == '\n' || src[i] == '\r') {
				i++
			}
			toks = append(toks, texToken{kind: tokSpace})
		case '{':
			toks = append(toks, texToken{kind: tokOpen})
			i++
		case '}':
			toks = append(toks, texToken{kind: tokClose})
			i++
		case '^':
			toks = append(toks, texToken{kind: tokSup})
			i++
		case '_':
			toks = append(toks, texToken{kind: tokSub})
			i++
		case '&':
			toks = append(toks, texToken{kind: tokAmp})
			i++
		default:
			_, size := utf8.DecodeRuneInString(src[i:])
			toks = append(toks, texToken{kind: tokChar, text: src[i : i+size]})
			i += size
		}
	}
	return append(toks, texToken{kind: tokEOF}), nil
}

func isASCIILetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// ---- Atoms ----

// mathAtom is one unit of Typst math output with its attachments.
type mathAtom struct {
	base string
	// group marks a base made of several atoms (or of embedded code), which
	// must take its attachments through attach() instead of "_(…)": Typst
	// would attach them to the last atom only.
	group bool
	// limits places attachments above and below (1) or at the side (-1).
	limits         int
	primes         int
	sub, sup       string
	hasSub, hasSup bool
	// lines is set for an alignment environment: its rows as equation lines.
	lines string
}

func (a *mathAtom) hasScripts() bool { return a.hasSub || a.hasSup || a.primes > 0 }

func (a *mathAtom) String() string {
	base := orEmpty(a.base)
	// Embedded code ("#h(…)", "#box(…)") would read a following "_" or
	// "^" as part of the code expression.
	group := a.group || strings.HasPrefix(base, "#")
	switch a.limits {
	case 1:
		base, group = "limits("+base+")", false
	case -1:
		base, group = "scripts("+base+")", false
	}
	if !a.hasScripts() {
		return base
	}
	if group {
		args := []string{base}
		if a.hasSub {
			args = append(args, "b: "+orEmpty(a.sub))
		}
		if a.hasSup || a.primes > 0 {
			args = append(args, "t: "+orEmpty(strings.Repeat("′", a.primes)+a.sup))
		}
		return "attach(" + strings.Join(args, ", ") + ")"
	}
	s := base + strings.Repeat("'", a.primes)
	if a.hasSub {
		s += "_(" + orEmpty(a.sub) + ")"
	}
	if a.hasSup {
		s += "^(" + orEmpty(a.sup) + ")"
	}
	return s
}

// orEmpty returns s, or an empty Typst string when s is empty: Typst rejects
// an empty function argument or attachment.
func orEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return `""`
	}
	return s
}

func joinAtoms(atoms []*mathAtom) string {
	var b strings.Builder
	prev := ""
	for _, a := range atoms {
		s := a.String()
		if s == "" {
			continue
		}
		// Atoms are separated by a space, which Typst ignores between most
		// atoms but prints next to a vertical bar or a text string: "| x |"
		// would get wide gaps where LaTeX's |x| is tight, and x \text{if} y
		// would grow spaces LaTeX does not show.
		if prev != "" && !isTightSuffix(prev) && !isTightPrefix(s) {
			b.WriteByte(' ')
		}
		b.WriteString(s)
		prev = s
	}
	return b.String()
}

// mathFences are the bars next to which Typst prints white space.
var mathFences = []string{`\|`, `\‖`}

// isTightPrefix reports whether an atom must not be preceded by a space.
func isTightPrefix(s string) bool {
	if strings.HasPrefix(s, `"`) {
		return true
	}
	for _, f := range mathFences {
		if strings.HasPrefix(s, f) {
			return true
		}
	}
	return false
}

// isTightSuffix reports whether an atom must not be followed by a space.
func isTightSuffix(s string) bool {
	if strings.HasSuffix(s, `"`) {
		return true
	}
	for _, f := range mathFences {
		if strings.HasSuffix(s, f) {
			return true
		}
	}
	return false
}

// joinRows writes the rows of an alignment, cells joined by cellSep and rows
// by rowSep.
func joinRows(rows [][][]*mathAtom, cellSep, rowSep string) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = joinAtoms(cell)
		}
		lines[i] = strings.TrimSpace(strings.Join(cells, cellSep))
	}
	return strings.Join(lines, rowSep)
}

// ---- Parser ----

type texParser struct {
	toks    []texToken
	pos     int
	depth   int
	display bool
}

func (p *texParser) peek() texToken { return p.toks[p.pos] }

func (p *texParser) next() texToken {
	t := p.toks[p.pos]
	if t.kind != tokEOF {
		p.pos++
	}
	return t
}

func (p *texParser) skipSpace() {
	for p.peek().kind == tokSpace {
		p.pos++
	}
}

// peekNonSpace returns the next token that is not white space.
func (p *texParser) peekNonSpace() texToken {
	p.skipSpace()
	return p.peek()
}

func (p *texParser) enter() error {
	p.depth++
	if p.depth > maxMathDepth {
		return unsupported("nesting deeper than %d levels", maxMathDepth)
	}
	return nil
}

func (p *texParser) leave() { p.depth-- }

// parseRows parses an alignment: cells separated by "&", rows by "\\", up to
// a token for which stop is true (not consumed). A trailing "\\" does not
// open an empty last row.
func (p *texParser) parseRows(stop func(texToken) bool) ([][][]*mathAtom, error) {
	cellStop := func(t texToken) bool {
		return stop(t) || t.kind == tokAmp || t.isCommand(`\`, "cr")
	}
	var rows [][][]*mathAtom
	var row [][]*mathAtom
	for {
		cell, err := p.parseList(cellStop)
		if err != nil {
			return nil, err
		}
		row = append(row, cell)
		t := p.peekNonSpace()
		switch {
		case stop(t):
			if len(rows) == 0 || len(row) > 1 || len(row[0]) > 0 {
				rows = append(rows, row)
			}
			return rows, nil
		case t.kind == tokAmp:
			p.next()
		default: // a row break
			p.next()
			p.skipOptionalArg() // "\\[2pt]"
			rows = append(rows, row)
			row = nil
		}
	}
}

// parseList parses atoms up to a token for which stop is true (not
// consumed).
func (p *texParser) parseList(stop func(texToken) bool) ([]*mathAtom, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()
	var atoms []*mathAtom
	last := func() *mathAtom {
		if len(atoms) == 0 {
			atoms = append(atoms, &mathAtom{})
		}
		return atoms[len(atoms)-1]
	}
	for {
		t := p.peekNonSpace()
		if stop(t) {
			return atoms, nil
		}
		switch {
		case t.kind == tokEOF:
			return nil, syntaxError("unexpected end of formula")
		case t.kind == tokClose:
			return nil, syntaxError("unbalanced }")
		case t.kind == tokAmp:
			return nil, unsupported("& outside an alignment")
		case t.isCommand(`\`, "cr"):
			return nil, unsupported(`\\ outside an alignment`)
		case t.kind == tokSup || t.kind == tokSub:
			p.next()
			arg, err := p.parseArg()
			if err != nil {
				return nil, err
			}
			a := last()
			if t.kind == tokSub {
				if a.hasSub {
					return nil, syntaxError("double subscript")
				}
				a.sub, a.hasSub = arg, true
			} else {
				if a.hasSup {
					return nil, syntaxError("double superscript")
				}
				a.sup, a.hasSup = arg, true
			}
		case t.isChar("'"):
			p.next()
			last().primes++
		case t.isCommand("limits", "displaylimits", "nolimits"):
			p.next()
			if len(atoms) == 0 {
				return nil, syntaxError(`\%s without an operator`, t.text)
			}
			if t.text == "nolimits" {
				atoms[len(atoms)-1].limits = -1
			} else {
				atoms[len(atoms)-1].limits = 1
			}
		case t.isCommand("over", "atop", "choose", "above"):
			// TeX's infix fractions take everything before and after them
			// in the enclosing group.
			p.next()
			if t.text == "above" {
				if _, err := p.readLength(); err != nil {
					return nil, err
				}
			}
			rest, err := p.parseList(stop)
			if err != nil {
				return nil, err
			}
			num, den := orEmpty(joinAtoms(atoms)), orEmpty(joinAtoms(rest))
			switch t.text {
			case "choose":
				return []*mathAtom{{base: "binom(" + num + ", " + den + ")"}}, nil
			case "atop":
				return []*mathAtom{{base: "mat(delim: #none, " + num + "; " + den + ")"}}, nil
			}
			return []*mathAtom{{base: "frac(" + num + ", " + den + ")"}}, nil
		case t.isCommand("color") || (t.kind == tokCommand && styleSwitches[t.text] != ""):
			// \displaystyle, \color{red}, \bf, …: the rest of the group.
			p.next()
			open := styleSwitches[t.text]
			if t.text == "color" {
				c, err := p.readColor()
				if err != nil {
					return nil, err
				}
				open = "text(fill: " + c + ", "
			}
			rest, err := p.parseList(stop)
			if err != nil {
				return nil, err
			}
			return append(atoms, &mathAtom{base: wrapCall(open, joinAtoms(rest))}), nil
		default:
			a, err := p.parseAtom()
			if err != nil {
				return nil, err
			}
			atoms = append(atoms, a...)
		}
	}
}

// styleSwitches maps TeX's declarations, which affect the rest of their
// group, to the Typst functions that wrap it.
var styleSwitches = map[string]string{
	"displaystyle":      "display(",
	"textstyle":         "inline(",
	"scriptstyle":       "script(",
	"scriptscriptstyle": "sscript(",
	"rm":                "upright(",
	"bf":                "upright(bold(",
	"it":                "italic(",
	"sf":                "sans(",
	"tt":                "mono(",
	"cal":               "cal(",
}

// wrapCall writes arg inside the function calls opened by open ("bold(",
// "upright(bold(", "text(fill: #red, ").
func wrapCall(open, arg string) string {
	return open + orEmpty(arg) + strings.Repeat(")", strings.Count(open, "(")-strings.Count(open, ")"))
}

// parseGroup parses "{…}" (the "{" not yet consumed) into its atoms.
func (p *texParser) parseGroup() ([]*mathAtom, error) {
	if p.next().kind != tokOpen {
		return nil, syntaxError("expected {")
	}
	atoms, err := p.parseList(func(t texToken) bool { return t.kind == tokClose })
	if err != nil {
		return nil, err
	}
	p.next()
	return atoms, nil
}

// parseArg parses the argument of a command or script: a group, or a single
// token ("x^2", "\frac12", "x_\alpha").
func (p *texParser) parseArg() (string, error) {
	atoms, err := p.parseArgAtoms()
	if err != nil {
		return "", err
	}
	return joinAtoms(atoms), nil
}

func (p *texParser) parseArgAtoms() ([]*mathAtom, error) {
	switch t := p.peekNonSpace(); t.kind {
	case tokOpen:
		return p.parseGroup()
	case tokChar, tokCommand:
		if t.kind == tokChar && isASCIIDigit(t.text) {
			// A digit argument is one digit: x^12 is x² followed by 2.
			p.next()
			return []*mathAtom{{base: t.text}}, nil
		}
		return p.parseAtom()
	default:
		return nil, syntaxError("missing argument")
	}
}

// parseArgAtom parses an argument into a single atom that scripts can attach
// to, grouping it when it has several parts.
func (p *texParser) parseArgAtom() (*mathAtom, error) {
	atoms, err := p.parseArgAtoms()
	if err != nil {
		return nil, err
	}
	return groupAtom(atoms), nil
}

func groupAtom(atoms []*mathAtom) *mathAtom {
	if len(atoms) == 1 && !atoms[0].hasScripts() && atoms[0].limits == 0 {
		return atoms[0]
	}
	return &mathAtom{base: joinAtoms(atoms), group: len(atoms) > 1 || (len(atoms) == 1 && atoms[0].hasScripts())}
}

func isASCIIDigit(s string) bool { return len(s) == 1 && s[0] >= '0' && s[0] <= '9' }

// skipOptionalArg skips a "[…]" optional argument, if present.
func (p *texParser) skipOptionalArg() {
	if _, ok := p.optionalArgTokens(); ok {
		return
	}
}

// optionalArgTokens consumes a "[…]" optional argument and returns its
// tokens, or ok=false (consuming nothing) when there is none.
func (p *texParser) optionalArgTokens() ([]texToken, bool) {
	save := p.pos
	if !p.peekNonSpace().isChar("[") {
		p.pos = save
		return nil, false
	}
	p.next()
	start, depth := p.pos, 0
	for {
		t := p.next()
		switch {
		case t.kind == tokEOF:
			p.pos = save
			return nil, false
		case t.kind == tokOpen:
			depth++
		case t.kind == tokClose:
			depth--
		case t.isChar("]") && depth == 0:
			return p.toks[start : p.pos-1], true
		}
	}
}

// parseOptionalArg parses a "[…]" optional argument as math.
func (p *texParser) parseOptionalArg() (string, bool, error) {
	toks, ok := p.optionalArgTokens()
	if !ok {
		return "", false, nil
	}
	sub := &texParser{toks: append(append([]texToken(nil), toks...), texToken{kind: tokEOF}), depth: p.depth, display: p.display}
	atoms, err := sub.parseList(func(t texToken) bool { return t.kind == tokEOF })
	if err != nil {
		return "", false, err
	}
	return joinAtoms(atoms), true, nil
}

// parseAtom parses one atom: a character, a group or a command with its
// arguments. Some commands produce no atom (\label, \nonumber) and some
// several.
func (p *texParser) parseAtom() ([]*mathAtom, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()
	t := p.peekNonSpace()
	switch t.kind {
	case tokOpen:
		atoms, err := p.parseGroup()
		if err != nil {
			return nil, err
		}
		if len(atoms) == 0 {
			// "{}" is an empty atom, as in {}^{14}C.
			return []*mathAtom{{}}, nil
		}
		return []*mathAtom{groupAtom(atoms)}, nil
	case tokChar:
		p.next()
		return []*mathAtom{p.charAtom(t.text)}, nil
	case tokCommand:
		p.next()
		return p.command(t.text)
	}
	return nil, syntaxError("unexpected token")
}

// charAtom converts one character of math input.
func (p *texParser) charAtom(c string) *mathAtom {
	if isASCIIDigit(c) {
		// Digits run together, with a decimal point between two of them:
		// "3.14" is one number.
		var b strings.Builder
		b.WriteString(c)
		for {
			t := p.peek()
			if t.kind == tokChar && isASCIIDigit(t.text) {
				b.WriteString(t.text)
				p.next()
				continue
			}
			if t.isChar(".") && p.pos+1 < len(p.toks) && p.toks[p.pos+1].kind == tokChar && isASCIIDigit(p.toks[p.pos+1].text) {
				b.WriteString(".")
				p.next()
				continue
			}
			return &mathAtom{base: b.String()}
		}
	}
	return &mathAtom{base: mathChar(c)}
}

// mathChar writes one input character as Typst math.
func mathChar(c string) string {
	if len(c) != 1 {
		return mathSymbol(c)
	}
	ch := c[0]
	switch {
	case isASCIILetter(ch), ch >= '0' && ch <= '9':
		return c
	case strings.IndexByte("+-=<>!?.*", ch) >= 0:
		return c
	case ch == '~':
		return "#h(0.3333em)" // a TeX non-breaking space
	case ch < ' ' || ch == 0x7f:
		return ""
	}
	// Brackets, "/", ",", ";", ":", quotes, "|", … have a meaning in Typst
	// math; escaped, they are printed as written, as in LaTeX.
	return `\` + c
}

// mathSymbol writes a non-ASCII character as Typst math. Letters stand for
// themselves. Any other character is escaped: Typst reads a bracket such as
// "⟨" or "⌈" as an opening delimiter that must be closed, and "√" as a root
// that must have an operand, while an escaped character is just a symbol —
// with the same spacing and the same limits ("\∑") as the bare one.
func mathSymbol(c string) string {
	r, size := utf8.DecodeRuneInString(c)
	if size != len(c) || r < utf8.RuneSelf || unicode.In(r, unicode.L, unicode.N, unicode.M) {
		return c
	}
	if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
		return ""
	}
	return `\` + c
}

// command converts a control sequence and its arguments.
func (p *texParser) command(name string) ([]*mathAtom, error) {
	if s, ok := texSymbols[name]; ok {
		return []*mathAtom{{base: mathSymbol(s)}}, nil
	}
	if name == "mathnormal" {
		return p.parseArgAtoms()
	}
	if op, ok := texOperators[name]; ok {
		return []*mathAtom{{base: op}}, nil
	}
	if fn, ok := texFontFunctions[name]; ok {
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: wrapCall(fn, arg)}}, nil
	}
	if fn, ok := texAccents[name]; ok {
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: fn + "(" + orEmpty(arg) + ")"}}, nil
	}
	if arrow, ok := texExtensibleArrows[name]; ok {
		below, hasBelow, err := p.parseOptionalArg()
		if err != nil {
			return nil, err
		}
		above, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: mathSymbol(arrow), limits: 1, sup: above, hasSup: true, sub: below, hasSub: hasBelow}}, nil
	}
	if size, ok := texBigSizes[name]; ok {
		d, err := p.readDelimiter()
		if err != nil {
			return nil, err
		}
		if d == "" {
			return nil, nil
		}
		return []*mathAtom{{base: "lr(" + d + ", size: #" + size + ")"}}, nil
	}
	switch name {
	case "frac", "dfrac", "tfrac", "cfrac", "binom", "dbinom", "tbinom":
		return p.fraction(name)
	case "sqrt":
		index, hasIndex, err := p.parseOptionalArg()
		if err != nil {
			return nil, err
		}
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		if hasIndex {
			return []*mathAtom{{base: "root(" + orEmpty(index) + ", " + orEmpty(arg) + ")"}}, nil
		}
		return []*mathAtom{{base: "sqrt(" + orEmpty(arg) + ")"}}, nil
	case "left":
		return p.leftRight()
	case "right", "middle":
		return nil, syntaxError(`\%s without \left`, name)
	case "begin":
		return p.environment()
	case "end":
		return nil, syntaxError(`\end without \begin`)
	case "text", "textrm", "textnormal", "textup", "mbox", "hbox", "textmd":
		s, err := p.readText()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: typstString(s)}}, nil
	case "textbf", "textit", "emph", "textsf", "texttt":
		s, err := p.readText()
		if err != nil {
			return nil, err
		}
		markup := escapeTypstText(s)
		switch name {
		case "textbf":
			return []*mathAtom{{base: "#strong[" + markup + "]", group: true}}, nil
		case "texttt":
			return []*mathAtom{{base: "#raw(" + typstString(s) + ")", group: true}}, nil
		case "textsf":
			return []*mathAtom{{base: "sans(" + typstString(s) + ")"}}, nil
		}
		return []*mathAtom{{base: "#emph[" + markup + "]", group: true}}, nil
	case "operatorname":
		limits := "false"
		if p.peek().isChar("*") {
			p.next()
			limits = "true"
		}
		s, err := p.readText()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: "op(" + typstString(strings.TrimSpace(s)) + ", limits: #" + limits + ")"}}, nil
	case "mathop":
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: "op(" + orEmpty(arg) + ")"}}, nil
	case "overbrace", "underbrace", "overbracket", "underbracket":
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		fn := name
		script := tokSup
		if strings.HasPrefix(name, "under") {
			script = tokSub
		}
		if p.peekNonSpace().kind == script {
			p.next()
			note, err := p.parseArg()
			if err != nil {
				return nil, err
			}
			return []*mathAtom{{base: fn + "(" + orEmpty(arg) + ", " + orEmpty(note) + ")"}}, nil
		}
		return []*mathAtom{{base: fn + "(" + orEmpty(arg) + ")"}}, nil
	case "overset", "underset", "stackrel":
		over, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		base, err := p.parseArgAtom()
		if err != nil {
			return nil, err
		}
		a := &mathAtom{base: base.String(), limits: 1}
		if name == "underset" {
			a.sub, a.hasSub = over, true
		} else {
			a.sup, a.hasSup = over, true
		}
		return []*mathAtom{a}, nil
	case "boxed", "fbox":
		var arg string
		var err error
		if name == "fbox" {
			var s string
			s, err = p.readText()
			arg = typstString(s)
		} else {
			arg, err = p.parseArg()
		}
		if err != nil {
			return nil, err
		}
		body := orEmpty(arg)
		if p.display {
			body = "display(" + body + ")"
		}
		return []*mathAtom{{base: "#box(stroke: 0.5pt, inset: 0.25em, $" + body + "$)", group: true}}, nil
	case "cancel", "bcancel", "xcancel":
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		opts := map[string]string{"bcancel": ", inverted: #true", "xcancel": ", cross: #true"}[name]
		return []*mathAtom{{base: "cancel(" + orEmpty(arg) + opts + ")"}}, nil
	case "phantom", "hphantom", "vphantom":
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: "#hide($" + orEmpty(arg) + "$)", group: true}}, nil
	case "smash", "mathclap", "clap", "llap", "rlap", "mathllap", "mathrlap", "mathstrut", "strut":
		if name == "mathstrut" || name == "strut" {
			return nil, nil
		}
		p.skipOptionalArg()
		arg, err := p.parseArgAtoms()
		if err != nil {
			return nil, err
		}
		return arg, nil
	case "textcolor":
		c, err := p.readColor()
		if err != nil {
			return nil, err
		}
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: "text(fill: " + c + ", " + orEmpty(arg) + ")"}}, nil
	case "not":
		return p.negation()
	case "pmod", "pod":
		arg, err := p.parseArg()
		if err != nil {
			return nil, err
		}
		mod := `op("mod") thin `
		if name == "pod" {
			mod = ""
		}
		return []*mathAtom{{base: `quad \( ` + mod + orEmpty(arg) + ` \)`}}, nil
	case "mod":
		return []*mathAtom{{base: `quad op("mod") thin`}}, nil
	case "substack":
		atoms, err := p.parseGroupRows()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: joinRows(atoms, " ", " \\ ")}}, nil
	case "tag":
		star := p.peek().isChar("*")
		if star {
			p.next()
		}
		s, err := p.readText()
		if err != nil {
			return nil, err
		}
		if !star {
			s = "(" + s + ")"
		}
		return []*mathAtom{{base: "quad " + typstString(s)}}, nil
	case "label":
		_, err := p.readText()
		return nil, err
	case "nonumber", "notag", "hline", "hdashline", "allowbreak", "nobreak", "relax":
		return nil, nil
	case "cline":
		_, err := p.readText()
		return nil, err
	case "hspace", "kern", "mkern", "mskip", "hskip", "mspace":
		if p.peek().isChar("*") {
			p.next()
		}
		l, err := p.readLength()
		if err != nil {
			return nil, err
		}
		return []*mathAtom{{base: "#h(" + l + ")", group: true}}, nil
	}
	return nil, unsupported(`\%s`, name)
}

// fraction converts \frac, \binom and their variants.
func (p *texParser) fraction(name string) ([]*mathAtom, error) {
	num, err := p.parseArg()
	if err != nil {
		return nil, err
	}
	den, err := p.parseArg()
	if err != nil {
		return nil, err
	}
	fn := "frac"
	if strings.HasSuffix(name, "binom") {
		fn = "binom"
	}
	s := fn + "(" + orEmpty(num) + ", " + orEmpty(den) + ")"
	switch name[0] {
	case 'd':
		s = "display(" + s + ")"
	case 't':
		s = "inline(" + s + ")"
	}
	return []*mathAtom{{base: s}}, nil
}

// leftRight converts \left… \middle… \right… (after \left) to lr().
func (p *texParser) leftRight() ([]*mathAtom, error) {
	open, err := p.readDelimiter()
	if err != nil {
		return nil, err
	}
	var parts []string
	if open != "" {
		parts = append(parts, open)
	}
	for {
		body, err := p.parseList(func(t texToken) bool { return t.isCommand("right", "middle") })
		if err != nil {
			return nil, err
		}
		if s := joinAtoms(body); s != "" {
			parts = append(parts, s)
		}
		if p.next().text == "right" {
			break
		}
		mid, err := p.readDelimiter()
		if err != nil {
			return nil, err
		}
		if mid != "" {
			parts = append(parts, "mid("+mid+")")
		}
	}
	closing, err := p.readDelimiter()
	if err != nil {
		return nil, err
	}
	if closing != "" {
		parts = append(parts, closing)
	}
	return []*mathAtom{{base: "lr(" + orEmpty(strings.Join(parts, " ")) + ")"}}, nil
}

// readDelimiter reads the delimiter after \left, \right, \middle or \big;
// "." (no delimiter) is "".
func (p *texParser) readDelimiter() (string, error) {
	p.skipSpace()
	t := p.next()
	switch t.kind {
	case tokChar:
		switch t.text {
		case ".":
			return "", nil
		case "(", ")", "[", "]", "|", "/":
			return `\` + t.text, nil
		case "<":
			return mathSymbol("⟨"), nil
		case ">":
			return mathSymbol("⟩"), nil
		}
	case tokCommand:
		switch t.text {
		case "{", "}":
			return `\` + t.text, nil
		case "|":
			return mathSymbol("‖"), nil
		}
		if d, ok := texDelimiters[t.text]; ok {
			return mathSymbol(d), nil
		}
	}
	return "", unsupported("delimiter %q", t.text)
}

// texDelimiters are the commands accepted as \left/\right delimiters.
var texDelimiters = map[string]string{
	"langle": "⟨", "rangle": "⟩", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
	"vert": `\|`, "lvert": `\|`, "rvert": `\|`, "Vert": "‖", "lVert": "‖", "rVert": "‖",
	"lbrace": `\{`, "rbrace": `\}`, "lbrack": `\[`, "rbrack": `\]`, "backslash": `\\`,
	"lgroup": "⟮", "rgroup": "⟯", "lmoustache": "⎰", "rmoustache": "⎱",
	"uparrow": "↑", "downarrow": "↓", "updownarrow": "↕",
	"Uparrow": "⇑", "Downarrow": "⇓", "Updownarrow": "⇕",
	"ulcorner": "⌜", "urcorner": "⌝", "llcorner": "⌞", "lrcorner": "⌟",
}

// texBigSizes are the fixed delimiter sizes of \big and its relatives.
var texBigSizes = map[string]string{
	"big": "1.2em", "bigl": "1.2em", "bigr": "1.2em", "bigm": "1.2em",
	"Big": "1.8em", "Bigl": "1.8em", "Bigr": "1.8em", "Bigm": "1.8em",
	"bigg": "2.4em", "biggl": "2.4em", "biggr": "2.4em", "biggm": "2.4em",
	"Bigg": "3em", "Biggl": "3em", "Biggr": "3em", "Biggm": "3em",
}

// negation converts \not followed by a relation.
func (p *texParser) negation() ([]*mathAtom, error) {
	p.skipSpace()
	t := p.next()
	key := t.text
	if t.kind == tokCommand {
		key = `\` + t.text
	}
	if s, ok := texNegations[key]; ok {
		return []*mathAtom{{base: mathSymbol(s)}}, nil
	}
	return nil, unsupported(`\not%s`, key)
}

var texNegations = map[string]string{
	"=": "≠", "<": "≮", ">": "≯", `\in`: "∉", `\ni`: "∌", `\equiv`: "≢", `\sim`: "≁",
	`\simeq`: "≄", `\approx`: "≉", `\cong`: "≇", `\subset`: "⊄", `\supset`: "⊅",
	`\subseteq`: "⊈", `\supseteq`: "⊉", `\le`: "≰", `\leq`: "≰", `\ge`: "≱", `\geq`: "≱",
	`\mid`: "∤", `\parallel`: "∦", `\exists`: "∄", `\prec`: "⊀", `\succ`: "⊁",
}

// parseGroupRows parses "{a \\ b}" into rows.
func (p *texParser) parseGroupRows() ([][][]*mathAtom, error) {
	if p.peekNonSpace().kind != tokOpen {
		return nil, syntaxError("expected {")
	}
	p.next()
	rows, err := p.parseRows(func(t texToken) bool { return t.kind == tokClose })
	if err != nil {
		return nil, err
	}
	p.next()
	return rows, nil
}

// environment converts \begin{name}…\end{name} (after \begin).
func (p *texParser) environment() ([]*mathAtom, error) {
	name, err := p.readText()
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	kind, ok := texEnvironments[name]
	if !ok {
		return nil, unsupported("environment %q", name)
	}
	switch kind.args {
	case envColumnSpec: // array: {cc|c}
		if _, err := p.readText(); err != nil {
			return nil, err
		}
	case envCount: // alignat: {2}
		if _, err := p.readText(); err != nil {
			return nil, err
		}
	case envOptional: // matrix*: [r]
		p.skipOptionalArg()
	}
	rows, err := p.parseRows(func(t texToken) bool { return t.isCommand("end") || t.kind == tokEOF })
	if err != nil {
		return nil, err
	}
	if !p.next().isCommand("end") {
		return nil, syntaxError(`\begin{%s} without \end`, name)
	}
	end, err := p.readText()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(end) != name {
		return nil, syntaxError(`\begin{%s} ended by \end{%s}`, name, end)
	}

	switch kind.layout {
	case envMatrix:
		cells := make([]string, len(rows))
		for i, row := range rows {
			parts := make([]string, len(row))
			for j, cell := range row {
				parts[j] = orEmpty(joinAtoms(cell))
			}
			cells[i] = strings.Join(parts, ", ")
		}
		return []*mathAtom{{base: "mat(delim: " + kind.delim + ", " + strings.Join(cells, "; ") + ")"}}, nil
	case envCases:
		cases := make([]string, len(rows))
		for i, row := range rows {
			cases[i] = orEmpty(joinRows([][][]*mathAtom{row}, " & ", ""))
		}
		reverse := ""
		if kind.delim == "reverse" {
			reverse = "reverse: #true, "
		}
		return []*mathAtom{{base: "cases(" + reverse + strings.Join(cases, ", ") + ")"}}, nil
	}
	// An alignment: as lines of the equation when it is the whole formula,
	// else as a one-column matrix whose cells keep their "&" alignment.
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = orEmpty(joinRows([][][]*mathAtom{row}, " & ", ""))
	}
	return []*mathAtom{{
		base:  "mat(delim: #none, " + strings.Join(lines, "; ") + ")",
		lines: joinRows(rows, " & ", " \\ "),
	}}, nil
}

type envArgs uint8

const (
	envNoArgs envArgs = iota
	envColumnSpec
	envCount
	envOptional
)

type envLayout uint8

const (
	envAlign envLayout = iota
	envMatrix
	envCases
)

type texEnvironment struct {
	layout envLayout
	delim  string
	args   envArgs
}

var texEnvironments = map[string]texEnvironment{
	"matrix":      {layout: envMatrix, delim: "#none"},
	"matrix*":     {layout: envMatrix, delim: "#none", args: envOptional},
	"smallmatrix": {layout: envMatrix, delim: "#none"},
	"pmatrix":     {layout: envMatrix, delim: `"("`},
	"pmatrix*":    {layout: envMatrix, delim: `"("`, args: envOptional},
	"bmatrix":     {layout: envMatrix, delim: `"["`},
	"bmatrix*":    {layout: envMatrix, delim: `"["`, args: envOptional},
	"Bmatrix":     {layout: envMatrix, delim: `"{"`},
	"Bmatrix*":    {layout: envMatrix, delim: `"{"`, args: envOptional},
	"vmatrix":     {layout: envMatrix, delim: `"|"`},
	"vmatrix*":    {layout: envMatrix, delim: `"|"`, args: envOptional},
	"Vmatrix":     {layout: envMatrix, delim: `"‖"`},
	"Vmatrix*":    {layout: envMatrix, delim: `"‖"`, args: envOptional},
	"array":       {layout: envMatrix, delim: "#none", args: envColumnSpec},
	"subarray":    {layout: envMatrix, delim: "#none", args: envColumnSpec},
	"cases":       {layout: envCases},
	"dcases":      {layout: envCases},
	"rcases":      {layout: envCases, delim: "reverse"},
	"aligned":     {},
	"align":       {},
	"align*":      {},
	"alignat":     {args: envCount},
	"alignat*":    {args: envCount},
	"alignedat":   {args: envCount},
	"flalign":     {},
	"flalign*":    {},
	"split":       {},
	"gather":      {},
	"gather*":     {},
	"gathered":    {},
	"multline":    {},
	"multline*":   {},
	"eqnarray":    {},
	"eqnarray*":   {},
	"equation":    {},
	"equation*":   {},
	"displaymath": {},
	"math":        {},
}

// readText reads a braced argument as text — an environment name, a color,
// the argument of \text — resolving TeX's text escapes. Math inside text and
// other commands are unsupported.
func (p *texParser) readText() (string, error) {
	t := p.peekNonSpace()
	switch t.kind {
	case tokChar:
		p.next()
		return t.text, nil
	case tokOpen:
	default:
		return "", syntaxError("expected {")
	}
	p.next()
	var b strings.Builder
	depth := 0
	for {
		t := p.next()
		switch t.kind {
		case tokEOF:
			return "", syntaxError("unbalanced {")
		case tokOpen:
			depth++
		case tokClose:
			if depth == 0 {
				return b.String(), nil
			}
			depth--
		case tokSpace:
			b.WriteByte(' ')
		case tokSup:
			b.WriteByte('^')
		case tokSub:
			b.WriteByte('_')
		case tokAmp:
			b.WriteByte('&')
		case tokChar:
			switch t.text {
			case "$":
				return "", unsupported("math inside text")
			case "~":
				b.WriteString(" ")
			default:
				b.WriteString(t.text)
			}
		case tokCommand:
			switch t.text {
			case "&", "%", "$", "#", "_", "{", "}":
				b.WriteString(t.text)
			case " ", ",", ";", ":", "quad", "qquad", "enspace", "space":
				b.WriteByte(' ')
			case "textbackslash":
				b.WriteByte('\\')
			case "textbf", "textit", "textrm", "textsf", "texttt", "text", "emph", "textnormal", "textup":
				// Nested text styles keep their text.
			default:
				return "", unsupported(`\%s inside text`, t.text)
			}
		}
	}
}

// readColor reads a color argument ("red", "#ff0000", or "[HTML]{FF0000}")
// as a Typst color expression.
func (p *texParser) readColor() (string, error) {
	model := ""
	if toks, ok := p.optionalArgTokens(); ok {
		for _, t := range toks {
			model += t.text
		}
	}
	s, err := p.readText()
	if err != nil {
		return "", err
	}
	s = strings.TrimSpace(s)
	if strings.EqualFold(model, "HTML") {
		s = "#" + s
	} else if model != "" {
		return "", unsupported("color model %q", model)
	}
	if strings.HasPrefix(s, "#") {
		hex := s[1:]
		if (len(hex) == 3 || len(hex) == 6) && strings.Trim(strings.ToLower(hex), "0123456789abcdef") == "" {
			return `#rgb("` + s + `")`, nil
		}
		return "", unsupported("color %q", s)
	}
	if c, ok := texColors[strings.ToLower(s)]; ok {
		return c, nil
	}
	return "", unsupported("color %q", s)
}

// texColors maps the named colors of LaTeX's xcolor and KaTeX to Typst.
var texColors = map[string]string{
	"black": "#black", "white": "#white", "gray": "#gray", "grey": "#gray", "silver": "#silver",
	"red": "#red", "maroon": "#maroon", "orange": "#orange", "yellow": "#yellow", "olive": "#olive",
	"green": "#green", "lime": "#lime", "teal": "#teal", "aqua": "#aqua", "cyan": "#aqua",
	"blue": "#blue", "navy": "#navy", "purple": "#purple", "fuchsia": "#fuchsia", "magenta": "#fuchsia",
	"violet": `#rgb("#ee82ee")`, "brown": `#rgb("#a52a2a")`, "pink": `#rgb("#ffc0cb")`,
	"darkgray": `#rgb("#404040")`, "lightgray": `#rgb("#bfbfbf")`,
}

// readLength reads a TeX length ("2em", "{3mu}", "-1pt") as a Typst length.
func (p *texParser) readLength() (string, error) {
	var s string
	if p.peekNonSpace().kind == tokOpen {
		text, err := p.readText()
		if err != nil {
			return "", err
		}
		s = strings.ReplaceAll(text, " ", "")
	} else {
		// An unbraced length ("\kern2pt"): a number and a two-letter unit.
		var b strings.Builder
		for t := p.peek(); t.kind == tokChar && len(t.text) == 1 && strings.IndexByte("0123456789.+-", t.text[0]) >= 0; t = p.peek() {
			b.WriteString(t.text)
			p.next()
		}
		for i := 0; i < 2; i++ {
			t := p.peek()
			if t.kind != tokChar || len(t.text) != 1 || !isASCIILetter(t.text[0]) {
				break
			}
			b.WriteString(t.text)
			p.next()
		}
		s = b.String()
	}
	num := strings.TrimRight(s, "abcdefghijklmnopqrstuvwxyz")
	unit := s[len(num):]
	v, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return "", unsupported("length %q", s)
	}
	switch unit {
	case "em", "pt", "mm", "cm", "in":
		return strconv.FormatFloat(v, 'f', -1, 64) + unit, nil
	case "mu":
		return strconv.FormatFloat(v/18, 'f', 4, 64) + "em", nil
	case "ex":
		return strconv.FormatFloat(v*0.43, 'f', 4, 64) + "em", nil
	}
	return "", unsupported("length %q", s)
}

// ---- Tables ----

// texFontFunctions are the commands that set a math alphabet.
var texFontFunctions = map[string]string{
	"mathbf":     "upright(bold(",
	"boldsymbol": "bold(",
	"bm":         "bold(",
	"pmb":        "bold(",
	"mathrm":     "upright(",
	"mathup":     "upright(",
	"mathit":     "italic(",
	"mathbb":     "bb(",
	"mathcal":    "cal(",
	"mathscr":    "cal(",
	"mathfrak":   "frak(",
	"mathsf":     "sans(",
	"mathtt":     "mono(",
}

// texAccents map accent commands to Typst accent functions.
var texAccents = map[string]string{
	"hat": "hat", "widehat": "hat", "tilde": "tilde", "widetilde": "tilde",
	"bar": "macron", "overline": "overline", "underline": "underline",
	"vec": "arrow", "overrightarrow": "arrow", "overleftarrow": "arrow.l",
	"overleftrightarrow": "arrow.l.r", "dot": "dot", "ddot": "dot.double",
	"dddot": "dot.triple", "check": "caron", "widecheck": "caron", "breve": "breve",
	"acute": "acute", "grave": "grave", "mathring": "circle",
}

// texExtensibleArrows are the arrows that take a label above (and an
// optional one below).
var texExtensibleArrows = map[string]string{
	"xrightarrow": "⟶", "xleftarrow": "⟵", "xleftrightarrow": "⟷",
	"xRightarrow": "⟹", "xLeftarrow": "⟸", "xLeftrightarrow": "⟺",
	"xmapsto": "⟼", "xhookrightarrow": "↪", "xhookleftarrow": "↩",
}

// texOperators are the named operators (\sin, \lim): upright, with limits
// below in display math for those that take them in LaTeX.
var texOperators = func() map[string]string {
	m := map[string]string{}
	for _, name := range []string{
		"sin", "cos", "tan", "cot", "sec", "csc", "arcsin", "arccos", "arctan",
		"sinh", "cosh", "tanh", "coth", "sech", "csch", "arg", "deg", "dim", "exp",
		"hom", "ker", "lg", "ln", "log", "tg", "ctg", "sgn",
	} {
		m[name] = `op("` + name + `")`
	}
	for _, name := range []string{"lim", "max", "min", "sup", "inf", "det", "gcd", "Pr", "argmax", "argmin"} {
		m[name] = `op("` + name + `", limits: #true)`
	}
	m["liminf"] = `op("lim inf", limits: #true)`
	m["limsup"] = `op("lim sup", limits: #true)`
	m["injlim"] = `op("inj lim", limits: #true)`
	m["projlim"] = `op("proj lim", limits: #true)`
	m["bmod"] = `op("mod")`
	return m
}()

// texSymbols maps symbol commands to the Unicode characters they print (or,
// for spacing, the Typst spacing they stand for).
var texSymbols = map[string]string{
	// Greek
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε",
	"zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ",
	"varkappa": "ϰ", "lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "omicron": "ο", "pi": "π",
	"varpi": "ϖ", "rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ",
	"upsilon": "υ", "phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω", "digamma": "ϝ",
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π", "Sigma": "Σ",
	"Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
	"varGamma": "Γ", "varDelta": "Δ", "varTheta": "Θ", "varLambda": "Λ", "varXi": "Ξ",
	"varPi": "Π", "varSigma": "Σ", "varUpsilon": "Υ", "varPhi": "Φ", "varPsi": "Ψ", "varOmega": "Ω",
	"aleph": "ℵ", "beth": "ℶ", "gimel": "ℷ", "daleth": "ℸ",

	// Letter-like and miscellaneous
	"infty": "∞", "partial": "∂", "nabla": "∇", "hbar": "ℏ", "hslash": "ℏ", "ell": "ℓ",
	"wp": "℘", "Re": "ℜ", "Im": "ℑ", "forall": "∀", "exists": "∃", "nexists": "∄",
	"emptyset": "∅", "varnothing": "∅", "neg": "¬", "lnot": "¬", "top": "⊤", "bot": "⊥",
	"angle": "∠", "measuredangle": "∡", "sphericalangle": "∢", "triangle": "△",
	"square": "□", "Box": "□", "blacksquare": "■", "Diamond": "◇", "lozenge": "◊",
	"clubsuit": "♣", "diamondsuit": "♢", "heartsuit": "♡", "spadesuit": "♠",
	"flat": "♭", "natural": "♮", "sharp": "♯", "prime": "′", "backprime": "‵", "surd": "√",
	"checkmark": "✓", "dagger": "†", "dag": "†", "ddagger": "‡", "ddag": "‡", "S": "§",
	"P": "¶", "copyright": "©", "pounds": "£", "degree": "°", "imath": "ı", "jmath": "ȷ",
	"mho": "℧", "eth": "ð", "complement": "∁", "Finv": "Ⅎ", "Game": "⅁", "circledS": "Ⓢ",
	"bigstar": "★", "blacktriangle": "▲", "blacktriangledown": "▼", "vartriangle": "△",
	"triangledown": "▽", "infin": "∞", "Bbbk": "𝕜", "hookrightarrow": "↪", "hookleftarrow": "↩",

	// Binary operators
	"pm": "±", "mp": "∓", "times": "×", "div": "÷", "cdot": "⋅", "cdotp": "⋅", "centerdot": "⋅",
	"ast": "∗", "star": "⋆", "circ": "∘", "bullet": "∙", "oplus": "⊕", "ominus": "⊖",
	"otimes": "⊗", "oslash": "⊘", "odot": "⊙", "cup": "∪", "cap": "∩", "uplus": "⊎",
	"sqcup": "⊔", "sqcap": "⊓", "vee": "∨", "lor": "∨", "wedge": "∧", "land": "∧",
	"setminus": "∖", "smallsetminus": "∖", "wr": "≀", "diamond": "⋄", "bigtriangleup": "△",
	"bigtriangledown": "▽", "triangleleft": "◁", "triangleright": "▷", "amalg": "⨿",
	"dotplus": "∔", "ltimes": "⋉", "rtimes": "⋊", "boxplus": "⊞", "boxtimes": "⊠",
	"boxminus": "⊟", "boxdot": "⊡", "intercal": "⊺", "barwedge": "⊼", "veebar": "⊻",
	"circledast": "⊛", "circledcirc": "⊚", "divideontimes": "⋇", "lhd": "⊲", "rhd": "⊳",
	"unlhd": "⊴", "unrhd": "⊵",

	// Relations
	"leq": "≤", "le": "≤", "geq": "≥", "ge": "≥", "neq": "≠", "ne": "≠", "leqslant": "⩽",
	"geqslant": "⩾", "leqq": "≦", "geqq": "≧", "equiv": "≡", "approx": "≈", "approxeq": "≊",
	"sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝", "varpropto": "∝", "ll": "≪", "gg": "≫",
	"lll": "⋘", "ggg": "⋙", "prec": "≺", "succ": "≻", "preceq": "⪯", "succeq": "⪰",
	"subset": "⊂", "supset": "⊃", "subseteq": "⊆", "supseteq": "⊇", "subsetneq": "⊊",
	"supsetneq": "⊋", "nsubseteq": "⊈", "nsupseteq": "⊉", "sqsubset": "⊏", "sqsupset": "⊐",
	"sqsubseteq": "⊑", "sqsupseteq": "⊒", "in": "∈", "ni": "∋", "owns": "∋", "notin": "∉",
	"mid": "∣", "nmid": "∤", "parallel": "∥", "nparallel": "∦", "perp": "⊥", "vdash": "⊢",
	"dashv": "⊣", "models": "⊨", "vDash": "⊨", "Vdash": "⊩", "smile": "⌣", "frown": "⌢",
	"asymp": "≍", "doteq": "≐", "bowtie": "⋈", "Join": "⋈", "lessgtr": "≶", "gtrless": "≷",
	"lesssim": "≲", "gtrsim": "≳", "nless": "≮", "ngtr": "≯", "nleq": "≰", "ngeq": "≱",
	"nsim": "≁", "ncong": "≇", "triangleq": "≜", "coloneqq": "≔", "eqqcolon": "≕",
	"coloneq": "≔", "therefore": "∴", "because": "∵", "trianglelefteq": "⊴",
	"trianglerighteq": "⊵", "between": "≬", "pitchfork": "⋔", "backsim": "∽",
	"risingdotseq": "≓", "fallingdotseq": "≒", "eqsim": "≂", "lessdot": "⋖", "gtrdot": "⋗",
	"colon": `\:`,

	// Arrows
	"to": "→", "rightarrow": "→", "leftarrow": "←", "gets": "←", "leftrightarrow": "↔",
	"Rightarrow": "⇒", "Leftarrow": "⇐", "Leftrightarrow": "⇔", "longrightarrow": "⟶",
	"longleftarrow": "⟵", "longleftrightarrow": "⟷", "Longrightarrow": "⟹",
	"Longleftarrow": "⟸", "Longleftrightarrow": "⟺", "implies": "⟹", "impliedby": "⟸",
	"iff": "⟺", "mapsto": "↦", "longmapsto": "⟼", "uparrow": "↑", "downarrow": "↓",
	"updownarrow": "↕", "Uparrow": "⇑", "Downarrow": "⇓", "Updownarrow": "⇕",
	"nearrow": "↗", "searrow": "↘", "swarrow": "↙", "nwarrow": "↖",
	"rightharpoonup": "⇀", "rightharpoondown": "⇁", "leftharpoonup": "↼",
	"leftharpoondown": "↽", "rightleftharpoons": "⇌", "leftrightharpoons": "⇋",
	"leadsto": "⇝", "rightsquigarrow": "⇝", "nrightarrow": "↛", "nleftarrow": "↚",
	"nRightarrow": "⇏", "nLeftarrow": "⇍", "nLeftrightarrow": "⇎", "nleftrightarrow": "↮",
	"twoheadrightarrow": "↠", "twoheadleftarrow": "↞", "circlearrowleft": "↺",
	"circlearrowright": "↻", "curvearrowleft": "↶", "curvearrowright": "↷",
	"Rrightarrow": "⇛", "Lleftarrow": "⇚", "upuparrows": "⇈", "downdownarrows": "⇊",
	"rightrightarrows": "⇉", "leftleftarrows": "⇇", "rightleftarrows": "⇄",
	"leftrightarrows": "⇆", "restriction": "↾", "dashrightarrow": "⇢", "dashleftarrow": "⇠",
	"looparrowright": "↬", "looparrowleft": "↫", "Lsh": "↰", "Rsh": "↱",

	// Large operators
	"sum": "∑", "prod": "∏", "coprod": "∐", "int": "∫", "intop": "∫", "smallint": "∫",
	"iint": "∬", "iiint": "∭", "iiiint": "⨌", "oint": "∮", "oiint": "∯", "oiiint": "∰",
	"bigcup": "⋃", "bigcap": "⋂", "bigsqcup": "⨆", "bigvee": "⋁", "bigwedge": "⋀",
	"bigoplus": "⨁", "bigotimes": "⨂", "bigodot": "⨀", "biguplus": "⨄",

	// Dots
	"ldots": "…", "dots": "…", "dotsc": "…", "dotso": "…", "cdots": "⋯", "dotsb": "⋯",
	"dotsm": "⋯", "dotsi": "⋯", "vdots": "⋮", "ddots": "⋱", "iddots": "⋰", "mathellipsis": "…",

	// Delimiters used on their own
	"langle": "⟨", "rangle": "⟩", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
	"vert": `\|`, "lvert": `\|`, "rvert": `\|`, "Vert": "‖", "lVert": "‖", "rVert": "‖",
	"lbrace": `\{`, "rbrace": `\}`, "lbrack": `\[`, "rbrack": `\]`, "backslash": `\\`,
	"lgroup": "⟮", "rgroup": "⟯", "ulcorner": "⌜", "urcorner": "⌝", "llcorner": "⌞",
	"lrcorner": "⌟",

	// Escaped characters
	"{": `\{`, "}": `\}`, "|": "‖", "#": `\#`, "$": `\$`, "%": `\%`, "&": `\&`, "_": `\_`,
	"textbackslash": `\\`, "lt": "<", "gt": ">",

	// Spacing
	",": "thin", ":": "med", ">": "med", ";": "thick", "!": "#h(-0.1667em)",
	" ": "#h(0.3333em)", "quad": "quad", "qquad": "wide", "enspace": "#h(0.5em)",
	"thinspace": "thin", "medspace": "med", "thickspace": "thick",
	"negthinspace": "#h(-0.1667em)", "negmedspace": "#h(-0.2222em)",
	"negthickspace": "#h(-0.2778em)", "nobreakspace": "#h(0.3333em)", "space": "#h(0.3333em)",
}
