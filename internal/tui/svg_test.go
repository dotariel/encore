//go:build screenshots

package tui

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// svgFrame draws a terminal frame as an SVG on a fixed cell grid: text in runs pinned to
// their column, block and box characters as shapes, so it lines up in any viewer's font.

const (
	cellW, cellH = 8.4, 18.0
	fontSize     = 14
	pad          = 24.0
	chrome       = 30.0
)

type cellStyle struct {
	fg, bg string
	bold   bool
}

type cell struct {
	r     rune
	style cellStyle
	wide  bool
}

func parseFrame(frame string, fg string) [][]cell {
	var rows [][]cell
	for _, line := range strings.Split(frame, "\n") {
		var row []cell
		st := cellStyle{fg: fg}
		for i := 0; i < len(line); {
			if line[i] == 0x1b && i+1 < len(line) && line[i+1] == '[' {
				j := i + 2
				for j < len(line) && (line[j] < 0x40 || line[j] > 0x7e) {
					j++
				}
				if j < len(line) && line[j] == 'm' {
					st = applySGR(st, line[i+2:j], fg)
				}
				i = j + 1
				continue
			}
			r, size := rune(line[i]), 1
			if r >= 0x80 {
				for _, rr := range line[i:] {
					r = rr
					break
				}
				size = len(string(r))
			}
			i += size
			w := ansi.StringWidth(string(r))
			if w == 0 {
				continue
			}
			row = append(row, cell{r: r, style: st})
			if w == 2 {
				row = append(row, cell{r: 0, style: st, wide: true})
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func applySGR(st cellStyle, params, fg string) cellStyle {
	if params == "" {
		return cellStyle{fg: fg}
	}
	p := strings.Split(params, ";")
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case "0":
			st = cellStyle{fg: fg}
		case "1":
			st.bold = true
		case "22":
			st.bold = false
		case "39":
			st.fg = fg
		case "49":
			st.bg = ""
		case "38", "48":
			if i+4 < len(p) && p[i+1] == "2" {
				r, _ := strconv.Atoi(p[i+2])
				g, _ := strconv.Atoi(p[i+3])
				b, _ := strconv.Atoi(p[i+4])
				c := fmt.Sprintf("#%02X%02X%02X", r, g, b)
				if p[i] == "38" {
					st.fg = c
				} else {
					st.bg = c
				}
				i += 4
			}
		}
	}
	return st
}

// blockShape returns the part of the cell a block element fills, as fractions.
func blockShape(r rune) (x, y, w, h float64, ok bool) {
	switch {
	case r >= '▁' && r <= '█':
		f := float64(r-'▁'+1) / 8
		return 0, 1 - f, 1, f, true
	case r == '▀':
		return 0, 0, 1, 0.5, true
	case r >= '▉' && r <= '▏':
		f := float64('▏'-r+1) / 8
		return 0, 0, f, 1, true
	case r == '▐':
		return 0.5, 0, 0.5, 1, true
	}
	return 0, 0, 0, 0, false
}

// boxPath draws a box-drawing character as strokes through the cell's middle.
func boxPath(r rune, x, y float64) (string, bool) {
	mx, my := x+cellW/2, y+cellH/2
	right, bottom := x+cellW, y+cellH
	switch r {
	case '─':
		return fmt.Sprintf("M%.1f %.1fH%.1f", x, my, right), true
	case '│':
		return fmt.Sprintf("M%.1f %.1fV%.1f", mx, y, bottom), true
	case '╭', '┌':
		return fmt.Sprintf("M%.1f %.1fV%.1fQ%.1f %.1f %.1f %.1fH%.1f", mx, bottom, my+4, mx, my, mx+4, my, right), true
	case '╮', '┐':
		return fmt.Sprintf("M%.1f %.1fH%.1fQ%.1f %.1f %.1f %.1fV%.1f", x, my, mx-4, mx, my, mx, my+4, bottom), true
	case '╰', '└':
		return fmt.Sprintf("M%.1f %.1fV%.1fQ%.1f %.1f %.1f %.1fH%.1f", mx, y, my-4, mx, my, mx+4, my, right), true
	case '╯', '┘':
		return fmt.Sprintf("M%.1f %.1fH%.1fQ%.1f %.1f %.1f %.1fV%.1f", x, my, mx-4, mx, my, mx, my-4, y), true
	}
	return "", false
}

func svgFrame(frame string, cols, lines int, bg, fg string) string {
	rows := parseFrame(frame, fg)
	width := pad*2 + float64(cols)*cellW
	height := chrome + pad*2 + float64(lines)*cellH
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`+"\n", width, height, width, height)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" rx="10" fill="%s"/>`+"\n", bg)
	for i, c := range []string{"#FF5F57", "#FEBC2E", "#28C840"} {
		fmt.Fprintf(&b, `<circle cx="%.0f" cy="18" r="6" fill="%s"/>`+"\n", pad+float64(i)*20, c)
	}
	fmt.Fprintf(&b, `<g font-family="'JetBrains Mono','SF Mono',Menlo,Consolas,'DejaVu Sans Mono',monospace" font-size="%d" xml:space="preserve">`+"\n", fontSize)
	top := chrome + pad
	for y, row := range rows {
		if y >= lines {
			break
		}
		ry := top + float64(y)*cellH
		for x := 0; x < len(row); {
			if row[x].style.bg == "" {
				x++
				continue
			}
			end := x
			for end < len(row) && row[end].style.bg == row[x].style.bg {
				end++
			}
			fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`+"\n", pad+float64(x)*cellW, ry, float64(end-x)*cellW+0.5, cellH+0.5, row[x].style.bg)
			x = end
		}
		for x := 0; x < len(row); {
			c := row[x]
			cx := pad + float64(x)*cellW
			if bx, by, bw, bh, ok := blockShape(c.r); ok {
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`+"\n", cx+bx*cellW, ry+by*cellH, bw*cellW+0.3, bh*cellH+0.3, c.style.fg)
				x++
				continue
			}
			if d, ok := boxPath(c.r, cx, ry); ok {
				fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="1.2"/>`+"\n", d, c.style.fg)
				x++
				continue
			}
			if c.r == ' ' || c.wide {
				x++
				continue
			}
			end := x
			var text strings.Builder
			for end < len(row) && row[end].style == c.style && row[end].r != ' ' && !row[end].wide {
				if _, _, _, _, ok := blockShape(row[end].r); ok {
					break
				}
				if _, ok := boxPath(row[end].r, 0, 0); ok {
					break
				}
				text.WriteRune(row[end].r)
				end++
			}
			for end < len(row) && row[end].wide {
				end++
			}
			weight := ""
			if c.style.bold {
				weight = ` font-weight="bold"`
			}
			n := end - x
			fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" fill="%s"%s textLength="%.1f" lengthAdjust="spacingAndGlyphs">%s</text>`+"\n", cx, ry+cellH*0.74, c.style.fg, weight, float64(n)*cellW, html.EscapeString(text.String()))
			x = end
		}
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}
