package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func beforeEach(t *testing.T) *Library {
	return NewLibrary(t.TempDir())
}

func writeTrack(t *testing.T, l *Library, id, artist, title string) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(Track{ID: id, Title: title, Artist: artist, Duration: 61})
	if err := os.WriteFile(filepath.Join(l.Dir, id+".json"), meta, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.Dir, id+".m4a"), []byte("audio-"+id), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeFound(t *testing.T, l *Library, found map[string]string) {
	data, _ := json.Marshal(found)
	if err := os.WriteFile(filepath.Join(l.Dir, foundFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFound(t *testing.T, l *Library) map[string]string {
	found, err := l.found()
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestLoadSortsByArtistThenTitleIgnoringCase(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "c", "beta", "Zed")
	writeTrack(t, l, "a", "Beta", "alpha")
	writeTrack(t, l, "b", "Alpha", "Song")

	tracks, err := l.Load()
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"b", "a", "c"}
	if len(tracks) != len(want) {
		t.Fatalf("loaded %d tracks, want %d", len(tracks), len(want))
	}
	for i, id := range want {
		if tracks[i].ID != id || tracks[i].N != i+1 {
			t.Errorf("track %d = %s (N=%d), want %s (N=%d)", i, tracks[i].ID, tracks[i].N, id, i+1)
		}
	}
	if tracks[0].Size != int64(len("audio-b")) {
		t.Errorf("size = %d, want %d", tracks[0].Size, len("audio-b"))
	}
}

func TestLoadSkipsFoundMapBrokenAndHalfWrittenEntries(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "good", "A", "Good")
	writeFound(t, l, map[string]string{"words": "good"})
	os.WriteFile(filepath.Join(l.Dir, "broken.json"), []byte("{not json"), 0o644)
	os.WriteFile(filepath.Join(l.Dir, "noaudio.json"), []byte(`{"id":"noaudio","title":"T"}`), 0o644)
	os.WriteFile(filepath.Join(l.Dir, "notitle.json"), []byte(`{"id":"notitle"}`), 0o644)
	os.WriteFile(filepath.Join(l.Dir, "notitle.m4a"), []byte("x"), 0o644)

	tracks, err := l.Load()
	if err != nil {
		t.Fatal(err)
	}

	if len(tracks) != 1 || tracks[0].ID != "good" {
		t.Errorf("loaded %+v, want only good", tracks)
	}
}

func TestLoadOfMissingDirectoryIsEmpty(t *testing.T) {
	l := NewLibrary(filepath.Join(t.TempDir(), "absent"))

	tracks, err := l.Load()

	if err != nil || len(tracks) != 0 {
		t.Errorf("Load() = %v, %v; want empty, nil", tracks, err)
	}
}

func TestFindByNumberIdOrText(t *testing.T) {
	tracks := []Track{
		{ID: "id1", Artist: "Kenny Loggins", Title: "Danger Zone", N: 1},
		{ID: "id2", Artist: "Shakira", Title: "Dai Dai", N: 2},
		{ID: "id3", Artist: "Shakira", Title: "Hips", N: 3},
	}
	testCases := []struct {
		query string
		want  []string
	}{
		{"2", []string{"id2"}},
		{"id3", []string{"id3"}},
		{"danger", []string{"id1"}},
		{"SHAKIRA", []string{"id2", "id3"}},
		{"kenny loggins danger", []string{"id1"}},
		{"9", nil},
		{"nothing", nil},
	}

	for _, tc := range testCases {
		got := Find(tracks, tc.query)
		if len(got) != len(tc.want) {
			t.Errorf("Find(%q) found %d, want %d", tc.query, len(got), len(tc.want))
			continue
		}
		for i := range got {
			if got[i].ID != tc.want[i] {
				t.Errorf("Find(%q)[%d] = %s, want %s", tc.query, i, got[i].ID, tc.want[i])
			}
		}
	}
}

func TestOneReportsNotFoundAndAmbiguousMatches(t *testing.T) {
	tracks := []Track{{ID: "a", Artist: "X", Title: "One"}, {ID: "b", Artist: "X", Title: "Two"}}

	_, missing := One(tracks, "zzz")
	_, ambiguous := One(tracks, "x")
	found, err := One(tracks, "two")

	if !errors.Is(missing, ErrNotFound) {
		t.Errorf("missing error = %v, want ErrNotFound", missing)
	}
	var amb *AmbiguousError
	if !errors.Is(ambiguous, ErrAmbiguous) || !errors.As(ambiguous, &amb) || len(amb.Matches) != 2 {
		t.Errorf("ambiguous error = %v, want ErrAmbiguous with 2 matches", ambiguous)
	}
	if err != nil || found.ID != "b" {
		t.Errorf("One(two) = %v, %v; want b", found.ID, err)
	}
}

func TestDeleteRemovesFilesAndFoundEntriesForThatTrackOnly(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "gone", "A", "Gone")
	writeTrack(t, l, "kept", "B", "Kept")
	writeFound(t, l, map[string]string{"gone words": "gone", "gone link": "gone", "kept words": "kept"})
	track, _ := l.Get("gone")

	if err := l.Delete(track); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(l.AudioPath("gone")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("audio still present: %v", err)
	}
	if l.Has("gone") || !l.Has("kept") {
		t.Errorf("Has(gone)=%v Has(kept)=%v, want false true", l.Has("gone"), l.Has("kept"))
	}
	found := readFound(t, l)
	if len(found) != 1 || found["kept words"] != "kept" {
		t.Errorf("found = %v, want only kept words", found)
	}
}

