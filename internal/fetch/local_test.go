package fetch

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"encore/internal/analysis"
	"encore/internal/library"
)

func TestLocalPathReadsWhatATerminalPastesForADroppedFile(t *testing.T) {
	dir := t.TempDir()
	spaced := filepath.Join(dir, "My Song.mp3")
	os.WriteFile(spaced, nil, 0o644)
	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	os.WriteFile(filepath.Join(wd, "here.mp3"), nil, 0o644)
	defer os.Remove(filepath.Join(wd, "here.mp3"))
	testCases := []struct {
		input string
		want  string
	}{
		{spaced, spaced},
		{"  '" + spaced + "'  ", spaced},
		{`"` + spaced + `"`, spaced},
		{strings.ReplaceAll(spaced, " ", `\ `), spaced},
		{"file://" + spaced, spaced},
		{"~", home},
		{dir, dir},
		{"here.mp3", "here.mp3"},
		{"danger zone", ""},
		{"/no/such/file.mp3", ""},
		{"https://youtu.be/CG2Kyq8llOw", ""},
	}

	for _, tc := range testCases {
		got, ok := LocalPath(tc.input)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("LocalPath(%q) = %q, %v; want %q", tc.input, got, ok, tc.want)
		}
	}
}

func TestNameFromFileDropsTrackNumbersAndSplitsArtist(t *testing.T) {
	testCases := []struct {
		file, artist, title string
	}{
		{"03 - Daft Punk - Da Funk.flac", "Daft Punk", "Da Funk"},
		{"1. Song 2.mp3", "", "Song 2"},
		{"Blur - Song 2.mp3", "Blur", "Song 2"},
		{"Untitled.wav", "", "Untitled"},
		{"1999.mp3", "", "1999"},
	}

	for _, tc := range testCases {
		artist, title := nameFromFile("/x/" + tc.file)
		if artist != tc.artist || title != tc.title {
			t.Errorf("nameFromFile(%q) = %q, %q", tc.file, artist, title)
		}
	}
}

// beforeEachLocal needs the real ffmpeg; it makes a folder of audio files the way a person
// keeps them and a fetcher over an empty library.
func beforeEachLocal(t *testing.T) (*Fetcher, string) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "Album"), 0o755)
	tone := func(name string, extra ...string) {
		args := append([]string{"-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1"}, extra...)
		args = append(args, filepath.Join(dir, name))
		if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("making %s: %v %s", name, err, out)
		}
	}
	tone("tagged.mp3", "-metadata", "artist=Blur", "-metadata", "title=Song 2", "-metadata", "date=1997", "-metadata", "album=Blur", "-metadata", "genre=Britpop")
	tone("Album/03 - Daft Punk - Da Funk.wav")
	tone("Album/already.m4a", "-c:a", "aac")
	os.WriteFile(filepath.Join(dir, "Album", "cover.jpg"), []byte("not audio"), 0o644)
	f := NewFetcher(library.NewLibrary(t.TempDir()))
	f.Analyze = func(context.Context, string) (analysis.Result, error) {
		return analysis.Result{Gain: 1, Outline: []byte{1}}, nil
	}
	return f, dir
}

func TestImportAddsEveryAudioFileInAFolderOnce(t *testing.T) {
	f, dir := beforeEachLocal(t)
	var first, second []Imported

	f.Import(context.Background(), dir, func(i Imported) { first = append(first, i) })
	f.Import(context.Background(), dir, func(i Imported) { second = append(second, i) })

	tracks, _ := f.Library.Load()
	var names []string
	for _, tr := range tracks {
		names = append(names, tr.Name())
	}
	if strings.Join(names, ",") != "already,Blur - Song 2,Daft Punk - Da Funk" || len(first) != 3 {
		t.Errorf("library %v after %d imports", names, len(first))
	}
	for _, i := range first {
		if !i.Added || i.Err != nil || i.Track.Gain == nil || len(i.Track.ID) != 11 {
			t.Errorf("first import of %s: %+v", i.Path, i)
		}
	}
	if blur := tracks[1]; blur.Year != 1997 || blur.Album != "Blur" || strings.Join(blur.Genres, ",") != "britpop" {
		t.Errorf("tags not kept: %+v", blur)
	}
	for _, i := range second {
		if i.Added || i.Err != nil {
			t.Errorf("second import of %s added it again: %+v", i.Path, i)
		}
	}
}

func TestAnAACFileIsCopiedAsItIs(t *testing.T) {
	f, dir := beforeEachLocal(t)
	src := filepath.Join(dir, "Album", "already.m4a")

	tr, err := f.Fetch(context.Background(), src)

	original, _ := os.ReadFile(src)
	stored, _ := os.ReadFile(f.Library.AudioPath(tr.ID))
	if err != nil || !bytes.Equal(original, stored) || tr.Duration < 0.9 {
		t.Errorf("err %v, copied unchanged %v, duration %v", err, bytes.Equal(original, stored), tr.Duration)
	}
	if _, err := os.Stat(src); err != nil {
		t.Errorf("the original was moved: %v", err)
	}
}

func TestFetchRefusesAFolder(t *testing.T) {
	f, dir := beforeEachLocal(t)

	_, err := f.Fetch(context.Background(), dir)

	if err == nil || !strings.Contains(err.Error(), "is a folder") {
		t.Errorf("err = %v", err)
	}
}
