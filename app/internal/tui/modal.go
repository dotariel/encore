package tui

import (
	"strings"

	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type keyGroup struct {
	name string
	keys [][2]string
}

// helpGroups are laid out three columns wide when the window has room, else two.
var helpGroups = [][]keyGroup{
	{
		{"Playing song", [][2]string{{"space", "pause"}, {"←/→", "seek 5s"}, {"H/L", "seek 30s"}, {"n/p", "next, previous"}, {".", "loop"}, {"c", "captions"}, {"w", "go to it"}}},
		{"Selected song", [][2]string{{"enter", "play now"}, {"e", "add to queue"}, {"m", "everything about it"}, {"f", "like"}, {"F", "dislike"}, {"t", "tags"}, {"S", "find similar songs"}, {"o", "add to playlist"}, {"O", "put on a shelf"}, {"r", "rename"}, {"d", "delete"}}},
	},
	{
		{"List", [][2]string{{"P", "play the list"}, {"/", "filter"}, {"esc", "clear filter"}, {"tab", "browse, playlists"}, {"z", "fold this shelf"}, {"Z", "fold or open all"}, {"x", "remove from playlist"}, {"J/K", "move in playlist"}, {"b", "show or hide"}, {"a", "add a song"}, {"i", "import from leaf"}, {"R", "reload"}}},
	},
	{
		{"App", [][2]string{{"u", "queue"}, {"E", "clear queue"}, {"s", "shuffle"}, {"+/-", "volume"}, {"M", "mute"}, {"N", "leveling"}, {"v", "visualizer"}, {"A", "agents"}, {"T", "theme"}, {",", "settings"}, {"?", "these keys"}, {"q", "quit, music plays on"}, {"Q", "stop music and quit"}}},
	},
}

func (m *Model) helpKey(msg tea.KeyMsg) tea.Cmd {
	if s := msg.String(); s == "esc" || s == "?" || s == "q" {
		m.mode = normal
	}
	return nil
}

func (m *Model) openThemes() {
	m.themeBefore = m.theme
	for i, t := range themes {
		if t.name == m.theme.name {
			m.themeCursor = i
		}
	}
	m.mode = choosingTheme
}

// themeKey previews each theme as the cursor reaches it; esc puts the old one back.
func (m *Model) themeKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "j", "down":
		m.themeCursor = min(m.themeCursor+1, len(themes)-1)
	case "k", "up":
		m.themeCursor = max(m.themeCursor-1, 0)
	case "enter":
		m.mode = normal
		m.status = "Theme: " + m.theme.name
		name := m.theme.name
		if err := m.updateSettings(func(s *library.Settings) { s.Theme = name }); err != nil {
			m.alert(m.status + " (not saved: " + err.Error() + ")")
		}
		return nil
	case "esc", "T", "q":
		m.mode = normal
		m.useTheme(m.themeBefore)
		return nil
	}
	m.useTheme(themes[m.themeCursor])
	return nil
}

func (m *Model) helpBox() []string {
	columns := helpGroups
	if m.width < 96 {
		columns = [][]keyGroup{helpGroups[0], append(append([]keyGroup{}, helpGroups[1]...), helpGroups[2]...)}
	}
	cols := make([][]string, len(columns))
	for c, groups := range columns {
		for g, group := range groups {
			if g > 0 {
				cols[c] = append(cols[c], "")
			}
			cols[c] = append(cols[c], m.st.bright.Render(group.name))
			for _, k := range group.keys {
				cols[c] = append(cols[c], m.st.key.Render(padRight(k[0], 7))+m.st.text.Render(k[1]))
			}
		}
	}
	rows := 0
	for _, col := range cols {
		rows = max(rows, len(col))
	}
	body := make([]string, rows)
	for c, col := range cols {
		for i := range rows {
			cell := ""
			if i < len(col) {
				cell = col[i]
			}
			if c < len(cols)-1 {
				cell = padRight(cell, 28)
			}
			body[i] += cell
		}
	}
	body = append(body, "", m.st.dim.Render("With the list hidden, the selected song's keys"), m.st.dim.Render("(except enter) use the playing song."))
	return m.box("Keys", body, m.keyHints([][2]string{{"esc", "close"}}))
}

func (m *Model) themeBox() []string {
	var body []string
	for i, t := range themes {
		swatch := ""
		for _, c := range []string{t.key, t.accent, t.violet, t.amber} {
			swatch += lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render("██") + " "
		}
		name := m.st.text.Render(padRight(t.name, 18))
		if i == m.themeCursor {
			name = m.st.bright.Render(padRight(t.name, 18))
		}
		body = append(body, m.edge(i == m.themeCursor)+name+swatch)
	}
	return m.box("Theme", body, m.keyHints([][2]string{{"enter", "choose"}, {"esc", "cancel"}}))
}

// box frames body under a title, with a key hint inside the bottom edge, on the theme's
// dialog background.
func (m *Model) box(title string, body []string, hint string) []string {
	inner := lipgloss.Width(hint)
	for _, line := range body {
		inner = max(inner, lipgloss.Width(line))
	}
	inner += 6
	row := func(s string) string {
		return m.st.line.Render("│") + "   " + padRight(s, inner-6) + "   " + m.st.line.Render("│")
	}
	lines := []string{m.st.line.Render("╭─ ") + m.st.bright.Render(title) + m.st.line.Render(" "+strings.Repeat("─", max(inner-lipgloss.Width(title)-3, 0))+"╮"), row("")}
	for _, line := range body {
		lines = append(lines, row(line))
	}
	lines = append(lines, row(""), row(hint), m.st.line.Render("╰"+strings.Repeat("─", inner)+"╯"))
	for i, line := range lines {
		lines[i] = paintWith(m.st.dialog, line, inner+2)
	}
	return lines
}

// overlay sets box over the middle of lines.
func overlay(lines, box []string, width int) {
	bw := 0
	for _, l := range box {
		bw = max(bw, lipgloss.Width(l))
	}
	x, y := max((width-bw)/2, 0), max((len(lines)-len(box))/2, 0)
	for i, l := range box {
		if y+i >= len(lines) {
			return
		}
		base := lines[y+i]
		left := ansi.Truncate(base, x, "")
		left += strings.Repeat(" ", max(x-lipgloss.Width(left), 0))
		lines[y+i] = left + "\x1b[0m" + l + ansi.TruncateLeft(base, x+bw, "")
	}
}

func padRight(s string, width int) string {
	return s + strings.Repeat(" ", max(width-lipgloss.Width(s), 0))
}
