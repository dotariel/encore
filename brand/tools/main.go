// Command brandtools builds every encore brand asset from the geometry below and the colors
// in ../tokens.json. Run it from this folder: go run .
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/vector"
)

// The mark: five spectrum bars in a 100x100 box, the middle one amber, each mirrored below
// the baseline at 28% as the app's spectrum draws its reflection.
var bars = []float64{26, 44, 62, 40, 52}

const (
	barX0, barStep, barW, base = 14.0, 15.0, 11.0, 70.0
	reflect, reflectOpacity    = 0.28, 0.28
	tallest                    = 62.0
	// "encore" has no ascenders, so its height is its x-height: half the tallest bar, set on
	// the bars' baseline.
	wordToBar = 0.5
)

// The favicon: three thicker bars and no reflection, so they stay apart at 16 px.
var favBars = []float64{42, 74, 56}

// rect is a rounded rectangle, the only shape the mark is made of.
type rect struct {
	x, y, w, h, r float64
	fill          string
	opacity       float64
}

func (r rect) svg() string {
	s := fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="%s" fill="%s"`,
		num(r.x), num(r.y), num(r.w), num(r.h), num(r.r), r.fill)
	if r.opacity < 1 {
		s += ` opacity="` + num(r.opacity) + `"`
	}
	return s + "/>"
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func markRects(ink, amber string) []rect {
	var out []rect
	for i, h := range bars {
		x, fill := barX0+float64(i)*barStep, ink
		if i == 2 {
			fill = amber
		}
		// Reflections are rounded to a tenth, which keeps the SVG short.
		rh, _ := strconv.ParseFloat(fmt.Sprintf("%.1f", h*reflect), 64)
		out = append(out, rect{x, base - h, barW, h, 3, fill, 1}, rect{x, base + 4, barW, rh, 2, fill, reflectOpacity})
	}
	return out
}

func faviconRects(ink, amber string) []rect {
	var out []rect
	for i, h := range favBars {
		fill := ink
		if i == 1 {
			fill = amber
		}
		out = append(out, rect{14 + float64(i)*26, 88 - h, 20, h, 5, fill, 1})
	}
	return out
}

func body(rects []rect) string {
	var b strings.Builder
	for _, r := range rects {
		b.WriteString(r.svg())
	}
	return b.String()
}

// icon is a square asset: bars in a 100x100 box, on a rounded tile when ground is set.
type icon struct {
	ground        string
	radius, scale float64
	rects         []rect
}

func (i icon) svg(label string) string {
	inner := body(i.rects)
	if i.ground == "" {
		return svg("0 0 100 100", inner, label)
	}
	if i.scale != 1 {
		k := 100 * (1 - i.scale) / 2
		inner = fmt.Sprintf(`<g transform="translate(%.2f,%.2f) scale(%s)">%s</g>`, k, k, num(i.scale), inner)
	}
	return svg("0 0 100 100", fmt.Sprintf(`<rect width="100" height="100" rx="%s" fill="%s"/>%s`, num(i.radius), i.ground, inner), label)
}

func (i icon) image(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	px := float64(size) / 100
	if i.ground != "" {
		fill(img, rect{0, 0, 100, 100, i.radius, i.ground, 1}, px, 0)
	}
	for _, r := range i.rects {
		fill(img, r, px*i.scale, float64(size)*(1-i.scale)/2)
	}
	return img
}

// fill draws r onto img, scaled by s and then moved by offset pixels both ways.
func fill(img *image.NRGBA, r rect, s, offset float64) {
	b := img.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	x0, y0 := float32(r.x*s+offset), float32(r.y*s+offset)
	x1, y1 := float32((r.x+r.w)*s+offset), float32((r.y+r.h)*s+offset)
	c := float32(min(r.r, r.w/2, r.h/2) * s)
	k := c * 0.5522847 // the control distance that draws a quarter circle
	z.MoveTo(x0+c, y0)
	z.LineTo(x1-c, y0)
	z.CubeTo(x1-c+k, y0, x1, y0+c-k, x1, y0+c)
	z.LineTo(x1, y1-c)
	z.CubeTo(x1, y1-c+k, x1-c+k, y1, x1-c, y1)
	z.LineTo(x0+c, y1)
	z.CubeTo(x0+c-k, y1, x0, y1-c+k, x0, y1-c)
	z.LineTo(x0, y0+c)
	z.CubeTo(x0, y0+c-k, x0+c-k, y0, x0+c, y0)
	z.ClosePath()
	rgb, _ := strconv.ParseUint(strings.TrimPrefix(r.fill, "#"), 16, 32)
	src := color.NRGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), uint8(r.opacity*255 + 0.5)}
	z.DrawOp = draw.Over
	z.Draw(img, b, image.NewUniform(src), image.Point{})
}

func svg(view, body, label string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="%s" role="img" aria-label="%s">%s</svg>`+"\n", view, label, body)
}

