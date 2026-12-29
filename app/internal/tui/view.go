package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"encore/internal/library"
	"encore/internal/protocol"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	// listPanelWidth is the left panel's width, divider excluded.
	listPanelWidth = 40
	maxStageWidth  = 96
	maxBarsWidth   = 76
)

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
	sep := m.st.line.Render("│")
	lines := make([]string, m.height)
	for i := range lines {
		if m.listHidden {
			lines[i] = stage[i]
			continue
		}
		lines[i] = left[i] + strings.Repeat(" ", max(lw-lipgloss.Width(left[i]), 0)) + sep + stage[i]
	}
	switch m.mode {
	case helping:
		overlay(lines, m.helpBox(), m.width)
	case choosingTheme:
		overlay(lines, m.themeBox(), m.width)
	case settingsOpen, editingSetting:
		overlay(lines, m.settingsBox(), m.width)
	case songInfo:
		overlay(lines, m.infoBox(time.Now()), m.width)
	case queueOpen:
		overlay(lines, m.queueBox(), m.width)
	case agentsOpen:
		overlay(lines, m.agentsBox(time.Now()), m.width)
	case similarOpen:
		overlay(lines, m.similarBox(), m.width)
	case tagging:
		if m.afterTag == songInfo {
			overlay(lines, m.infoBox(time.Now()), m.width)
		}
	}
	for i, line := range lines {
		lines[i] = m.st.fill(line, m.width)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) listWidth() int {
	if m.listHidden {
		return 0
	}
	return min(listPanelWidth, max(m.width/3, 24))
}

func (m *Model) stageWidth() int {
	if m.listHidden {
		return max(m.width, 10)
	}
	return max(m.width-m.listWidth()-1, 10)
}

// leftPanel pads the list or the picker by a row above and keeps its keys on the last row.
func (m *Model) leftPanel() []string {
	body := m.list()
	enter := "play"
	if r := m.row(); r.shelf != "" {
		enter = map[bool]string{true: "fold", false: "open"}[m.isOpen(r.shelf)]
	}
	keys := m.listHints(enter)
	if len(m.fetching) > 0 {
		keys = m.st.status.Render(fmt.Sprintf("finding %d…", len(m.fetching)))
	}
	if m.picker.open {
		body = m.pickerView()
		keys = m.keyHints([][2]string{{"enter", "choose"}, {"esc", "close"}})
	}
	var lines []string
	for _, row := range m.logo(m.listWidth() - 4) {
		lines = append(lines, "  "+row)
	}
	lines = append(lines, strings.Split(body, "\n")...)
	for len(lines) < m.height-1 {
		lines = append(lines, "")
	}
	return append(lines[:max(m.height-1, 0)], "  "+keys)
}

// listHints are the list's keys on its last row. A narrow list keeps the first and the last;
// a heading has no song to queue or like.
func (m *Model) listHints(enter string) string {
	pairs := [][2]string{{"enter", enter}, {"e", "queue"}, {"f", "like"}, {"/", "filter"}}
	if m.row().track.ID == "" {
		pairs = slices.Delete(pairs, 1, 3)
	}
	for len(pairs) > 2 && lipgloss.Width(m.hints(pairs, "  ")) > m.listWidth()-2 {
		pairs = slices.Delete(pairs, len(pairs)-2, len(pairs)-1)
	}
	return m.hints(pairs, "  ")
}

func (m *Model) keyHints(pairs [][2]string) string { return m.hints(pairs, "   ") }

func (m *Model) hints(pairs [][2]string, gap string) string {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = m.st.key.Render(p[0]) + " " + m.st.dim.Render(p[1])
	}
	return strings.Join(parts, gap)
}

// tagline is the brand's, shown under the name.
const tagline = "Turn your agents into your DJ."

// logoRows is how many rows the name, the tagline and the space after them take.
const logoRows = 3

