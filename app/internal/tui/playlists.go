package tui

import (
	"fmt"
	"slices"
	"time"

	"encore/internal/library"
	"encore/internal/protocol"

	tea "github.com/charmbracelet/bubbletea"
)

type pickPurpose int

const (
	pickSource pickPurpose = iota
	pickAddTo
)

type picker struct {
	open    bool
	purpose pickPurpose
	cursor  int
	target  library.Playlist
	// kind is the group kind being browsed, such as artists; "" is the top level.
	kind string
}

func (m *Model) loadPlaylists() {
	playlists, err := m.lib.Playlists()
	if err != nil {
		m.status = err.Error()
	}
	m.playlists = playlists
	if m.playlist != nil {
		current := m.playlist
		m.playlist = nil
		for i := range playlists {
			if playlists[i].Same(*current) {
				m.playlist = &playlists[i]
			}
		}
	}
	switch {
	case m.view != nil:
		m.source = m.view.Songs(m.tracks, m.lib.Stats(), time.Now())
	case m.playlist == nil:
		m.source = m.tracks
	default:
		m.source = m.playlist.Songs(m.tracks)
	}
}

func (m *Model) sourceName() string {
	switch {
	case m.view != nil:
		return m.view.Name()
	case m.playlist == nil:
		return "All songs"
	}
	return m.playlist.Name
}

func (m *Model) PlayPlaylist(name string) error {
	p, err := m.lib.Playlist(name)
	if err != nil {
		return err
	}
	m.show(&p)
	return m.request(protocol.Request{Cmd: protocol.PlayList, Source: p.Name}, true)
}

func (m *Model) show(p *library.Playlist) {
	m.playlist, m.view = p, nil
	m.filter = ""
	m.cursor, m.offset = 0, 0
	m.loadPlaylists()
	m.applyFilter()
	m.cursor = 0
	if id := m.playingID(); id != "" {
		m.selectID(id)
	}
	m.clamp()
}

// pickerLen counts the picker's rows: All songs then each playlist, or each playlist then "New playlist".
func (m *Model) pickerLen() int {
	return len(m.playlists) + 1
}

func (m *Model) pickedPlaylist() (library.Playlist, bool) {
	if m.picker.purpose == pickSource {
		rows := m.browseRows()
		if c := m.picker.cursor; c < len(rows) && rows[c].playlist != nil {
			return *rows[c].playlist, true
		}
		return library.Playlist{}, false
	}
	i := m.picker.cursor
	if i < 0 || i >= len(m.playlists) {
		return library.Playlist{}, false
	}
	return m.playlists[i], true
}

func (m *Model) openPicker(purpose pickPurpose) {
	m.loadPlaylists()
	m.picker = picker{open: true, purpose: purpose}
	m.mode = picking
	if purpose == pickSource {
		if m.view != nil && slices.Contains(library.GroupKinds, m.view.Kind) {
			m.picker.kind = m.view.Kind
		}
		m.picker.cursor = m.currentRow()
	}
	m.status = "enter choose  n new  r rename  d delete  esc close"
	if purpose == pickAddTo {
		m.status = "enter add  esc close"
	}
}

func (m *Model) closePicker() {
	m.picker.open = false
	m.mode = normal
}

func (m *Model) pickerKey(msg tea.KeyMsg) tea.Cmd {
	m.status = ""
	if m.picker.purpose == pickSource {
		switch msg.String() {
		case "j", "down", "k", "up", "g", "home", "G", "end":
			m.browseMove(msg.String())
			return nil
		case "esc", "h", "left":
			if m.picker.kind != "" {
				kind := m.picker.kind
				m.picker.kind = ""
				m.picker.cursor = m.rowOf(func(r browseRow) bool { return r.kind == kind })
				return nil
			}
		}
	}
	switch msg.String() {
	case "j", "down":
		m.picker.cursor = min(m.picker.cursor+1, m.pickerLen()-1)
	case "k", "up":
		m.picker.cursor = max(m.picker.cursor-1, 0)
	case "g", "home":
		m.picker.cursor = 0
	case "G", "end":
		m.picker.cursor = m.pickerLen() - 1
	case "esc", "q", "tab":
		m.closePicker()
	case "enter":
		return m.choose()
	case "n":
		return m.promptPlaylist(naming, "New playlist name: ", "")
	case "r":
		if p, ok := m.pickedPlaylist(); ok && m.picker.purpose == pickSource {
			m.picker.target = p
			return m.promptPlaylist(renamingPlaylist, "Rename playlist: ", p.Name)
		}
	case "d":
		if p, ok := m.pickedPlaylist(); ok && m.picker.purpose == pickSource {
			m.picker.target = p
			m.mode = confirmDeletePlaylist
			m.status = fmt.Sprintf("Delete the playlist %s? Its songs stay in the library. y/n", p.Name)
		}
	}
	return nil
}

