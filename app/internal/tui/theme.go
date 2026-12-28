package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// A theme's colors take their roles from deck's skins: bg and fg the screen, muted the
// secondary text, key the key hints and the cursor, accent and violet the ends of the
// spectrum (deck's new and modify colors) and amber the peaks and messages (pending).
type theme struct {
	name                       string
	bg, fg, muted, faint, line string
	key, accent, violet, amber string
	reflection                 [reflectionRows]string
	gradientFrom, gradientTo   string
	// mark, when set, is a second accent for the waveform, the peak caps and the small marks
	// around the song, which otherwise share the colors above.
	mark string
}

// themes are encore's two first, encore as the default, then STACK's, deck's shipped
// palettes, encore's synthwave and tape-amber, two well-known editor palettes, and deck's
// terminal last.
var themes = []theme{
	// encore is the brand's Stage palette: warm near-black, off-white ink, amber light.
	deckTheme("encore", "#0F0C09", "#F4EEE6", "#A89B8C", "#F59E0B", "#F59E0B", "#FDE68A", "#FDE68A"),
	deckTheme("encore-light", "#FAF7F2", "#1C1714", "#6B5F52", "#B45309", "#D97706", "#B45309", "#92400E"),
	// stack is the STACK brand on its darkest gray: gray ink, STACK Green as the one
	// emphasis, its gradient greens for the spectrum and the yellow accent for messages. The
	// purple is the brand's #4341BC lightened toward the ink, as it is too dim to read on the gray.
	deckTheme("stack", "#1C1C1C", "#F4F4F4", "#8C8C8C", "#33B270", "#33B270", "#008E4A", "#FFDB45").marked("#8180D0"),
	deckTheme("deck-dark", "#1a1b1e", "#e6e7ea", "#8a8f99", "#8b9cf7", "#4aa8f0", "#c987e0", "#e5b447"),
	deckTheme("deck-light", "#fcfcfb", "#1f2328", "#6b7078", "#4b57d6", "#0b66c3", "#8a3fb0", "#8f5f00"),
	deckTheme("deck-cb-dark", "#1a1b1e", "#e6e7ea", "#8a8f99", "#8a93a6", "#2fd0e0", "#d28bd0", "#f4e225"),
	deckTheme("deck-cb-light", "#fcfcfb", "#1f2328", "#6b7078", "#5a6270", "#1b636a", "#8a3a8c", "#9b6a08"),
	deckTheme("deepspan", "#090b12", "#eaebf4", "#969db6", "#a5b4fc", "#60a5fa", "#a78bfa", "#d29922"),
	deckTheme("synthwave", "#1a1033", "#f4eefc", "#9a86c2", "#ff7edb", "#ff4fa3", "#36e2f6", "#fede5d"),
	deckTheme("tape-amber", "#17110a", "#f5e6c8", "#a08a68", "#ffb347", "#e8590c", "#ffc14d", "#fff0c2"),
	deckTheme("catppuccin-mocha", "#1e1e2e", "#cdd6f4", "#a6adc8", "#b4befe", "#89b4fa", "#cba6f7", "#fab387"),
	deckTheme("tokyo-night", "#1a1b26", "#c0caf5", "#737aa2", "#7aa2f7", "#7dcfff", "#bb9af7", "#ff9e64"),
	{
		name: "terminal", muted: "244", faint: "240", line: "237",
		key: "4", accent: "6", violet: "5", amber: "3",
		reflection:   [reflectionRows]string{"238", "236", "234"},
		gradientFrom: "#d6d6d6", gradientTo: "#9c88a8",
	},
}

// deckTheme derives the fainter shades a palette does not set by mixing toward its background.
func deckTheme(name, bg, fg, muted, key, accent, violet, amber string) theme {
	mid := blend(accent, violet, 0.5)
	return theme{
		name: name, bg: bg, fg: fg, muted: muted, key: key, accent: accent, violet: violet, amber: amber,
		faint:        blend(muted, bg, 0.35),
		line:         blend(muted, bg, 0.7),
		reflection:   [reflectionRows]string{blend(mid, bg, 0.7), blend(mid, bg, 0.8), blend(mid, bg, 0.9)},
		gradientFrom: accent, gradientTo: violet,
	}
}

// marked is t with c as its second accent, shown in the picker in place of the violet.
func (t theme) marked(c string) theme {
	t.mark, t.violet = c, c
	return t
}

func themeNamed(name string) theme {
	for _, t := range themes {
		if t.name == name {
			return t
		}
	}
	return themes[0]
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
	if t.mark != "" {
		s.wave, s.peak, s.note, s.tag = fg(t.mark), fg(t.mark), fg(t.mark), fg(t.mark)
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
