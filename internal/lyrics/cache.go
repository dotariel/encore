package lyrics

import (
	"context"
	"strings"

	"encore/internal/library"
)

// Looker asks for a song's lyrics; Fetcher does.
type Looker interface {
	Lookup(ctx context.Context, artist, title string, duration float64) (Answer, error)
}

// Song is what the library knows of a song's lyrics.
type Song struct {
	// Synced is LRC text with timings; Plain is the words alone. Either may be empty.
	Synced, Plain string
	Known         bool
}

// Text is the words, without timings, from whichever form the song has.
func (s Song) Text() string {
	if s.Synced != "" {
		return PlainText(s.Synced)
	}
	return strings.TrimSpace(s.Plain)
}

// Cached is the song's lyrics as stored, without asking anyone.
func Cached(lib *library.Library, id string) Song {
	lrc, known := lib.Lyrics(id)
	plain, _ := lib.PlainLyrics(id)
	return Song{Synced: lrc, Plain: plain, Known: known}
}

// Store keeps an answer beside the song: synced lyrics as .lrc, plain ones as .txt when there
// are no synced ones, and a note that there are none otherwise. It records whether the song
// has words when LRCLIB said.
func Store(lib *library.Library, id string, a Answer) error {
	var err error
	switch {
	case a.Synced != "":
		err = lib.SaveLyrics(id, a.Synced)
	case a.Plain != "":
		err = lib.SavePlainLyrics(id, a.Plain)
	default:
		err = lib.SaveNoLyrics(id)
	}
	if err == nil && a.Instrumental != nil {
		err = lib.SetInstrumental(id, *a.Instrumental)
	}
	return err
}

// ForTrack returns the song's lyrics, asking LRCLIB and storing the answer when the song has
// never been looked up, or always with refresh. A failed lookup stores nothing.
func ForTrack(ctx context.Context, lib *library.Library, look Looker, t library.Track, refresh bool) (Song, error) {
	if s := Cached(lib, t.ID); s.Known && !refresh {
		return s, nil
	}
	a, err := look.Lookup(ctx, t.Artist, t.Title, t.Duration)
	if err != nil {
		return Song{}, err
	}
	if refresh {
		lib.ForgetLyrics(t.ID)
	}
	if err := Store(lib, t.ID, a); err != nil {
		return Song{}, err
	}
	return Cached(lib, t.ID), nil
}

// PlainText drops an LRC text's timings and metadata, keeping one line per sung line.
func PlainText(lrc string) string {
	var lines []string
	for _, l := range Parse(lrc) {
		lines = append(lines, l.Text)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
