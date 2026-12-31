package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// A theme's colors take these roles: bg and fg the screen, muted the secondary text, key the
// key hints and the cursor, accent and violet the ends of the spectrum, and amber the peaks and
// messages.
type theme struct {
	name                       string
	bg, fg, muted, faint, line string
	key, accent, violet, amber string
	reflection                 [reflectionRows]string
	gradientFrom, gradientTo   string
}

// newTheme derives the fainter shades a palette does not set by mixing toward its background.
func newTheme(name, bg, fg, muted, key, accent, violet, amber string) theme {
	mid := blend(accent, violet, 0.5)
	return theme{
		name: name, bg: bg, fg: fg, muted: muted, key: key, accent: accent, violet: violet, amber: amber,
		faint:        blend(muted, bg, 0.35),
		line:         blend(muted, bg, 0.7),
		reflection:   [reflectionRows]string{blend(mid, bg, 0.7), blend(mid, bg, 0.8), blend(mid, bg, 0.9)},
		gradientFrom: accent, gradientTo: violet,
	}
}

type styles struct {
	bright, text, dim, faint, line, key, accent, status, peak lipgloss.Style
	wave, note, tag                                           lipgloss.Style
	reflection                                                [reflectionRows]lipgloss.Style
	from, to                                                  string
	// flat, when set, colors every bar alike instead of along the gradient.
	flat *lipgloss.Style
	// paint starts the background and dialog a modal's; empty when the theme keeps the
	// terminal's.
	paint, dialog string
}

func newStyles(t theme) styles {
	fg := func(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }
	s := styles{
		bright: lipgloss.NewStyle().Bold(true), text: lipgloss.NewStyle(),
		dim: fg(t.muted), faint: fg(t.faint), line: fg(t.line), key: fg(t.key),
		accent: fg(t.accent), status: fg(t.amber), peak: fg(t.amber),
		wave: fg(t.accent), note: fg(t.key), tag: fg(t.faint),
		from: t.gradientFrom, to: t.gradientTo,
	}
	if t.fg != "" {
		s.bright, s.text = s.bright.Foreground(lipgloss.Color(t.fg)), fg(t.fg)
	}
	for i, c := range t.reflection {
		s.reflection[i] = fg(c)
	}
	if t.bg != "" {
		s.paint, s.dialog = background(t.bg), background(blend(t.bg, t.fg, 0.06))
	}
	return s
}

// background is the escape sequence that starts c as the background, empty when the
// terminal shows no color.
func background(c string) string {
	r := lipgloss.NewStyle().Background(lipgloss.Color(c)).Render("x")
	return r[:strings.Index(r, "x")]
}

// greyed is these styles for a muted player: the visualizer keeps moving, in the theme's
// muted grey, like a picture with the sound off.
func (s styles) greyed() styles {
	g := s
	flat := s.dim
	g.flat, g.peak, g.wave = &flat, s.faint, s.dim
	return g
}

// bar is the gradient's color for bar i of n.
func (s styles) bar(i, n int) lipgloss.Style {
	if s.flat != nil {
		return *s.flat
	}
	t := 0.0
	if n > 1 {
		t = float64(i) / float64(n-1)
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(blend(s.from, s.to, t)))
}

func (s styles) fill(line string, width int) string {
	return paintWith(s.paint, line, width)
}

// paintWith paints the background seq under a line, including after each reset inside
// it, and pads it to width.
func paintWith(seq, line string, width int) string {
	if seq == "" {
		return line
	}
	pad := strings.Repeat(" ", max(width-lipgloss.Width(line), 0))
	return seq + strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+seq) + pad + "\x1b[0m"
}

// blend mixes two #rrggbb colors, t of the way from a to b.
func blend(a, b string, t float64) string {
	ca, cb := rgb(a), rgb(b)
	var out [3]int
	for i := range out {
		out[i] = int(float64(ca[i]) + (float64(cb[i])-float64(ca[i]))*t + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func rgb(hex string) [3]int {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return [3]int{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}