func lockup(w word, horizontal bool, ink, amber, textAmber string) string {
	barsX0, barsY0 := barX0, base-tallest
	barsW := barX0 + 4*barStep + barW - barsX0
	barsH := base + 4 + tallest*reflect - barsY0
	markPx := 200.0
	if horizontal {
		markPx = 120.0
	}
	m := markPx / barsH
	baseline := (base - barsY0) * m
	wordH := tallest * m * wordToBar
	s := wordH / w.height()
	wordW := w.width() * s
	mark := fmt.Sprintf(`<g transform="scale(%.5f) translate(%s,%s)">%s</g>`, m, num(-barsX0), num(-barsY0), body(markRects(ink, amber)))
	if horizontal {
		gap := 0.32 * markPx
		text := fmt.Sprintf(`<g transform="translate(%.2f,%.2f) scale(%.5f)">%s</g>`, barsW*m+gap, baseline-wordH, s, w.body(ink, textAmber))
		return svg(fmt.Sprintf("0 0 %.1f %.1f", barsW*m+gap+wordW, markPx), mark+text, "encore logo")
	}
	width := max(barsW*m, wordW)
	gap := 0.2 * markPx
	mark = fmt.Sprintf(`<g transform="translate(%.2f,0)">%s</g>`, (width-barsW*m)/2, mark)
	text := fmt.Sprintf(`<g transform="translate(%.2f,%.2f) scale(%.5f)">%s</g>`, (width-wordW)/2, markPx+gap, s, w.body(ink, textAmber))
	return svg(fmt.Sprintf("0 0 %.1f %.1f", width, markPx+gap+wordH), mark+text, "encore logo")
}

type tokens struct {
	Color struct {
		Brand   map[string]pair `json:"brand"`
		Neutral map[string]pair `json:"neutral"`
	} `json:"color"`
}

type pair struct{ Light, Dark string }

// UnmarshalJSON skips the tokens' "$note" strings, which sit beside the colors.
func (p *pair) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return nil
	}
	type plain pair
	return json.Unmarshal(data, (*plain)(p))
}

func build(brand, out, keys string) error {
	data, err := os.ReadFile(filepath.Join(brand, "tokens.json"))
	if err != nil {
		return err
	}
	var t tokens
	if err := json.Unmarshal(data, &t); err != nil {
		return fmt.Errorf("tokens.json: %w", err)
	}
	c := t.Color
	ink, amber, text := c.Brand["ink"], c.Brand["amber"], c.Brand["amber-text"]
	ground := c.Neutral["ground"]
	for _, v := range []string{ink.Light, ink.Dark, amber.Light, amber.Dark, text.Light, ground.Light, ground.Dark} {
		if len(v) != 7 {
			return fmt.Errorf("tokens.json: a color is missing or not #rrggbb: %q", v)
		}
	}
	w, err := outline(filepath.Join(brand, "fonts", "IBMPlexSans-SemiBold.ttf"))
	if err != nil {
		return err
	}

	mark := icon{scale: 1, rects: markRects(ink.Light, amber.Light)}
	reversed := icon{scale: 1, rects: markRects(ink.Dark, amber.Dark)}
	favicon := icon{ground.Dark, 20, 1, faviconRects(ink.Dark, amber.Dark)}
	dark := icon{ground.Dark, 22, 0.78, markRects(ink.Dark, amber.Dark)}
	light := icon{ground.Light, 22, 0.78, markRects(ink.Light, amber.Light)}
	wordSize := fmt.Sprintf("0 0 %s %s", num(w.width()), num(w.height()))

	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	svgs := map[string]string{
		"mark.svg":                   mark.svg("encore mark"),
		"mark-reversed.svg":          reversed.svg("encore mark"),
		"mark-mono.svg":              icon{scale: 1, rects: markRects("currentColor", "currentColor")}.svg("encore mark"),
		"favicon.svg":                favicon.svg("encore"),
		"icon-dark.svg":              dark.svg("encore"),
		"icon-light.svg":             light.svg("encore"),
		"wordmark.svg":               svg(wordSize, w.body(ink.Light, text.Light), "encore"),
		"wordmark-dark.svg":          svg(wordSize, w.body(ink.Dark, amber.Dark), "encore"),
		"lockup-horizontal.svg":      lockup(w, true, ink.Light, amber.Light, text.Light),
		"lockup-horizontal-dark.svg": lockup(w, true, ink.Dark, amber.Dark, amber.Dark),
		"lockup-stacked.svg":         lockup(w, false, ink.Light, amber.Light, text.Light),
	}
	for name, content := range svgs {
		if err := os.WriteFile(filepath.Join(out, name), []byte(content), 0o644); err != nil {
			return err
		}
	}

	pngs := []struct {
		path string
		icon icon
		size int
	}{
		{filepath.Join(out, "favicon-16.png"), favicon, 16},
		{filepath.Join(out, "favicon-32.png"), favicon, 32},
		{filepath.Join(out, "icon-512.png"), dark, 512},
		{filepath.Join(out, "mark-512.png"), mark, 512},
		{filepath.Join(out, "mark-reversed-512.png"), reversed, 512},
		// The player's Now Playing artwork, when a song has no cover: bars on nothing, dark for
		// light mode and light for dark mode.
		{filepath.Join(keys, "mark-light-mode.png"), mark, 512},
		{filepath.Join(keys, "mark-dark-mode.png"), reversed, 512},
	}
	for _, p := range pngs {
		f, err := os.Create(p.path)
		if err != nil {
			return err
		}
		err = png.Encode(f, p.icon.image(p.size))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("%s: %w", p.path, err)
		}
	}
	fmt.Printf("built %d SVGs and %d PNGs\n", len(svgs), len(pngs))
	return nil
}

func main() {
	brand := flag.String("brand", "..", "the brand folder")
	out := flag.String("out", "", "where the assets go (default <brand>/assets)")
	keys := flag.String("keys", "", "where the Now Playing artwork goes (default the media keys package)")
	flag.Parse()
	if *out == "" {
		*out = filepath.Join(*brand, "assets")
	}
	if *keys == "" {
		*keys = filepath.Join(*brand, "..", "app", "internal", "mediakeys")
	}
	if err := build(*brand, *out, *keys); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
