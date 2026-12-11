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
	b.WriteString("\n\n")
	if m.picker.open {
		b.WriteString(m.pickerView())
	} else {
		b.WriteString(m.list())
	}
	b.WriteString("\n")
	if m.viz != vizOff {
		b.WriteString(waveStyle.Render(strings.Join(m.visualizer(), "\n")))
		b.WriteString("\n")
	}
	b.WriteString(m.nowPlaying())
	b.WriteString("\n")
	b.WriteString(m.statusLine())
	if m.showHelp {
		for _, line := range helpLines {
			b.WriteString("\n" + dimStyle.Render(line))
		}
	}
	return b.String()
}

func (m *Model) visualizer() []string {
	if m.viz == vizSpectrum {
		return spectrum(m.player.Samples(spectrumSamples), m.width, vizRows)
	}
	return waveform(m.player.Samples(waveSamples), m.width, vizRows)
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
		lines = append(lines, dimStyle.Render(empty))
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
	right := fmt.Sprintf("%6s  %5.1f MB", FormatDuration(t.Duration), float64(t.Size)/1e6)
	left := fmt.Sprintf("%s%3d. %s", marker, t.N, t.Name())
	room := m.width - lipgloss.Width(right) - 1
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

func (m *Model) nowPlaying() string {
	state := m.player.State()
	if m.playing.ID == "" || state == player.Stopped {
		line := dimStyle.Render("■ nothing playing")
		return line + m.extras()
	}
	icon := "▶"
	if state == player.Paused {
		icon = "⏸"
	}
	pos, dur := m.player.Position(), m.playing.Duration
	times := FormatDuration(pos) + " / " + FormatDuration(dur)
	bar := progressBar(pos, dur, 20)
	tail := "  " + progressStyle.Render(bar) + " " + times + m.extras()
	name := ansi.Truncate(icon+" "+m.playing.Name(), max(m.width-lipgloss.Width(tail), 10), "…")
	return nowStyle.Render(name) + tail
}

func (m *Model) extras() string {
	parts := []string{fmt.Sprintf("vol %d%%", int(m.player.Volume()*100+0.5))}
	if m.shuffle {
		parts = append(parts, "shuffle")
	}
	if len(m.fetching) > 0 {
		parts = append(parts, fmt.Sprintf("finding %d…", len(m.fetching)))
	}
	return "  " + dimStyle.Render(strings.Join(parts, "  "))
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
		lines[0] = dimStyle.Render("Add " + m.selected().Name() + " to:")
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
		row := ansi.Truncate(rows[i], max(m.width, 10), "…")
		if i == m.picker.cursor {
			row = cursorStyle.Render(row + strings.Repeat(" ", max(m.width-lipgloss.Width(row), 0)))
		}
		lines = append(lines, row)
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
