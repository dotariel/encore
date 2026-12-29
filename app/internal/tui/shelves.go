package tui

import (
	"fmt"
	"slices"
	"strings"

	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// listRow is one row of the song list: a shelf's heading, or a song.
type listRow struct {
	shelf string
	songs int
	track library.Track
}

// height is the lines the row takes: a song shows its artist under its title.
func (r listRow) height() int {
	if r.shelf != "" {
		return 1
	}
	return 2
}

// shelved reports whether the list shows shelves: All songs, unfiltered, once a song has one.
// A filter's matches show flat so none hides in a folded shelf.
func (m *Model) shelved() bool {
	return m.view == nil && m.playlist == nil && m.filter == "" && len(m.visible) > 0 && m.visible[0].On != ""
}

func (m *Model) isOpen(shelf string) bool {
	return slices.ContainsFunc(m.settings.OpenShelves, func(s string) bool { return strings.EqualFold(s, shelf) })
}

func (m *Model) layRows() {
	m.rows = nil
	shelved, head := m.shelved(), -1
	for _, t := range m.visible {
		if shelved {
			if head < 0 || m.rows[head].shelf != t.On {
				head = len(m.rows)
				m.rows = append(m.rows, listRow{shelf: t.On})
			}
			m.rows[head].songs++
			if !m.isOpen(t.On) {
				continue
			}
		}
		m.rows = append(m.rows, listRow{track: t})
	}
}

// row is the cursor's row, or an empty one in an empty list.
func (m *Model) row() listRow {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return listRow{}
	}
	return m.rows[m.cursor]
}

func (m *Model) selectShelf(name string) {
	if i := slices.IndexFunc(m.rows, func(r listRow) bool { return r.shelf != "" && r.shelf == name }); i >= 0 {
		m.cursor = i
		m.clamp()
	}
}

func (m *Model) setOpenShelves(open []string) {
	if err := m.updateSettings(func(s *library.Settings) { s.OpenShelves = open }); err != nil {
		m.alert("Couldn't save the open shelves: " + err.Error())
	}
	m.applyFilter()
}

// foldShelf opens or folds the shelf the cursor is on or in.
func (m *Model) foldShelf() {
	name := m.row().shelf
	if name == "" {
		name = m.row().track.On
	}
	if m.shelved() && name != "" {
		m.foldShelfNamed(name)
	}
}

func (m *Model) foldShelfNamed(name string) {
	if m.isOpen(name) {
		m.setOpenShelves(slices.DeleteFunc(slices.Clone(m.settings.OpenShelves), func(s string) bool { return strings.EqualFold(s, name) }))
		return
	}
	m.setOpenShelves(append(slices.Clone(m.settings.OpenShelves), name))
}

// foldAll folds every shelf, or opens them all when none is open.
func (m *Model) foldAll() {
	if !m.shelved() {
		return
	}
	var names []string
	for _, r := range m.rows {
		if r.shelf == "" {
			m.setOpenShelves(nil)
			return
		}
		names = append(names, r.shelf)
	}
	m.setOpenShelves(names)
}

func (m *Model) shelfHeading(i int, r listRow) string {
	w := m.listWidth() - 4
	mark := "▸ "
	if m.isOpen(r.shelf) {
		mark = "▾ "
	}
	note := ""
	if m.playing.ID != "" && m.playing.On == r.shelf {
		note = "♪ "
	}
	count := note + fmt.Sprint(r.songs)
	name := ansi.Truncate(r.shelf, max(w-lipgloss.Width(mark)-lipgloss.Width(count)-1, 4), "…")
	gap := strings.Repeat(" ", max(w-lipgloss.Width(mark)-lipgloss.Width(name)-lipgloss.Width(count), 1))
	return m.edge(i == m.cursor) + m.st.dim.Render(mark) + m.st.key.Render(name) + gap + m.st.dim.Render(count)
}

func (m *Model) startShelving() tea.Cmd {
	t := m.selected()
	if t.ID == "" {
		return nil
	}
	m.pending = t
	m.mode = shelving
	m.input.Prompt = "Shelf for " + t.Title + " (empty: let encore guess): "
	m.input.SetValue(t.Shelf)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *Model) shelfPromptKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.leavePrompt()
		return nil
	case tea.KeyEnter:
		m.leavePrompt()
		t, err := m.lib.UpdateTrack(m.pending.ID, func(t *library.Track) error {
			return library.SetShelf(t, m.input.Value())
		})
		if err != nil {
			m.alert("Couldn't shelve: " + err.Error())
			return nil
		}
		onIt := m.row().track.ID == t.ID
		m.reload()
		m.changed()
		if onIt {
			m.selectID(t.ID)
		}
		m.status = t.Name() + ": no shelves yet"
		for _, other := range m.tracks {
			if other.ID == t.ID && other.On != "" {
				m.status = t.Name() + " is on " + other.On
			}
		}
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

// shelfLine is the shelf a song shows on, saying so when nobody chose it.
func shelfLine(t library.Track) string {
	if t.Shelf == "" && t.On != "" && t.On != library.Unshelved {
		return t.On + " (guessed)"
	}
	return t.On
}
