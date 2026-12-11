package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"encore/internal/client"
	"encore/internal/library"
	"encore/internal/protocol"
)

type result struct {
	code int
	out  string
	err  string
}

func writeTrack(t *testing.T, dir, id, artist, title string) {
	os.MkdirAll(dir, 0o755)
	meta, _ := json.Marshal(library.Track{ID: id, Artist: artist, Title: title, Duration: 215})
	if err := os.WriteFile(filepath.Join(dir, id+".json"), meta, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".m4a"), make([]byte, 2_000_000), 0o644); err != nil {
		t.Fatal(err)
	}
}

// beforeEach points both directories at temp folders and holds two songs in the library.
func beforeEach(t *testing.T) (lib, leaf string) {
	lib, leaf = t.TempDir(), t.TempDir()
	t.Setenv("ENCORE_LIBRARY", lib)
	t.Setenv("LEAF_AUDIO_DIR", leaf)
	t.Setenv("ENCORE_SOCKET", sockPath(t))
	original := newClient
	newClient = func(l *library.Library) *client.Client {
		c := client.New(protocol.SocketPath(), l.Dir)
		c.Start = func() error { return errors.New("tests never start a real server") }
		return c
	}
	t.Cleanup(func() { newClient = original })
	writeTrack(t, lib, "aaaaaaaaaaa", "Kenny Loggins", "Danger Zone")
	writeTrack(t, lib, "bbbbbbbbbbb", "Shakira", "Dai Dai")
	return lib, leaf
}

func runCLI(stdin string, args ...string) result {
	var out, errOut bytes.Buffer
	code := Run(args, IO{In: strings.NewReader(stdin), Out: &out, Err: &errOut})
	return result{code, out.String(), errOut.String()}
}

func TestListShowsNumberedSongsAndTotals(t *testing.T) {
	beforeEach(t)

	r := runCLI("", "list")

	want := "  1. Kenny Loggins - Danger Zone  [3:35, 2.0 MB, aaaaaaaaaaa]\n  2. Shakira - Dai Dai  [3:35, 2.0 MB, bbbbbbbbbbb]\n\n2 songs, 4.0 MB\n"
	if r.code != 0 || r.out != want {
		t.Errorf("code %d, out:\n%s\nwant:\n%s", r.code, r.out, want)
	}
}

func TestListFilterKeepsListNumbers(t *testing.T) {
	beforeEach(t)

	r := runCLI("", "ls", "shakira")

	if !strings.HasPrefix(r.out, "  2. Shakira - Dai Dai") || !strings.Contains(r.out, "1 songs") {
		t.Errorf("out:\n%s", r.out)
	}
}

func TestDeleteAsksAndHonoursTheAnswer(t *testing.T) {
	testCases := []struct {
		stdin   string
		args    []string
		deleted bool
	}{
		{"n\n", []string{"delete", "danger"}, false},
		{"", []string{"delete", "danger"}, false},
		{"y\n", []string{"delete", "danger"}, true},
		{"", []string{"rm", "1", "-y"}, true},
	}

	for _, tc := range testCases {
		lib, _ := beforeEach(t)

		r := runCLI(tc.stdin, tc.args...)

		gone := !library.NewLibrary(lib).Has("aaaaaaaaaaa")
		if r.code != 0 || gone != tc.deleted {
			t.Errorf("%v with %q: code %d deleted %v, want %v; out %q err %q", tc.args, tc.stdin, r.code, gone, tc.deleted, r.out, r.err)
		}
	}
}

func TestAmbiguousDeleteListsTheMatchesAndDeletesNothing(t *testing.T) {
	lib, _ := beforeEach(t)

	r := runCLI("", "delete", "a", "-y")

	if r.code != 1 || !strings.Contains(r.err, `"a" matches 2 songs; be more specific:`) || !strings.Contains(r.err, "Dai Dai") {
		t.Errorf("code %d err:\n%s", r.code, r.err)
	}
	if tracks, _ := library.NewLibrary(lib).Load(); len(tracks) != 2 {
		t.Errorf("%d songs left, want 2", len(tracks))
	}
}

func TestRenameSetsArtistAndTitle(t *testing.T) {
	lib, _ := beforeEach(t)

	r := runCLI("", "rename", "2", "Shakira", "-", "Dai", "Dai", "(Remix)")

	got, _ := library.NewLibrary(lib).Get("bbbbbbbbbbb")
	if r.code != 0 || got.Artist != "Shakira" || got.Title != "Dai Dai (Remix)" {
		t.Errorf("code %d err %q, got %+v", r.code, r.err, got)
	}
	if r.out != "Renamed Shakira - Dai Dai to Shakira - Dai Dai (Remix)\n" {
		t.Errorf("out %q", r.out)
	}
}

func TestImportReportsCopiedAndSkipped(t *testing.T) {
	_, leaf := beforeEach(t)
	writeTrack(t, leaf, "aaaaaaaaaaa", "Kenny Loggins", "Danger Zone")
	writeTrack(t, leaf, "ccccccccccc", "Milli Vanilli", "Girl I'm Gonna Miss You")

	r := runCLI("", "import")

	if r.code != 0 || !strings.Contains(r.out, "Imported 1 songs from "+leaf+", 1 already here") {
		t.Errorf("code %d out %q err %q", r.code, r.out, r.err)
	}
}

