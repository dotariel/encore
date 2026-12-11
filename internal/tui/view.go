package tui

import (
	"fmt"
	"strings"

	"tapedeck/internal/library"
	"tapedeck/internal/player"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("10"))
	dimStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	cursorStyle   = lipgloss.NewStyle().Reverse(true)
	playingStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	nowStyle      = lipgloss.NewStyle().Bold(true)
	statusStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	progressStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	waveStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
)

var helpLines = []string{
	"enter play  space pause  ←/→ 5s  H/L 30s  +/- volume  n/p next/prev  s shuffle  v visualizer",
	"/ filter  esc clear  a add  r rename  d delete  i import from leaf  R reload  q quit",
	"tab playlists  o add to playlist  x remove from playlist  J/K move in playlist",
}

func FormatDuration(seconds float64) string {
	s := int(seconds)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (m *Model) View() string {
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteString("\n")
	left := m.list()
	if m.picker.open {
		left = m.pickerView()
	}
	lw := m.listWidth()
	stage := m.stage()
	sep := dimStyle.Render("│")
	for i, line := range strings.Split(left, "\n") {
		b.WriteString(line + strings.Repeat(" ", max(lw-lipgloss.Width(line), 0)) + sep + " " + stage[i] + "\n")
	}
	b.WriteString(m.statusLine())
	if m.showHelp {
		for _, line := range helpLines {
			b.WriteString("\n" + dimStyle.Render(line))
		}
	}
	return b.String()
}

// listWidth is the left panel's share of the screen; the rest, after the divider, is
// the stage.
func (m *Model) listWidth() int {
	return max(m.width*2/5, 20)
}

func (m *Model) stageWidth() int {
	return max(m.width-m.listWidth()-2, 10)
}

// stage draws the visualizer with the song's details under it, centered in the panel.
func (m *Model) stage() []string {
	w, h := m.stageWidth(), m.listHeight()
	info := m.nowPlaying(w)
	var block []string
	if m.viz != vizOff {
		vizH := min(max(h-len(info)-3, 2), maxVizRows)
		block = append(block, m.visualizer(w-4, vizH)...)
		block = append(block, "")
	}
	block = append(block, info...)
	lines := make([]string, h)
	top := max((h-len(block))/2, 0)
	for i, line := range block {
		if top+i < h {
			lines[top+i] = center(line, w)
		}
	}
	return lines
}

func center(line string, width int) string {
	line = ansi.Truncate(line, width, "…")
	return strings.Repeat(" ", max((width-lipgloss.Width(line))/2, 0)) + line
}

func (m *Model) visualizer(width, rows int) []string {
	var lines []string
	if m.viz == vizSpectrum {
		lines = spectrum(m.player.Samples(spectrumSamples), width, rows)
	} else {
		lines = waveform(m.player.Samples(waveSamples), width, rows)
	}
	for i, line := range lines {
		lines[i] = waveStyle.Render(line)
	}
	return lines
}

func (m *Model) header() string {
	count := fmt.Sprintf("%d songs", len(m.source))
	if m.filter != "" {
		count = fmt.Sprintf("%d of %d songs matching %q", len(m.visible), len(m.source), m.filter)
	}
	return titleStyle.Render("tapedeck") + "  " + nowStyle.Render(m.sourceName()) + "  " +
		dimStyle.Render(count+"  tab playlists  ? keys")
}

func (m *Model) list() string {
	h := m.listHeight()
	lines := make([]string, 0, h)
	if len(m.visible) == 0 {
		empty := "No songs. Press a to add one, or i to import leaf's."
		switch {
		case m.filter != "":
			empty = "Nothing matches. esc clears the filter."
		case m.playlist != nil:
			empty = "This playlist is empty. In All songs (tab), o adds a song to it."
		}
		lines = append(lines, dimStyle.Render(ansi.Truncate(empty, m.listWidth(), "…")))
	}
	end := min(m.offset+h, len(m.visible))
	for i := m.offset; i < end; i++ {
		lines = append(lines, m.row(i, m.visible[i]))
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m *Model) row(i int, t library.Track) string {
	marker := "  "
	if t.ID == m.playing.ID {
		marker = "♪ "
	}
	right := FormatDuration(t.Duration) + " "
	left := fmt.Sprintf("%s%3d. %s", marker, t.N, t.Name())
	room := m.listWidth() - lipgloss.Width(right) - 1
	left = ansi.Truncate(left, max(room, 10), "…")
	line := left + strings.Repeat(" ", max(room-lipgloss.Width(left), 1)) + right
	switch {
	case i == m.cursor:
		return cursorStyle.Render(line)
	case t.ID == m.playing.ID:
		return playingStyle.Render(line)
	}
	return line
}

// nowPlaying is the song's name, its progress and the player's settings, one per line.
func (m *Model) nowPlaying(width int) []string {
	state := m.player.State()
	if m.playing.ID == "" || state == player.Stopped {
		return []string{dimStyle.Render("■ nothing playing"), "", m.extras()}
	}
	icon := "▶"
	if state == player.Paused {
		icon = "⏸"
	}
	name := m.playing.Title
	if m.playing.Artist != "" {
		name = m.playing.Artist + " — " + m.playing.Title
	}
	pos, dur := m.player.Position(), m.playing.Duration
	bar := progressBar(pos, dur, min(max(width-14, 10), 40))
	return []string{
		nowStyle.Render(icon + "  " + name),
		FormatDuration(pos) + " " + progressStyle.Render(bar) + " " + FormatDuration(dur),
		m.extras(),
	}
}

func (m *Model) extras() string {
	parts := []string{fmt.Sprintf("vol %d%%", int(m.player.Volume()*100+0.5))}
	if m.shuffle {
		parts = append(parts, "shuffle")
	}
	if len(m.fetching) > 0 {
		parts = append(parts, fmt.Sprintf("finding %d…", len(m.fetching)))
	}
	return dimStyle.Render(strings.Join(parts, "   "))
}

func progressBar(pos, dur float64, width int) string {
	if dur <= 0 {
		return strings.Repeat("─", width)
	}
	filled := min(max(int(pos/dur*float64(width)), 0), width)
	return strings.Repeat("━", filled) + strings.Repeat("─", width-filled)
}

func (m *Model) statusLine() string {
	if m.mode == filtering || m.mode == adding || m.mode == renaming || m.mode == naming || m.mode == renamingPlaylist {
		return m.input.View()
	}
	return statusStyle.Render(ansi.Truncate(m.status, max(m.width, 10), "…"))
}

func (m *Model) pickerView() string {
	h := m.listHeight()
	lines := []string{dimStyle.Render("Show which songs?")}
	if m.picker.purpose == pickAddTo {
		lines[0] = dimStyle.Render(ansi.Truncate("Add "+m.selected().Name()+" to:", m.listWidth(), "…"))
	}
	var rows []string
	if m.picker.purpose == pickSource {
		mark := "  "
		if m.playlist == nil {
			mark = "• "
		}
		rows = append(rows, fmt.Sprintf("%sAll songs  (%d)", mark, len(m.tracks)))
	}
	for _, p := range m.playlists {
		mark := "  "
		switch {
		case m.picker.purpose == pickSource && m.playlist != nil && p.Same(*m.playlist):
			mark = "• "
		case m.picker.purpose == pickAddTo && p.Has(m.selected().ID):
			mark = "✓ "
		}
		rows = append(rows, fmt.Sprintf("%s%s  (%d)", mark, p.Name, len(p.Songs(m.tracks))))
	}
	if m.picker.purpose == pickAddTo {
		rows = append(rows, "+ New playlist…")
	}
	start := max(m.picker.cursor-(h-2), 0)
	for i := start; i < len(rows) && len(lines) < h; i++ {
		row := ansi.Truncate(rows[i], m.listWidth(), "…")
		if i == m.picker.cursor {
			row = cursorStyle.Render(row + strings.Repeat(" ", max(m.listWidth()-lipgloss.Width(row), 0)))
		}
		lines = append(lines, row)
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
