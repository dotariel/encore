package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ids(tracks []Track) string {
	var out []string
	for _, t := range tracks {
		out = append(out, t.ID)
	}
	return strings.Join(out, ",")
}

func TestCreatedPlaylistsListByNameAndRefuseDuplicates(t *testing.T) {
	l := beforeEach(t)

	if _, err := l.CreatePlaylist("road trip"); err != nil {
		t.Fatal(err)
	}
	l.CreatePlaylist("Gym")
	_, dup := l.CreatePlaylist(" ROAD TRIP ")
	_, empty := l.CreatePlaylist("  ")

	playlists, err := l.Playlists()
	if err != nil {
		t.Fatal(err)
	}
	if len(playlists) != 2 || playlists[0].Name != "Gym" || playlists[1].Name != "road trip" {
		t.Errorf("playlists = %+v", playlists)
	}
	if !errors.Is(dup, ErrPlaylistExists) || empty == nil {
		t.Errorf("dup err %v, empty err %v", dup, empty)
	}
}

func TestNamesDifferingOnlyInPunctuationGetTheirOwnFiles(t *testing.T) {
	l := beforeEach(t)

	l.CreatePlaylist("Rock!")
	l.CreatePlaylist("Rock?")
	l.CreatePlaylist("!!!")

	entries, _ := os.ReadDir(filepath.Join(l.Dir, playlistDir))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, " ") != "playlist.json rock-2.json rock.json" {
		t.Errorf("files = %v", names)
	}
	if playlists, _ := l.Playlists(); len(playlists) != 3 {
		t.Errorf("%d playlists, want 3", len(playlists))
	}
}

func TestPlaylistKeepsOrderSkipsDuplicatesAndGoneSongs(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "a", "A", "One")
	writeTrack(t, l, "b", "B", "Two")
	writeTrack(t, l, "c", "C", "Three")
	p, _ := l.CreatePlaylist("mix")

	p, _, _ = l.AddToPlaylist(p, "c")
	p, _, _ = l.AddToPlaylist(p, "gone")
	p, _, _ = l.AddToPlaylist(p, "a")
	p, added, err := l.AddToPlaylist(p, "c")

	if err != nil || added {
		t.Errorf("re-adding c: added %v err %v", added, err)
	}
	reloaded, _ := l.Playlist("MIX")
	tracks, _ := l.Load()
	songs := reloaded.Songs(tracks)
	if ids(songs) != "c,a" || songs[0].N != 1 || songs[1].N != 2 {
		t.Errorf("songs = %+v", songs)
	}
}

func TestMoveInPlaylistStopsAtTheEnds(t *testing.T) {
	testCases := []struct {
		id    string
		delta int
		want  string
	}{
		{"a", 1, "b,a,c"},
		{"c", -1, "a,c,b"},
		{"a", -1, "a,b,c"},
		{"c", 5, "a,b,c"},
		{"a", 2, "b,c,a"},
	}

	for _, tc := range testCases {
		l := beforeEach(t)
		p, _ := l.CreatePlaylist("p")
		p.IDs = []string{"a", "b", "c"}

		moved, err := l.MoveInPlaylist(p, tc.id, tc.delta)

		if err != nil || strings.Join(moved.IDs, ",") != tc.want {
			t.Errorf("move %s by %d = %v %v, want %s", tc.id, tc.delta, moved.IDs, err, tc.want)
		}
		if saved, _ := l.Playlist("p"); strings.Join(saved.IDs, ",") != tc.want {
			t.Errorf("move %s by %d saved %v", tc.id, tc.delta, saved.IDs)
		}
	}
}

func TestRemoveFromPlaylistKeepsTheSongInTheLibrary(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "a", "A", "One")
	p, _ := l.CreatePlaylist("p")
	p, _, _ = l.AddToPlaylist(p, "a")

	p, err := l.RemoveFromPlaylist(p, "a")

	if err != nil || len(p.IDs) != 0 || !l.Has("a") {
		t.Errorf("ids %v err %v has %v", p.IDs, err, l.Has("a"))
	}
}

func TestDeletingASongRemovesItFromEveryPlaylist(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "a", "A", "One")
	writeTrack(t, l, "b", "B", "Two")
	for _, name := range []string{"one", "two"} {
		p, _ := l.CreatePlaylist(name)
		p, _, _ = l.AddToPlaylist(p, "a")
		l.AddToPlaylist(p, "b")
	}
	a, _ := l.Get("a")

	if err := l.Delete(a); err != nil {
		t.Fatal(err)
	}

	playlists, _ := l.Playlists()
	for _, p := range playlists {
		if strings.Join(p.IDs, ",") != "b" {
			t.Errorf("%s ids = %v, want b", p.Name, p.IDs)
		}
	}
}

func TestRenamePlaylistRefusesAnotherPlaylistsName(t *testing.T) {
	l := beforeEach(t)
	p, _ := l.CreatePlaylist("old")
	l.CreatePlaylist("taken")

	_, clash := l.RenamePlaylist(p, "TAKEN")
	renamed, err := l.RenamePlaylist(p, "Old")

	if !errors.Is(clash, ErrPlaylistExists) || err != nil || renamed.Name != "Old" {
		t.Errorf("clash %v, recase err %v name %q", clash, err, renamed.Name)
	}
	if _, err := l.Playlist("old"); err != nil {
		t.Errorf("renamed playlist not found: %v", err)
	}
}

func TestDeletePlaylistLeavesSongsAlone(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "a", "A", "One")
	p, _ := l.CreatePlaylist("p")
	l.AddToPlaylist(p, "a")

	err := l.DeletePlaylist(p)

	_, missing := l.Playlist("p")
	if err != nil || !errors.Is(missing, ErrPlaylistNotFound) || !l.Has("a") {
		t.Errorf("err %v missing %v has %v", err, missing, l.Has("a"))
	}
}

func TestPlaylistsDoNotShowUpAsSongs(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "a", "A", "One")
	l.CreatePlaylist("p")
	os.WriteFile(filepath.Join(l.Dir, playlistDir, "broken.json"), []byte("{"), 0o644)

	tracks, _ := l.Load()
	playlists, _ := l.Playlists()

	if ids(tracks) != "a" || len(playlists) != 1 {
		t.Errorf("tracks %s, playlists %d", ids(tracks), len(playlists))
	}
}