func TestRenameKeepsIdAndDuration(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "x", "Old Artist", "Old Title")
	track, _ := l.Get("x")

	if _, err := l.Rename(track, " New Artist ", " New Title "); err != nil {
		t.Fatal(err)
	}

	got, err := l.Get("x")
	if err != nil {
		t.Fatal(err)
	}
	if got.Artist != "New Artist" || got.Title != "New Title" || got.Duration != 61 || got.ID != "x" {
		t.Errorf("after rename = %+v", got)
	}
}

func TestRenameRefusesAnEmptyTitle(t *testing.T) {
	l := beforeEach(t)
	writeTrack(t, l, "x", "A", "T")
	track, _ := l.Get("x")

	_, err := l.Rename(track, "A", "  ")

	if err == nil {
		t.Error("Rename with empty title succeeded, want an error")
	}
}

func TestAddMovesAudioInAndWritesDetails(t *testing.T) {
	l := NewLibrary(filepath.Join(t.TempDir(), "lib"))
	src := filepath.Join(t.TempDir(), "dl.m4a")
	os.WriteFile(src, []byte("sound"), 0o644)

	got, err := l.Add(Track{ID: "new", Title: "Song", Artist: "Band", Duration: 3}, src)

	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "new" || got.Size != 5 || !l.Has("new") {
		t.Errorf("Add = %+v, Has=%v", got, l.Has("new"))
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("source still present after move: %v", err)
	}
}

func TestRememberRoundTrips(t *testing.T) {
	l := beforeEach(t)

	if err := l.Remember("some words", "abc"); err != nil {
		t.Fatal(err)
	}

	id, ok := l.Remembered("some words")
	_, missing := l.Remembered("other")
	if !ok || id != "abc" || missing {
		t.Errorf("Remembered = %q %v, other=%v", id, ok, missing)
	}
}

func TestCorruptFoundMapStartsOver(t *testing.T) {
	l := beforeEach(t)
	os.WriteFile(filepath.Join(l.Dir, foundFile), []byte("{oops"), 0o644)

	err := l.Remember("w", "id")

	if err != nil {
		t.Fatal(err)
	}
	if found := readFound(t, l); len(found) != 1 || found["w"] != "id" {
		t.Errorf("found = %v", found)
	}
}

func TestImportCopiesMissingTracksAndTheirFoundEntries(t *testing.T) {
	cache := NewLibrary(t.TempDir())
	writeTrack(t, cache, "one", "A", "One")
	writeTrack(t, cache, "two", "B", "Two")
	writeFound(t, cache, map[string]string{"one words": "one", "two words": "two", "stale": "deleted"})
	l := beforeEach(t)
	writeTrack(t, l, "two", "B", "Two renamed")
	writeFound(t, l, map[string]string{"mine": "two"})

	copied, skipped, err := l.Import(cache)

	if err != nil {
		t.Fatal(err)
	}
	if copied != 1 || skipped != 1 {
		t.Errorf("copied=%d skipped=%d, want 1 1", copied, skipped)
	}
	if got, _ := l.Get("two"); got.Title != "Two renamed" {
		t.Errorf("existing track overwritten: %+v", got)
	}
	if !l.Has("one") || !cache.Has("one") {
		t.Errorf("one: library=%v cache=%v, want both true", l.Has("one"), cache.Has("one"))
	}
	found := readFound(t, l)
	want := map[string]string{"mine": "two", "one words": "one", "two words": "two"}
	if len(found) != len(want) {
		t.Errorf("found = %v, want %v", found, want)
	}
	for k, v := range want {
		if found[k] != v {
			t.Errorf("found[%q] = %q, want %q", k, found[k], v)
		}
	}
}

func TestNameOmitsAMissingArtist(t *testing.T) {
	testCases := []struct {
		track Track
		want  string
	}{
		{Track{Artist: "A", Title: "T"}, "A - T"},
		{Track{Title: "T"}, "T"},
	}

	for _, tc := range testCases {
		if got := tc.track.Name(); got != tc.want {
			t.Errorf("Name(%+v) = %q, want %q", tc.track, got, tc.want)
		}
	}
}

func TestMatchFiltersOnArtistAndTitleTextOnly(t *testing.T) {
	tracks := []Track{{N: 1, Artist: "Abba", Title: "Waterloo"}, {N: 2, Artist: "Cher", Title: "Believe 1"}}
	testCases := []struct {
		filter string
		want   int
	}{
		{"abba", 1},
		{"WATER", 1},
		{"1", 1},
		{"e", 2},
		{"zz", 0},
	}

	for _, tc := range testCases {
		if got := Match(tracks, tc.filter); len(got) != tc.want {
			t.Errorf("Match(%q) = %d tracks, want %d", tc.filter, len(got), tc.want)
		}
	}
}
