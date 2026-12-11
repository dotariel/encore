package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func pressTab(m *Model) {
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
}

func visibleIDs(m *Model) string {
	var ids []string
	for _, t := range m.visible {
		ids = append(ids, t.ID)
	}
	return strings.Join(ids, ",")
}

// beforeEachWithPlaylist adds a playlist "Mix" holding c then a to the three-song model.
func beforeEachWithPlaylist(t *testing.T) (*Model, *fakePlayer) {
	m, p, _ := beforeEach(t)
	mix, err := m.lib.CreatePlaylist("Mix")
	if err != nil {
		t.Fatal(err)
	}
	mix, _, _ = m.lib.AddToPlaylist(mix, "c")
	m.lib.AddToPlaylist(mix, "a")
	m.reload()
	return m, p
}

func TestTabShowsAPlaylistInItsOwnOrder(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)

	pressTab(m)
	picker := m.View()
	press(m, "G", "enter")

	if !strings.Contains(picker, "• All songs") || !strings.Contains(picker, "Mix") || !strings.Contains(picker, "Playlists") {
		t.Errorf("picker:\n%s", picker)
	}
	if visibleIDs(m) != "c,a" || m.visible[0].N != 1 {
		t.Errorf("visible %s", visibleIDs(m))
	}
	if view := m.View(); !strings.Contains(view, "Mix") || !strings.Contains(view, "Believe") {
		t.Errorf("view:\n%s", view)
	}
	pressTab(m)
	press(m, "g", "enter")
	if visibleIDs(m) != "a,b,c" {
		t.Errorf("back to all songs: %s", visibleIDs(m))
	}
}

func TestCapitalPPlaysTheShownPlaylistAsTheQueue(t *testing.T) {
	m, p := beforeEachWithPlaylist(t)
	pressTab(m)
	press(m, "G", "enter", "P")

	press(m, "n", "n")

	if strings.Join(p.played, ",") != "c.m4a,a.m4a" || m.state.State != "stopped" {
		t.Errorf("played %v state %s, want c, a, then nothing", p.played, m.state.State)
	}
}

func TestAddToAnExistingPlaylistAndRefuseADuplicate(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)
	press(m, "j", "o")

	picker := m.View()
	press(m, "enter")
	added := m.status
	press(m, "o", "enter")

	if !strings.Contains(picker, "Add Call Me to") || !strings.Contains(picker, "+ New playlist…") {
		t.Errorf("picker:\n%s", picker)
	}
	mix, _ := m.lib.Playlist("mix")
	if strings.Join(mix.IDs, ",") != "c,a,b" || added != "Added Blondie - Call Me to Mix" {
		t.Errorf("ids %v status %q", mix.IDs, added)
	}
	if m.status != "Blondie - Call Me is already in Mix" {
		t.Errorf("status %q", m.status)
	}
}

func TestAddToANewPlaylistNamedOnTheSpot(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, "o", "enter")
	typeText(m, "Road Trip")

	press(m, "enter")

	trip, err := m.lib.Playlist("road trip")
	if err != nil || strings.Join(trip.IDs, ",") != "a" || m.mode != normal || m.picker.open {
		t.Errorf("playlist %+v err %v mode %v open %v", trip, err, m.mode, m.picker.open)
	}
}

func TestRemoveAndMoveInsideAPlaylist(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)
	pressTab(m)
	press(m, "G", "enter")

	press(m, "J")
	moved := visibleIDs(m)
	selectedAfterMove := m.selected().ID
	press(m, "x")

	if moved != "a,c" || selectedAfterMove != "c" {
		t.Errorf("after J: %s, selected %s", moved, selectedAfterMove)
	}
	if visibleIDs(m) != "a" || !m.lib.Has("c") {
		t.Errorf("after x: %s, c in library %v", visibleIDs(m), m.lib.Has("c"))
	}
}

func TestPlaylistEditsOutsideAPlaylistExplainThemselves(t *testing.T) {
	m, _, _ := beforeEach(t)

	press(m, "x")

	if !strings.Contains(m.status, "tab opens one") || !m.lib.Has("a") {
		t.Errorf("status %q", m.status)
	}
}

func TestPickerCreatesRenamesAndDeletesPlaylists(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)
	pressTab(m)

	press(m, "n")
	typeText(m, "Chill")
	press(m, "enter")
	created := m.browseRows()[m.picker.cursor]
	press(m, "r")
	m.input.SetValue("Calm")
	press(m, "enter")
	press(m, "d")
	confirm := m.status
	press(m, "y")

	if created.playlist == nil || created.playlist.Name != "Chill" {
		t.Errorf("cursor after create is on %+v, want the new playlist", created)
	}
	if !strings.Contains(confirm, "Delete the playlist Calm? Its songs stay in the library.") {
		t.Errorf("confirm %q", confirm)
	}
	playlists, _ := m.lib.Playlists()
	if len(playlists) != 1 || playlists[0].Name != "Mix" || m.mode != picking {
		t.Errorf("playlists %+v mode %v", playlists, m.mode)
	}
}

func TestDeletingTheShownPlaylistFallsBackToAllSongs(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)
	pressTab(m)
	press(m, "G", "enter")
	pressTab(m)

	press(m, "d", "y", "esc")

	if m.playlist != nil || visibleIDs(m) != "a,b,c" {
		t.Errorf("playlist %v visible %s", m.playlist, visibleIDs(m))
	}
}

func TestRenamingTheShownPlaylistKeepsShowingIt(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)
	pressTab(m)
	press(m, "G", "enter")
	pressTab(m)

	press(m, "r")
	m.input.SetValue("Party")
	press(m, "enter", "esc")

	if m.sourceName() != "Party" || visibleIDs(m) != "c,a" {
		t.Errorf("source %q visible %s", m.sourceName(), visibleIDs(m))
	}
}

func TestDeletingASongFromTheLibraryWarnsAboutPlaylists(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)

	press(m, "d")

	if !strings.Contains(m.status, "from the library and every playlist? y/n") {
		t.Errorf("status %q", m.status)
	}
}

func TestPlayPlaylistStartsItsFirstSong(t *testing.T) {
	m, p := beforeEachWithPlaylist(t)
	m.lib.CreatePlaylist("Empty")

	err := m.PlayPlaylist("mix")
	empty := m.PlayPlaylist("empty")
	missing := m.PlayPlaylist("nope")

	if err != nil || strings.Join(p.played, ",") != "c.m4a" {
		t.Errorf("err %v played %v", err, p.played)
	}
	if empty == nil || !strings.Contains(empty.Error(), "Empty has no songs") {
		t.Errorf("empty err %v", empty)
	}
	if missing == nil {
		t.Error("missing playlist gave no error")
	}
	if !strings.Contains(m.View(), "This playlist is empty") {
		t.Errorf("view:\n%s", m.View())
	}
}

func TestPlaylistSongsGoneFromTheLibraryAreSkipped(t *testing.T) {
	m, _ := beforeEachWithPlaylist(t)
	mix, _ := m.lib.Playlist("mix")
	m.lib.AddToPlaylist(mix, "vanished")

	pressTab(m)
	press(m, "G", "enter")

	if visibleIDs(m) != "c,a" {
		t.Errorf("visible %s", visibleIDs(m))
	}
}
