package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"encore/internal/library"
	"encore/internal/protocol"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// beforeEachShelved is beforeEach with a and c on Pop and b on Alternative, all folded.
func beforeEachShelved(t *testing.T) (*Model, *fakePlayer) {
	m, p, _ := beforeEach(t)
	putOnShelf(t, m, "a", "Pop")
	putOnShelf(t, m, "b", "Alternative")
	putOnShelf(t, m, "c", "Pop")
	press(m, "R", "g")
	return m, p
}

func putOnShelf(t *testing.T, m *Model, id, name string) {
	if _, err := m.lib.UpdateTrack(id, func(tr *library.Track) error { return library.SetShelf(tr, name) }); err != nil {
		t.Fatal(err)
	}
}

func rowNames(m *Model) string {
	var out []string
	for _, r := range m.rows {
		if r.shelf != "" {
			out = append(out, fmt.Sprintf("[%s %d]", r.shelf, r.songs))
		} else {
			out = append(out, r.track.ID)
		}
	}
	return strings.Join(out, " ")
}

func TestEnterOpensAndFoldsAShelfAndTheChoiceIsKept(t *testing.T) {
	m, p := beforeEachShelved(t)
	folded := rowNames(m)

	press(m, "j", "enter")
	open := rowNames(m)
	saved := m.lib.Settings().OpenShelves
	press(m, "enter")

	if folded != "[Alternative 1] [Pop 2]" || open != "[Alternative 1] [Pop 2] a c" || rowNames(m) != folded {
		t.Errorf("folded %s, open %s, folded again %s", folded, open, rowNames(m))
	}
	if strings.Join(saved, ",") != "Pop" || len(p.played) != 0 {
		t.Errorf("saved %v, played %v", saved, p.played)
	}
}

func TestSongsAreIndentedUnderTheirShelfOnly(t *testing.T) {
	m, _ := beforeEachShelved(t)
	press(m, "Z")
	shelved := ansi.Strip(m.list())

	press(m, "/")
	typeText(m, "believe")
	flat := ansi.Strip(m.list())

	if !strings.Contains(shelved, "\n  ▾ Pop") || !strings.Contains(shelved, "\n      Believe") || !strings.Contains(shelved, "\n      Cher") {
		t.Errorf("songs are not indented under their shelf:\n%s", shelved)
	}
	if !strings.Contains(flat, "\n▎ Believe") {
		t.Errorf("a filter's match is indented:\n%s", flat)
	}
}

func TestFoldingFromASongMovesToItsShelf(t *testing.T) {
	m, _ := beforeEachShelved(t)
	press(m, "Z")
	open := rowNames(m)

	press(m, "G", "z")
	one := rowNames(m)
	on := m.row().shelf
	press(m, "Z")

	if open != "[Alternative 1] b [Pop 2] a c" || one != "[Alternative 1] b [Pop 2]" || on != "Pop" {
		t.Errorf("open %s, after z %s with the cursor on %q", open, one, on)
	}
	if rowNames(m) != "[Alternative 1] [Pop 2]" {
		t.Errorf("after Z %s", rowNames(m))
	}
}

func TestPPlaysAShelfFromItsHeadingAndAllShelvesInOrderFromASong(t *testing.T) {
	m, p := beforeEachShelved(t)
	press(m, "G", "P")
	shelf, length := strings.Join(p.played, ","), m.state.Queue.Length

	press(m, "Z", "g", "j", "P")

	if shelf != "a.m4a" || length != 2 {
		t.Errorf("Pop played %s with %d queued, want a of 2", shelf, length)
	}
	if last := p.played[len(p.played)-1]; last != "b.m4a" || m.state.Queue.Length != 3 {
		t.Errorf("all songs start at %s with %d queued, want b of 3", last, m.state.Queue.Length)
	}
}

func TestAPlayingSongOnAFoldedShelfMarksItsHeading(t *testing.T) {
	m, _ := beforeEachShelved(t)

	press(m, "G", "P", "n")

	if m.row().shelf != "Pop" || !strings.Contains(ansi.Strip(m.shelfHeading(m.cursor, m.row())), "♪ 2") {
		t.Errorf("cursor on %+v; list:\n%s", m.row(), ansi.Strip(m.list()))
	}
}

func TestWOpensThePlayingSongsFoldedShelf(t *testing.T) {
	m, _ := beforeEachShelved(t)
	m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "c"}, true)
	tickAndFrame(t, m)
	unmoved := m.row().shelf

	press(m, "w")

	if unmoved != "Alternative" || m.row().track.ID != "c" || rowNames(m) != "[Alternative 1] [Pop 2] a c" {
		t.Errorf("before w on %q; after, on %+v of %s", unmoved, m.row(), rowNames(m))
	}
}

func TestZFoldsTheCursorsShelfWhileTheListIsHidden(t *testing.T) {
	m, _ := beforeEachShelved(t)
	press(m, "Z", "j", "enter", "G", "b", "z")

	if m.playingID() != "b" || rowNames(m) != "[Alternative 1] b [Pop 2]" {
		t.Errorf("playing %s, rows %s, want Pop folded", m.playingID(), rowNames(m))
	}
}

func TestWKeepsAnOpenShelfOpen(t *testing.T) {
	m, _ := beforeEachShelved(t)
	press(m, "Z", "G", "enter", "g", "w")

	if m.row().track.ID != "c" || rowNames(m) != "[Alternative 1] b [Pop 2] a c" {
		t.Errorf("cursor on %+v of %s", m.row(), rowNames(m))
	}
}