func (m *Model) choose() tea.Cmd {
	if m.picker.purpose == pickSource {
		return m.chooseRow()
	}
	p, ok := m.pickedPlaylist()
	if !ok {
		return m.promptPlaylist(naming, "New playlist name: ", "")
	}
	m.closePicker()
	m.addTo(p)
	return nil
}

func (m *Model) addTo(p library.Playlist) {
	t := m.selected()
	_, added, err := m.lib.AddToPlaylist(p, t.ID)
	switch {
	case err != nil:
		m.status = "Couldn't add to " + p.Name + ": " + err.Error()
	case !added:
		m.status = t.Name() + " is already in " + p.Name
	default:
		m.status = "Added " + t.Name() + " to " + p.Name
		m.changed()
	}
	m.loadPlaylists()
	m.applyFilter()
}

func (m *Model) promptPlaylist(md mode, prompt, value string) tea.Cmd {
	m.mode = md
	m.input.Prompt = prompt
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *Model) playlistPromptKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.input.Blur()
		m.mode = picking
		return nil
	case tea.KeyEnter:
	default:
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return cmd
	}
	name := m.input.Value()
	was := m.mode
	m.input.Blur()
	m.mode = picking
	if was == renamingPlaylist {
		renamed, err := m.lib.RenamePlaylist(m.picker.target, name)
		if err != nil {
			m.status = "Couldn't rename: " + err.Error()
			return nil
		}
		m.loadPlaylists()
		m.status = "Renamed to " + renamed.Name
		if !m.serverGone && m.state.Queue.Source == m.picker.target.Name {
			m.request(protocol.Request{Cmd: protocol.Reload, Source: renamed.Name}, false)
		} else {
			m.changed()
		}
		return nil
	}
	p, err := m.lib.CreatePlaylist(name)
	if err != nil {
		m.status = "Couldn't create: " + err.Error()
		return nil
	}
	if m.picker.purpose == pickAddTo {
		m.closePicker()
		m.addTo(p)
		return nil
	}
	m.loadPlaylists()
	m.picker.cursor = m.rowOf(func(r browseRow) bool { return r.playlist != nil && r.playlist.Same(p) })
	m.status = "Created " + p.Name + ". In the song list, o adds a song to it."
	return nil
}

func (m *Model) confirmDeletePlaylistKey(msg tea.KeyMsg) tea.Cmd {
	m.mode = picking
	p := m.picker.target
	if msg.String() != "y" {
		m.status = "Kept " + p.Name
		return nil
	}
	if err := m.lib.DeletePlaylist(p); err != nil {
		m.status = "Couldn't delete: " + err.Error()
		return nil
	}
	m.loadPlaylists()
	m.applyFilter()
	m.changed()
	m.picker.cursor = m.currentRow()
	m.status = "Deleted the playlist " + p.Name
	return nil
}

func (m *Model) playlistEditKey(key string) tea.Cmd {
	t := m.selected()
	if m.playlist == nil {
		m.status = "x, J and K edit a playlist; tab opens one"
		return nil
	}
	if t.ID == "" {
		return nil
	}
	var err error
	switch key {
	case "x":
		_, err = m.lib.RemoveFromPlaylist(*m.playlist, t.ID)
		m.status = "Removed " + t.Name() + " from " + m.playlist.Name
	case "J":
		_, err = m.lib.MoveInPlaylist(*m.playlist, t.ID, 1)
	case "K":
		_, err = m.lib.MoveInPlaylist(*m.playlist, t.ID, -1)
	}
	if err != nil {
		m.status = err.Error()
		return nil
	}
	cursor := m.cursor
	m.loadPlaylists()
	m.applyFilter()
	m.changed()
	if key == "x" {
		m.cursor = cursor
	} else {
		m.selectID(t.ID)
	}
	m.clamp()
	return nil
}
