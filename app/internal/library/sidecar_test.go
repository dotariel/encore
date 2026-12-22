package library

import (
	"os"
	"path/filepath"
	"testing"
)

// beforeEachSong is a library holding one song, "a".
func beforeEachSong(t *testing.T) *Library {
	l := NewLibrary(t.TempDir())
	if _, err := l.Add(Track{ID: "a", Artist: "Abba", Title: "Waterloo"}, writeAudio(t)); err != nil {
		t.Fatal(err)
	}
	return l
}

func writeAudio(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "a.m4a")
	if err := os.WriteFile(path, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSaveAnalysisStoresTheGainAndOutline(t *testing.T) {
	l := beforeEachSong(t)

	if err := l.SaveAnalysis("a", -3.5, []byte{1, 2, 3}, nil); err != nil {
		t.Fatal(err)
	}

	got, _ := l.Get("a")
	if got.Gain == nil || *got.Gain != -3.5 || string(l.Outline("a")) != "\x01\x02\x03" {
		t.Errorf("gain %v outline %v", got.Gain, l.Outline("a"))
	}
}

func TestLyricsCacheKnowsFoundAndNotFound(t *testing.T) {
	l := beforeEachSong(t)
	_, unknown := l.Lyrics("a")

	l.SaveNoLyrics("a")
	none, knownNone := l.Lyrics("a")
	l.SaveLyrics("a", "[00:01.00]hi")
	lrc, known := l.Lyrics("a")

	if unknown || !knownNone || none != "" || !known || lrc != "[00:01.00]hi" {
		t.Errorf("unknown %v none %q/%v lrc %q/%v", unknown, none, knownNone, lrc, known)
	}
}

func TestRenameForgetsLyricsAndTheRadioAndDeleteRemovesEverySidecar(t *testing.T) {
	l := beforeEachSong(t)
	l.SaveNoLyrics("a")
	l.SaveRadio("a", []byte("x"))
	l.SaveAnalysis("a", 0, []byte{9}, nil)
	track, _ := l.Get("a")

	renamed, err := l.Rename(track, "ABBA", "Waterloo")
	_, known := l.Lyrics("a")
	_, _, radio := l.Radio("a")
	if err != nil || known || radio {
		t.Errorf("rename err %v, lyrics still known %v, radio still saved %v", err, known, radio)
	}
	l.SaveLyrics("a", "x")
	l.SaveRadio("a", []byte("x"))
	if err := l.Delete(renamed); err != nil {
		t.Fatal(err)
	}

	left, _ := filepath.Glob(filepath.Join(l.Dir, "a.*"))
	if len(left) != 0 {
		t.Errorf("left behind %v", left)
	}
}
