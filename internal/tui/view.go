package tui

import (
	"fmt"
	"strings"

	"tapedeck/internal/library"
	"tapedeck/internal/player"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	// listPanelWidth is the left panel's width, divider excluded.
	listPanelWidth = 40
	maxStageWidth  = 96
	maxBarsWidth   = 76
)

var (
	brightStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
	textStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	faintStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	lineStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("237"))
	statusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	waveStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
)

var helpLines = []string{
	"enter play  space pause  ←/→ 5s  H/L 30s  +/- volume  n/p next/prev  s shuffle",
	"/ filter  esc clear  a add  r rename  d delete  i import from leaf  R reload  q quit",
	"tab playlists  o add to playlist  x remove from playlist  J/K move in playlist  v visualizer",
}

func FormatDuration(seconds float64) string {
	s := int(seconds)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// View is two panels the height of the window: the song list, then a divider and the
// stage, where the playing song sits centered over the controls.
func (m *Model) View() string {
	left := m.leftPanel()
	stage := m.stage()
	lw := m.listWidth()
	sep := lineStyle.Render("│")
	lines := make([]string, m.height)
	for i := range lines {
		lines[i] = left[i] + strings.Repeat(" ", max(lw-lipgloss.Width(left[i]), 0)) + sep + stage[i]
	}
	return strings.Join(lines, "\n")
}

func (m *Model) listWidth() int {
	return min(listPanelWidth, max(m.width/3, 24))
}

func (m *Model) stageWidth() int {
	return max(m.width-m.listWidth()-1, 10)
}

// leftPanel pads the list or the picker by a row above and keeps its keys on the last row.
func (m *Model) leftPanel() []string {
	body := m.list()
	keys := keyHints([][2]string{{"enter", "play"}, {"/", "filter"}})
	if len(m.fetching) > 0 {
		keys = statusStyle.Render(fmt.Sprintf("finding %d…", len(m.fetching)))
	}
	if m.picker.open {
		body = m.pickerView()
		keys = keyHints([][2]string{{"enter", "choose"}, {"esc", "close"}})
	}
	lines := append([]string{""}, strings.Split(body, "\n")...)
	for len(lines) < m.height-1 {
		lines = append(lines, "")
	}
	return append(lines[:max(m.height-1, 0)], "  "+keys)
}

func keyHints(pairs [][2]string) string {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = dimStyle.Render(p[0]) + " " + faintStyle.Render(p[1])
	}
	return strings.Join(parts, "   ")
}

// heading names the songs shown, with the filter if any, and counts them on the right.
func (m *Model) heading() string {
	w := m.listWidth() - 4
	count := fmt.Sprintf("%d", len(m.source))
	name := m.sourceName()
	if m.filter != "" {
		count = fmt.Sprintf("%d of %d", len(m.visible), len(m.source))
		name += "  /" + m.filter
	}
	name = ansi.Truncate(name, max(w-len(count)-2, 4), "…")
	return "  " + brightStyle.Render(name) + strings.Repeat(" ", max(w-lipgloss.Width(name)-len(count), 1)) + dimStyle.Render(count)
}

