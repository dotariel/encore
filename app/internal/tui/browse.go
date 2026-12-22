package tui

import (
	"fmt"
	"strings"
	"time"

	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// browseRow is one row of the browser tab opens: a heading, All songs, a view, a group kind
// to open (Artists ▸), or a playlist.
type browseRow struct {
	heading  string
	label    string
	songs    int
	all      bool
	view     *library.View
	kind     string
	playlist *library.Playlist
}

func (r browseRow) selectable() bool { return r.heading == "" }

var kindPlurals = map[string]string{library.Shelf: "Shelves", library.Artist: "Artists", library.Genre: "Genres", library.Tag: "Tags", library.Decade: "Decades"}

// browseRows are the browser's rows: at the top, Library (All songs, Liked, Recently added,
// Most played), Browse (each kind with groups) and Playlists; inside a kind, its groups.
// Empty views and kinds are left out.
func (m *Model) browseRows() []browseRow {
	if m.picker.kind != "" {
		var rows []browseRow
		for _, g := range library.Groups(m.picker.kind, m.tracks) {
			v := library.View{Kind: m.picker.kind, Value: g.Value}
			label := g.Value
			if m.picker.kind == library.Decade {
				label = v.Name()
			}
			rows = append(rows, browseRow{label: label, songs: g.Songs, view: &v})
		}
		return rows
	}
	rows := []browseRow{{heading: "Library"}, {label: "All songs", songs: len(m.tracks), all: true}}
	stats, now := m.lib.Stats(), time.Now()
	for _, kind := range []string{library.Liked, library.Recent, library.Top} {
		v := library.View{Kind: kind}
		if n := len(v.Songs(m.tracks, stats, now)); n > 0 {
			rows = append(rows, browseRow{label: v.Name(), songs: n, view: &v})
		}
	}
	var kinds []browseRow
	for _, kind := range library.GroupKinds {
		if n := len(library.Groups(kind, m.tracks)); n > 0 {
			kinds = append(kinds, browseRow{label: kindPlurals[kind] + " ▸", songs: n, kind: kind})
		}
	}
	if len(kinds) > 0 {
		rows = append(append(rows, browseRow{heading: "Browse"}), kinds...)
	}
	if len(m.playlists) > 0 {
		rows = append(rows, browseRow{heading: "Playlists"})
		for i := range m.playlists {
			rows = append(rows, browseRow{label: m.playlists[i].Name, songs: len(m.playlists[i].Songs(m.tracks)), playlist: &m.playlists[i]})
		}
	}
	return rows
}

// rowOf is the first selectable row that has, or the first selectable row.
func (m *Model) rowOf(has func(browseRow) bool) int {
	rows := m.browseRows()
	first := -1
	for i, r := range rows {
		if !r.selectable() {
			continue
		}
		if first < 0 {
			first = i
		}
		if has(r) {
			return i
		}
	}
	return max(first, 0)
}

// currentRow is the row of what the list shows now.
func (m *Model) currentRow() int {
	return m.rowOf(func(r browseRow) bool {
		switch {
		case m.view != nil:
			return r.view != nil && *r.view == *m.view
		case m.playlist != nil:
			return r.playlist != nil && r.playlist.Same(*m.playlist)
		}
		return r.all
	})
}

// browseMove moves the cursor over the selectable rows, past the headings.
func (m *Model) browseMove(key string) {
	rows := m.browseRows()
	var at []int
	for i, r := range rows {
		if r.selectable() {
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return
	}
	pos := 0
	for i, row := range at {
		if row <= m.picker.cursor {
			pos = i
		}
	}
	switch key {
	case "j", "down":
		pos = min(pos+1, len(at)-1)
	case "k", "up":
		pos = max(pos-1, 0)
	case "g", "home":
		pos = 0
	case "G", "end":
		pos = len(at) - 1
	}
	m.picker.cursor = at[pos]
}

func (m *Model) chooseRow() tea.Cmd {
	rows := m.browseRows()
	if m.picker.cursor >= len(rows) {
		return nil
	}
	r := rows[m.picker.cursor]
	switch {
	case r.kind != "":
		m.picker.kind = r.kind
		m.picker.cursor = m.rowOf(func(browseRow) bool { return false })
		return nil
	case r.view != nil:
		m.closePicker()
		m.showView(*r.view)
	case r.playlist != nil:
		m.closePicker()
		m.show(r.playlist)
	case r.all:
		m.closePicker()
		m.show(nil)
	default:
		return nil
	}
	m.status = fmt.Sprintf("%s, %d songs", m.sourceName(), len(m.source))
	return nil
}

func (m *Model) showView(v library.View) {
	m.show(nil)
	m.view = &v
	m.loadPlaylists()
	m.applyFilter()
	m.cursor = 0
	if id := m.playingID(); id != "" {
		m.selectID(id)
	}
	m.clamp()
}

func (m *Model) browseView() string {
	h := m.listHeight()
	title := "Show which songs?"
	if m.picker.kind != "" {
		title = kindPlurals[m.picker.kind] + "   esc back"
	}
	lines := []string{"  " + m.st.bright.Render(title), ""}
	rows, cursor, current := m.browseRows(), m.picker.cursor, m.currentRow()
	w := m.listWidth() - 4
	start := max(cursor-(h-3), 0)
	for i := start; i < len(rows) && len(lines) < h; i++ {
		r := rows[i]
		if !r.selectable() {
			if i > start && len(lines) > 2 {
				lines = append(lines, "")
			}
			lines = append(lines, "  "+m.st.dim.Render(r.heading))
			continue
		}
		mark := "  "
		if i == current {
			mark = "• "
		}
		count := fmt.Sprintf("%d", r.songs)
		label := ansi.Truncate(mark+r.label, max(w-len(count)-2, 4), "…")
		row := label + strings.Repeat(" ", max(w-ansi.StringWidth(label)-len(count), 1)) + count
		lines = append(lines, m.edge(i == cursor)+m.st.text.Render(row))
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines[:h], "\n")
}
