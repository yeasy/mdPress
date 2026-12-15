package mermaid

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/html"
)

// PrintLayout collects better-fitting alternatives while the diagram tab is
// open. The shared chapter HTML always carries the author's original layout.
type PrintLayout struct {
	width, height float64
	mu            sync.Mutex
	pairs         []string
}

// NewPrintLayout takes the printable figure box in millimeters.
func NewPrintLayout(widthMM, heightMM float64) *PrintLayout {
	const pxPerMM = 96 / 25.4
	return &PrintLayout{width: widthMM * pxPerMM, height: heightMM * pxPerMM}
}

// Replacer returns the substitutions for the PDF copy after parsing finishes.
// Only exact matches are replaced, leaving edits made by plugins intact.
func (p *PrintLayout) Replacer() *strings.Replacer {
	if p == nil || len(p.pairs) == 0 {
		return nil
	}
	return strings.NewReplacer(p.pairs...)
}

var horizontalFlow = regexp.MustCompile(`^(?:graph|flowchart)[ \t]+LR([;\s]|$)`)

func (p *PrintLayout) consider(ctx context.Context, r *Renderer, id, source, svg string) {
	if !horizontalFlow.MatchString(source) {
		return
	}
	scale, widthLimited := p.scale(svg)
	// A 16px label at 60% prints at just 7.2pt. Require at least a
	// quarter more scale to justify changing the reading direction.
	if !widthLimited || scale >= 0.6 {
		return
	}
	vertical, err := r.RenderSVG(ctx, strings.Replace(source, "LR", "TD", 1), id)
	if err != nil {
		return
	}
	if improved, _ := p.scale(vertical); improved < 1.25*scale {
		return
	}
	p.mu.Lock()
	p.pairs = append(p.pairs, svg, vertical)
	p.mu.Unlock()
}

// makeResponsive sets the root dimensions from the viewBox and limits the
// image to its natural size. Read just the opening tag, including on cache hits.
func (p *PrintLayout) scale(svg string) (scale float64, widthLimited bool) {
	z := html.NewTokenizer(strings.NewReader(svg))
	if z.Next() != html.StartTagToken {
		return 0, false
	}
	root := html.Node{Attr: z.Token().Attr}
	width, _ := getAttr(&root, "width")
	height, _ := getAttr(&root, "height")
	w, errW := strconv.ParseFloat(width, 64)
	h, errH := strconv.ParseFloat(height, 64)
	if errW != nil || errH != nil || !(w > 0 && h > 0) {
		return 0, false
	}
	x, y := p.width/w, p.height/h
	return min(1, x, y), x > 0 && x < y
}