func TestBareCommandAndPlayOpenThePlayer(t *testing.T) {
	beforeEach(t)
	orig := runTUI
	defer func() { runTUI = orig }()
	var starts []startAt
	runTUI = func(_, _ *library.Library, start startAt) error {
		starts = append(starts, start)
		return nil
	}

	bare := runCLI("")
	play := runCLI("", "play", "dai", "dai")
	playlist := runCLI("", "playlist", "play", "road", "trip")

	want := []startAt{{}, {song: "dai dai"}, {playlist: "road trip"}}
	if bare.code != 0 || play.code != 0 || playlist.code != 0 || len(starts) != 3 {
		t.Fatalf("codes %d %d %d, starts %+v", bare.code, play.code, playlist.code, starts)
	}
	for i := range want {
		if starts[i] != want[i] {
			t.Errorf("start %d = %+v, want %+v", i, starts[i], want[i])
		}
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	testCases := [][]string{
		{"frobnicate"},
		{"add"},
		{"delete", "-y"},
		{"rename", "1"},
	}

	for _, args := range testCases {
		beforeEach(t)

		r := runCLI("", args...)

		if r.code != 2 || !strings.Contains(r.err, "Usage:") {
			t.Errorf("%v: code %d err %q", args, r.code, r.err)
		}
	}
}

func TestHelpPrintsUsage(t *testing.T) {
	r := runCLI("", "--help")

	if r.code != 0 || !strings.Contains(r.out, "encore import") {
		t.Errorf("code %d out %q", r.code, r.out)
	}
}

func TestDirectoriesFollowTheEnvironment(t *testing.T) {
	// The default library moves an old folder in the home directory, so HOME is a temp dir.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ENCORE_LIBRARY", "/lib")
	t.Setenv("LEAF_AUDIO_DIR", "/cache")

	if LibraryDir() != "/lib" || LeafCacheDir() != "/cache" {
		t.Errorf("LibraryDir %q LeafCacheDir %q", LibraryDir(), LeafCacheDir())
	}
	t.Setenv("ENCORE_LIBRARY", "")
	if !strings.HasSuffix(LibraryDir(), filepath.Join(".encore", "library")) {
		t.Errorf("default LibraryDir %q", LibraryDir())
	}
}

func TestDefaultLibraryMovesAnOldFolderOverOnce(t *testing.T) {
	testCases := []string{"encore", "tapedeck", "leaf-audio"}

	for _, old := range testCases {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("ENCORE_LIBRARY", "")
		t.Setenv("ENCORE_SOCKET", filepath.Join(home, "no-server.sock"))
		writeTrack(t, filepath.Join(home, "Music", old), "aaaaaaaaaaa", "Kenny Loggins", "Danger Zone")

		dir := LibraryDir()
		writeTrack(t, filepath.Join(home, "Music", old), "bbbbbbbbbbb", "Shakira", "Dai Dai")
		LibraryDir()

		if dir != filepath.Join(home, ".encore", "library") {
			t.Errorf("%s: LibraryDir = %q", old, dir)
		}
		if _, err := os.Stat(filepath.Join(dir, "aaaaaaaaaaa.m4a")); err != nil {
			t.Errorf("%s: old song not moved: %v", old, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "bbbbbbbbbbb.m4a")); err == nil {
			t.Errorf("%s: a second run moved the old folder over the new library", old)
		}
	}
}

func TestAddImportsFilesFromDiskAndSaysWhatHappened(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	lib, _ := beforeEach(t)
	dir := t.TempDir()
	song := filepath.Join(dir, "Blur - Song 2.wav")
	if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1", song).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	broken := filepath.Join(dir, "broken.mp3")
	os.WriteFile(broken, []byte("not audio"), 0o644)

	first := runCLI("", "add", dir)
	again := runCLI("", "add", song)

	if first.code != 0 || !strings.Contains(first.out, "Added Blur - Song 2 (0:01)") || !strings.Contains(first.out, "Skipped broken.mp3") || !strings.Contains(first.out, "1 added, 0 already here, 1 skipped") {
		t.Errorf("first: code %d out %q err %q", first.code, first.out, first.err)
	}
	if again.code != 0 || again.out != "Already here: Blur - Song 2\n" {
		t.Errorf("again: code %d out %q", again.code, again.out)
	}
	if tracks, _ := library.NewLibrary(lib).Load(); len(tracks) != 3 {
		t.Errorf("library has %d songs, want 3", len(tracks))
	}
}

func TestTheOldLibraryStaysPutWhileAServerRuns(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".encore", "library")
	music := filepath.Join(home, "Music", "encore")
	writeTrack(t, music, "aaaaaaaaaaa", "Kenny Loggins", "Danger Zone")

	moveOldLibrary(dir, func() bool { return true }, music)

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("moved the library while a server was running")
	}
	if _, err := os.Stat(filepath.Join(music, "aaaaaaaaaaa.m4a")); err != nil {
		t.Errorf("old library disturbed: %v", err)
	}
}