// logo is the name, two-tone as the brand splits it, then the tagline,
// then a blank row before what follows, cut to width.
func (m *Model) logo(width int) []string {
	name := m.st.bright.Bold(true).Render("en") + m.st.key.Bold(true).Render("core")
	return []string{name, m.st.note.Render(ansi.Truncate(tagline, max(width, 1), "…")), ""}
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
	return "  " + m.st.bright.Render(name) + strings.Repeat(" ", max(w-lipgloss.Width(name)-len(count), 1)) + m.st.dim.Render(count)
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
		case m.view != nil:
			empty = "No songs here yet."
		}
		for _, line := range strings.Split(lipgloss.NewStyle().Width(m.listWidth()-4).Render(empty), "\n") {
			lines = append(lines, "  "+m.st.dim.Render(line))
		}
	}
	left := m.rowLines()
	for i := m.offset; i < len(m.rows) && m.rows[i].height() <= left; i++ {
		left -= m.rows[i].height()
		if r := m.rows[i]; r.shelf != "" {
			lines = append(lines, m.shelfHeading(i, r))
		} else {
			lines = append(lines, m.entry(i, r.track)...)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *Model) entry(i int, t library.Track) []string {
	indent := ""
	if m.shelved() {
		indent = "    "
	}
	w := m.listWidth() - 4 - len(indent)
	note := ""
	if t.ID == m.playingID() {
		note = m.st.note.Render("♪ ")
	}
	length := FormatDuration(t.Duration)
	artist := ansi.Truncate(t.Artist, max(w-len(length)-2, 4), "…")
	gap := strings.Repeat(" ", max(w-lipgloss.Width(artist)-len(length), 1))
	heart := ""
	if t.Liked != nil && *t.Liked {
		heart = "♥"
	}
	title := ansi.Truncate(t.Title, w-lipgloss.Width(note)-lipgloss.Width(heart)-1, "…")
	pad := strings.Repeat(" ", max(w-lipgloss.Width(note)-lipgloss.Width(title)-lipgloss.Width(heart), 1))
	return []string{
		m.edge(i == m.cursor) + indent + note + m.st.bright.Render(title) + pad + m.st.status.Render(heart),
		m.edge(i == m.cursor) + indent + m.st.dim.Render(artist+gap+length),
	}
}

// edge is the margin before a row, a bar when the row is the cursor's.
func (m *Model) edge(cursor bool) string {
	if cursor {
		return m.st.key.Render("▎") + " "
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
	if m.captions {
		block = append(block, m.caption(), "")
	}
	block = append(block, m.progress(inner)...)
	block = append(block, "", m.transport())
	if next := m.upNext(inner); next != "" {
		block = append(block, "", next)
	}
	lines := make([]string, h)
	// With the song list hidden the logo moves to the stage's top-left corner, so the
	// stage starts a row lower.
	first := 0
	if m.listHidden {
		first = logoRows
	}
	top := max((h-1-len(block))/2, first)
	for i, line := range block {
		if top+i < h-1 {
			lines[top+i] = center(line, w)
		}
	}
	if m.listHidden {
		for i, row := range m.logo(w - 2) {
			if i < h-1 {
				lines[i] = " " + row
			}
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
	switch {
	case m.serverGone:
		return []string{m.st.dim.Render("Server stopped"), m.st.faint.Render("a playback key starts it again")}
	case m.state.Error != "" && m.playingID() == "":
		return []string{m.st.status.Render("Stopped"), m.st.faint.Render(m.state.Error)}
	case m.playingID() == "":
		return []string{m.st.dim.Render("Nothing playing"), m.st.faint.Render("enter plays the selected song")}
	}
	lines := []string{m.st.bright.Render(m.state.Song.Title), m.st.dim.Render(m.state.Song.Artist)}
	if m.playing.ID == m.state.Song.ID && len(m.playing.Tags) > 0 {
		lines = append(lines, m.st.tag.Render(shortTags(m.playing.Tags, 60)))
	}
	return lines
}

func (m *Model) visualizer(width, rows int) []string {
	st := m.st
	if m.state.Muted {
		st = st.greyed()
	}
	if m.viz == vizSpectrum {
		return spectrumBars(m.levels, m.peaks, rows, st)
	}
	lines := waveform(m.samples, width, rows)
	for i, line := range lines {
		lines[i] = st.wave.Render(line)
	}
	return lines
}

// caption is the line being sung, or a note while it is looked up.
func (m *Model) caption() string {
	if m.finding[m.songFor] && m.songFor != "" {
		return m.st.faint.Render("finding lyrics…")
	}
	if m.state.Muted {
		return m.st.dim.Render(m.lines.At(m.state.Position))
	}
	return m.st.bright.Render(m.lines.At(m.state.Position))
}

// upNext names the songs queued to play next, as many as fit.
func (m *Model) upNext(width int) string {
	songs := m.state.Queue.UpNext
	if len(songs) == 0 {
		return ""
	}
	line := m.st.note.Render("up next") + "  "
	used := lipgloss.Width(line)
	for i, s := range songs {
		more := fmt.Sprintf("  +%d", len(songs)-i)
		name := s.Title
		if i > 0 {
			name = " · " + name
		}
		if used+lipgloss.Width(name)+len(more) > width {
			return line + m.st.faint.Render(more)
		}
		line += m.st.dim.Render(name)
		used += lipgloss.Width(name)
	}
	return line
}

// outlineBar draws the song's outline across width columns, each the loudest span under
// it, lit up to filled.
func (m *Model) outlineBar(width, filled int) string {
	var played, rest strings.Builder
	for x := range width {
		from, to := x*len(m.outline)/width, max((x+1)*len(m.outline)/width, x*len(m.outline)/width+1)
		peak := byte(0)
		for _, v := range m.outline[from:min(to, len(m.outline))] {
			peak = max(peak, v)
		}
		cell := barLevels[1+int(peak)*7/255]
		if x < filled {
			played.WriteRune(cell)
		} else {
			rest.WriteRune(cell)
		}
	}
	return m.st.accent.Render(played.String()) + m.st.line.Render(rest.String())
}

// progress is the bar, the song's outline once analyzed, then the elapsed time under its
// left end and the time left under its right.
func (m *Model) progress(width int) []string {
	pos, dur := 0.0, 0.0
	if m.playingID() != "" {
		pos, dur = m.state.Position, m.state.Song.Duration
	}
	filled := 0
	if dur > 0 {
		filled = min(max(int(pos/dur*float64(width)), 0), width)
	}
	bar := m.st.accent.Render(strings.Repeat("━", filled)) + m.st.line.Render(strings.Repeat("━", width-filled))
	if len(m.outline) > 0 && m.songFor == m.playingID() && m.playingID() != "" {
		bar = m.outlineBar(width, filled)
	}
	elapsed, left := FormatDuration(pos), "-"+FormatDuration(max(dur-pos, 0))
	times := m.st.bright.Render(elapsed) + strings.Repeat(" ", max(width-len(elapsed)-len(left), 1)) + m.st.dim.Render(left)
	return []string{bar, times}
}

// transport is the previous, play or pause and next marks, with the volume to the left
// and loop, shuffle and level, when on, to the right. Both sides are as wide as the wider
// one, so the play mark stays centered.
func (m *Model) transport() string {
	icon := "▶"
	if m.state.State == protocol.Playing {
		icon = "❚❚"
	}
	vol := fmt.Sprintf("vol %d%%", int(m.state.Volume*100+0.5))
	if m.state.Muted {
		vol = "muted"
	}
	var modes []string
	if m.state.Loop {
		modes = append(modes, "loop")
	}
	if m.state.Shuffle {
		modes = append(modes, "shuffle")
	}
	if m.settings.LevelOn() {
		modes = append(modes, "level")
	}
	on := strings.Join(modes, " ")
	side := max(13, len(on))
	return m.st.faint.Render(fmt.Sprintf("%*s", side, vol)) + "      " + m.st.faint.Render("«") + "      " +
		m.st.bright.Render(icon) + "      " + m.st.faint.Render("»") + "      " + m.st.tag.Render(fmt.Sprintf("%-*s", side, on))
}

// bottomLine is the prompt while typing, else the latest message, else the keys.
func (m *Model) bottomLine() string {
	if m.mode == filtering || m.mode == adding || m.mode == renaming || m.mode == naming || m.mode == renamingPlaylist || m.mode == tagging || m.mode == shelving {
		return m.input.View()
	}
	if m.status != "" {
		return m.statusStyle().Render(m.status)
	}
	hints := m.keyHints([][2]string{{"space", "play"}, {"←/→", "seek"}, {"n/p", "next"}, {"+/-", "volume"}, {"v", vizNames[m.viz]}})
	captions := m.st.key.Render("c") + " " + m.st.dim.Render("captions")
	if m.captions {
		captions = m.st.key.Render("c") + " " + m.st.bright.Render("captions")
	}
	return hints + "   " + captions + "   " + m.keyHints([][2]string{{"?", "keys"}})
}

// statusStyle mixes the message color toward the background as it fades. A theme that
// keeps the terminal's colors has no background to mix toward, so it shows the message whole.
func (m *Model) statusStyle() lipgloss.Style {
	if m.theme.bg == "" {
		return m.st.status
	}
	fade := m.statusFade
	if m.status != m.statusShown {
		fade = 0
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(blend(m.theme.bg, m.theme.amber, fade)))
}

func (m *Model) pickerView() string {
	if m.picker.purpose == pickSource {
		return m.browseView()
	}
	h := m.listHeight()
	lines := []string{"  " + m.st.bright.Render("Show which songs?"), ""}
	if m.picker.purpose == pickAddTo {
		lines[0] = "  " + m.st.bright.Render(ansi.Truncate("Add "+m.selected().Title+" to", m.listWidth()-4, "…"))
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
		lines = append(lines, m.edge(i == m.picker.cursor)+m.st.text.Render(ansi.Truncate(rows[i], m.listWidth()-4, "…")))
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
