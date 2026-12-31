package main

import (
	"fmt"
	"math"
	"os"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const (
	text  = "encore"
	split = 2     // "en" in ink, "core" in amber
	track = -35.0 // about -0.035em at 1000 units per em
)

// word is the wordmark outlined from the font, in font units with y up.
type word struct {
	glyphs                 []glyph
	xMin, xMax, yMin, yMax float64
}

type glyph struct {
	x    float64
	path string
}

func (w word) width() float64  { return w.xMax - w.xMin }
func (w word) height() float64 { return w.yMax - w.yMin }

// body is the wordmark with its top left at the origin, y down.
func (w word) body(first, rest string) string {
	group := func(color string, glyphs []glyph) string {
		var b strings.Builder
		for _, g := range glyphs {
			fmt.Fprintf(&b, `<path transform="translate(%s,0)" d="%s"/>`, num(g.x), g.path)
		}
		return fmt.Sprintf(`<g fill="%s">%s</g>`, color, b.String())
	}
	return fmt.Sprintf(`<g transform="matrix(1 0 0 -1 %s %s)">%s%s</g>`,
		num(-w.xMin), num(w.yMax), group(first, w.glyphs[:split]), group(rest, w.glyphs[split:]))
}

func outline(path string) (word, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return word{}, err
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		return word{}, fmt.Errorf("%s: %w", path, err)
	}
	var buf sfnt.Buffer
	// At a size of one pixel per font unit, coordinates come out in font units.
	ppem := fixed.I(int(f.UnitsPerEm()))
	w := word{xMin: math.Inf(1), xMax: math.Inf(-1), yMin: math.Inf(1), yMax: math.Inf(-1)}
	x := 0.0
	for _, ch := range text {
		index, err := f.GlyphIndex(&buf, ch)
		if err != nil || index == 0 {
			return word{}, fmt.Errorf("%s: no glyph for %q", path, ch)
		}
		segments, err := f.LoadGlyph(&buf, index, ppem, nil)
		if err != nil {
			return word{}, err
		}
		var d strings.Builder
		open := false
		for _, s := range segments {
			n := map[sfnt.SegmentOp]int{sfnt.SegmentOpMoveTo: 1, sfnt.SegmentOpLineTo: 1, sfnt.SegmentOpQuadTo: 2, sfnt.SegmentOpCubeTo: 3}[s.Op]
			if s.Op == sfnt.SegmentOpMoveTo {
				if open {
					d.WriteByte('Z')
				}
				open = true
			}
			d.WriteByte("MLQC"[s.Op])
			for i := range n {
				px, py := float64(s.Args[i].X)/64, -float64(s.Args[i].Y)/64
				if i > 0 {
					d.WriteByte(' ')
				}
				d.WriteString(num(px) + " " + num(py))
				// The control points of this font's curves stay within the letters' bounds.
				w.xMin, w.xMax = min(w.xMin, x+px), max(w.xMax, x+px)
				w.yMin, w.yMax = min(w.yMin, py), max(w.yMax, py)
			}
		}
		if open {
			d.WriteByte('Z')
		}
		w.glyphs = append(w.glyphs, glyph{x, d.String()})
		advance, err := f.GlyphAdvance(&buf, index, ppem, font.HintingNone)
		if err != nil {
			return word{}, err
		}
		x += float64(advance)/64 + track
	}
	return w, nil
}