// list shows each song on two lines: the title, then the artist and the length.
func (m *Model) list() string {
	lines := []string{m.heading(), ""}
	if len(m.visible) == 0 {
		empty := "No songs. Press a to add one, or i to import leaf's."
		switch {
		case m.filter != "":
			empty = "Nothing matches. esc clears the filter."
		case m.playlist != nil:
			empty = "This playlist is empty. In All songs (tab), o adds a song to it."
		}
		for _, line := range strings.Split(lipgloss.NewStyle().Width(m.listWidth()-4).Render(empty), "\n") {
			lines = append(lines, "  "+dimStyle.Render(line))
		}
	}
	end := min(m.offset+m.pageSize(), len(m.visible))
	for i := m.offset; i < end; i++ {
		lines = append(lines, m.entry(i, m.visible[i])...)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) entry(i int, t library.Track) []string {
	w := m.listWidth() - 4
	title := t.Title
	if t.ID == m.playing.ID {
		title = "♪ " + title
	}
	length := FormatDuration(t.Duration)
	artist := ansi.Truncate(t.Artist, max(w-len(length)-2, 4), "…")
	gap := strings.Repeat(" ", max(w-lipgloss.Width(artist)-len(length), 1))
	return []string{
		m.edge(i == m.cursor) + brightStyle.Render(ansi.Truncate(title, w, "…")),
		m.edge(i == m.cursor) + dimStyle.Render(artist+gap+length),
	}
}

// edge is the margin before a row, a bar when the row is the cursor's.
func (m *Model) edge(cursor bool) string {
	if cursor {
		return brightStyle.Render("▎") + " "
	}
	return "  "
}

// stage centers the song, the visualizer, the progress and the transport in the panel,
// with the keys, a prompt or the latest message on its last row.
func (m *Model) stage() []string {
	w, h := m.stageWidth(), m.height
	inner := min(w-8, maxStageWidth)
	block := m.songLines()
	block = append(block, "", "", "")
	if m.viz != vizOff {
		block = append(block, m.visualizer(min(inner, maxBarsWidth), min(max(h-22, 3), maxVizRows))...)
		block = append(block, "", "")
	}
	block = append(block, m.progress(inner)...)
	block = append(block, "", m.transport())
	if m.showHelp {
		block = append(block, "")
		for _, line := range helpLines {
			block = append(block, dimStyle.Render(line))
		}
	}
	lines := make([]string, h)
	top := max((h-1-len(block))/2, 0)
	for i, line := range block {
		if top+i < h-1 {
			lines[top+i] = center(line, w)
		}
	}
	if h > 0 {
		lines[h-1] = center(m.bottomLine(), w)
	}
	return lines
}

func center(line string, width int) string {
	line = ansi.Truncate(line, width, "…")
	return strings.Repeat(" ", max((width-lipgloss.Width(line))/2, 0)) + line
}

func (m *Model) songLines() []string {
	if m.playing.ID == "" || m.player.State() == player.Stopped {
		return []string{dimStyle.Render("Nothing playing"), faintStyle.Render("enter plays the selected song")}
	}
	return []string{brightStyle.Render(m.playing.Title), dimStyle.Render(m.playing.Artist)}
}

func (m *Model) visualizer(width, rows int) []string {
	if m.viz == vizSpectrum {
		return spectrumBars(m.levels, m.peaks, rows)
	}
	lines := waveform(m.player.Samples(waveSamples), width, rows)
	for i, line := range lines {
		lines[i] = waveStyle.Render(line)
	}
	return lines
}

// progress is the bar, then the elapsed time under its left end and the time left
// under its right.
func (m *Model) progress(width int) []string {
	pos, dur := 0.0, 0.0
	if m.playing.ID != "" && m.player.State() != player.Stopped {
		pos, dur = m.player.Position(), m.playing.Duration
	}
	filled := 0
	if dur > 0 {
		filled = min(max(int(pos/dur*float64(width)), 0), width)
	}
	bar := brightStyle.Render(strings.Repeat("━", filled)) + lineStyle.Render(strings.Repeat("━", width-filled))
	elapsed, left := FormatDuration(pos), "-"+FormatDuration(max(dur-pos, 0))
	times := brightStyle.Render(elapsed) + strings.Repeat(" ", max(width-len(elapsed)-len(left), 1)) + dimStyle.Render(left)
	return []string{bar, times}
}

// transport is the previous, play or pause and next marks, with the volume to the left
// and shuffle, when on, to the right.
func (m *Model) transport() string {
	icon := "▶"
	if m.player.State() == player.Playing {
		icon = "❚❚"
	}
	vol := fmt.Sprintf("vol %d%%", int(m.player.Volume()*100+0.5))
	shuffle := strings.Repeat(" ", len("shuffle"))
	if m.shuffle {
		shuffle = "shuffle"
	}
	return faintStyle.Render(fmt.Sprintf("%-7s", vol)) + "      " + faintStyle.Render("«") + "      " +
		brightStyle.Render(icon) + "      " + faintStyle.Render("»") + "      " + faintStyle.Render(shuffle)
}

// bottomLine is the prompt while typing, else the latest message, else the keys.
func (m *Model) bottomLine() string {
	if m.mode == filtering || m.mode == adding || m.mode == renaming || m.mode == naming || m.mode == renamingPlaylist {
		return m.input.View()
	}
	if m.status != "" {
		return statusStyle.Render(m.status)
	}
	return keyHints([][2]string{{"space", "play"}, {"←/→", "seek"}, {"n/p", "next"}, {"+/-", "volume"}, {"v", vizNames[m.viz]}, {"?", "keys"}})
}

func (m *Model) pickerView() string {
	h := m.listHeight()
	lines := []string{"  " + brightStyle.Render("Show which songs?"), ""}
	if m.picker.purpose == pickAddTo {
		lines[0] = "  " + brightStyle.Render(ansi.Truncate("Add "+m.selected().Title+" to", m.listWidth()-4, "…"))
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
	start := max(m.picker.cursor-(h-3), 0)
	for i := start; i < len(rows) && len(lines) < h; i++ {
		lines = append(lines, m.edge(i == m.picker.cursor)+textStyle.Render(ansi.Truncate(rows[i], m.listWidth()-4, "…")))
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