func TestAHeadingThatDoesNotStandForTheMusicKeepsTheCursor(t *testing.T) {
	testCases := []struct {
		name string
		keys []string
		want string
	}{
		{"another folded shelf", []string{"G", "P", "g"}, "Alternative"},
		{"the music's open shelf", []string{"G", "P", "enter"}, "Pop"},
	}

	for _, tc := range testCases {
		m, _ := beforeEachShelved(t)
		press(m, tc.keys...)
		m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "c"}, true)
		tickAndFrame(t, m)
		if m.row().shelf != tc.want {
			t.Errorf("%s: cursor on %+v, want %s", tc.name, m.row(), tc.want)
		}
	}
}

func TestAHeadingsKeysLeaveOutTheSongKeys(t *testing.T) {
	m, _ := beforeEachShelved(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	if got := ansi.Strip(m.listHints("open")); got != "enter open  / filter" {
		t.Errorf("keys on a heading: %q", got)
	}
}

func TestTheCursorFollowsTheMusicFromAFoldedShelf(t *testing.T) {
	m, _ := beforeEachShelved(t)
	press(m, "G", "P")

	m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "b"}, true)
	tickAndFrame(t, m)

	if m.row().shelf != "Alternative" {
		t.Errorf("cursor on %+v, want Alternative's heading", m.row())
	}
}

func TestSongInfoKeepsItsSongWhenPlaybackOrItsShelfMoves(t *testing.T) {
	m, _ := beforeEachShelved(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	press(m, "enter", "j", "m")
	m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "c"}, true)
	tickAndFrame(t, m)
	played := ansi.Strip(strings.Join(m.infoBox(time.Now()), "\n"))

	putOnShelf(t, m, "b", "Pop")
	m.server.Do(protocol.Request{Cmd: protocol.Reload}, false)
	tickAndFrame(t, m)
	moved := ansi.Strip(strings.Join(m.infoBox(time.Now()), "\n"))
	press(m, "f")

	if m.playingID() != "c" || !strings.Contains(played, "Call Me") || !strings.Contains(moved, "Call Me") {
		t.Errorf("playing %s; after the song changed:\n%s\nafter the shelf changed:\n%s", m.playingID(), played, moved)
	}
	if b, _ := m.lib.Get("b"); b.Liked == nil || !*b.Liked {
		t.Error("f in the box did not like its song")
	}
}

func TestAddToPlaylistKeepsItsSongWhenPlaybackMoves(t *testing.T) {
	m, _ := beforeEachShelved(t)
	if _, err := m.lib.CreatePlaylist("Mix"); err != nil {
		t.Fatal(err)
	}
	press(m, "enter", "j", "o")
	m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "c"}, true)
	tickAndFrame(t, m)

	press(m, "enter")

	if mix, _ := m.lib.Playlist("Mix"); strings.Join(mix.IDs, ",") != "b" || m.status != "Added Blondie - Call Me to Mix" {
		t.Errorf("Mix holds %q, status %q", mix.IDs, m.status)
	}
}

func TestAddToPlaylistRefusesASongDeletedMeanwhile(t *testing.T) {
	m, _ := beforeEachShelved(t)
	if _, err := m.lib.CreatePlaylist("Mix"); err != nil {
		t.Fatal(err)
	}
	press(m, "enter", "j", "o")
	b, _ := m.lib.Get("b")
	if err := m.lib.Delete(b); err != nil {
		t.Fatal(err)
	}
	m.reload()

	press(m, "enter")

	if mix, _ := m.lib.Playlist("Mix"); len(mix.IDs) != 0 || !strings.Contains(m.status, "no longer in the library") {
		t.Errorf("Mix holds %q, status %q", mix.IDs, m.status)
	}
}

func TestAFilterShowsMatchesOnFoldedShelves(t *testing.T) {
	m, _ := beforeEachShelved(t)

	press(m, "/")
	typeText(m, "believe")

	if rowNames(m) != "c" {
		t.Errorf("rows %s, want c alone", rowNames(m))
	}
}

func TestOPutsASongOnAShelfAndEmptyLetsEncoreGuess(t *testing.T) {
	m, _ := beforeEachShelved(t)
	press(m, "Z", "g", "j", "O")
	for range "Alternative" {
		press(m, "backspace")
	}
	typeText(m, "Pop")
	press(m, "enter")
	moved, status := rowNames(m), m.status

	press(m, "O", "backspace", "backspace", "backspace", "enter")

	if !strings.HasPrefix(moved, "[Pop 3] a b c") || status != "Blondie - Call Me is on Pop" {
		t.Errorf("rows %s, status %q", moved, status)
	}
	if b, _ := m.lib.Get("b"); b.Shelf != "" || m.status != "Blondie - Call Me is on Not shelved" {
		t.Errorf("shelf %q, status %q", b.Shelf, m.status)
	}
}

func TestShelvesScrollInsideTheWindow(t *testing.T) {
	m, _ := beforeEachShelved(t)
	for i := range 30 {
		id := fmt.Sprintf("x%02d", i)
		writeTrack(t, m.lib.Dir, id, "Zz", "Song "+id)
		putOnShelf(t, m, id, fmt.Sprintf("Shelf %d", i%4))
	}
	press(m, "R", "Z", "g")

	for range m.rows {
		view := ansi.Strip(m.list())
		if !strings.Contains(view, "▎") || strings.Count(view, "\n")+1 > m.listHeight() {
			t.Fatalf("cursor %d offset %d: cursor off screen or list taller than %d:\n%s", m.cursor, m.offset, m.listHeight(), view)
		}
		press(m, "j")
	}
	if m.cursor != len(m.rows)-1 {
		t.Errorf("cursor %d of %d rows", m.cursor, len(m.rows))
	}
}
