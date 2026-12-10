package cli

import (
	"strings"
	"testing"

	"leaf-audio/internal/library"
)

func TestPlaylistCommandsBuildAndShowAPlaylist(t *testing.T) {
	lib, _ := beforeEach(t)

	steps := []struct {
		args []string
		out  string
	}{
		{[]string{"playlist"}, "No playlists."},
		{[]string{"playlist", "new", "Road", "Trip"}, "Created Road Trip\n"},
		{[]string{"playlist", "add", "road trip", "shakira"}, "Added Shakira - Dai Dai to Road Trip\n"},
		{[]string{"playlist", "add", "road trip", "1"}, "Added Kenny Loggins - Danger Zone to Road Trip\n"},
		{[]string{"playlist", "add", "road trip", "danger"}, "Kenny Loggins - Danger Zone is already in Road Trip\n"},
		{[]string{"playlists"}, "Road Trip  (2 songs)\n"},
		{[]string{"playlist", "show", "road", "trip"}, "Road Trip\n\n  1. Shakira - Dai Dai  [3:35, 2.0 MB, bbbbbbbbbbb]\n  2. Kenny Loggins - Danger Zone  [3:35, 2.0 MB, aaaaaaaaaaa]\n"},
		{[]string{"playlist", "remove", "road trip", "1"}, "Removed Shakira - Dai Dai from Road Trip\n"},
		{[]string{"playlist", "rename", "road trip", "Drive"}, "Renamed Road Trip to Drive\n"},
		{[]string{"playlist", "delete", "drive", "-y"}, "Deleted the playlist Drive\n"},
	}

	for _, step := range steps {
		r := runCLI("", step.args...)
		if r.code != 0 || !strings.Contains(r.out, step.out) {
			t.Errorf("%v: code %d out %q err %q, want %q", step.args, r.code, r.out, r.err, step.out)
		}
	}
	if playlists, _ := library.NewLibrary(lib).Playlists(); len(playlists) != 0 {
		t.Errorf("playlists left: %+v", playlists)
	}
}

func TestPlaylistRemoveByTextAndDeleteAsks(t *testing.T) {
	beforeEach(t)
	runCLI("", "playlist", "new", "Mix")
	runCLI("", "playlist", "add", "mix", "shakira")

	removed := runCLI("", "playlist", "remove", "mix", "dai")
	kept := runCLI("n\n", "playlist", "delete", "mix")
	shown := runCLI("", "playlist", "show", "mix")

	if removed.out != "Removed Shakira - Dai Dai from Mix\n" {
		t.Errorf("remove out %q err %q", removed.out, removed.err)
	}
	if !strings.Contains(kept.out, "Kept it.") || !strings.Contains(shown.out, "No songs.") {
		t.Errorf("kept %q shown %q", kept.out, shown.out)
	}
}

func TestPlaylistErrors(t *testing.T) {
	testCases := []struct {
		args []string
		code int
		err  string
	}{
		{[]string{"playlist", "show", "nope"}, 1, "no playlist by that name"},
		{[]string{"playlist", "new", "Mix"}, 1, "a playlist by that name exists"},
		{[]string{"playlist", "add", "mix", "zzz"}, 1, "no song matches"},
		{[]string{"playlist", "add", "mix"}, 2, "needs a name and one more argument"},
		{[]string{"playlist", "new"}, 2, "needs a name"},
		{[]string{"playlist", "shuffle", "mix"}, 2, "unknown playlist command shuffle"},
	}

	for _, tc := range testCases {
		beforeEach(t)
		runCLI("", "playlist", "new", "Mix")

		r := runCLI("", tc.args...)

		if r.code != tc.code || !strings.Contains(r.err, tc.err) {
			t.Errorf("%v: code %d err %q, want %d %q", tc.args, r.code, r.err, tc.code, tc.err)
		}
	}
}
