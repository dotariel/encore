package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Files kept beside <id>.m4a: the analysis outline, the lyrics cache, the cover and
// the saved radio.
const (
	outlineExt     = ".outline"
	lyricsExt      = ".lrc"
	plainLyricsExt = ".txt"
	noLyricsExt    = ".nolyrics"
	coverExt       = ".jpg"
	noCoverExt     = ".nocover"
	radioExt       = ".radio"
)

func (l *Library) sidecars(id string) []string {
	var paths []string
	for _, ext := range []string{outlineExt, lyricsExt, plainLyricsExt, noLyricsExt, coverExt, noCoverExt, radioExt} {
		paths = append(paths, filepath.Join(l.Dir, id+ext))
	}
	return paths
}

// SaveAnalysis stores a song's gain and features in its metadata and its outline beside
// it. An instrumental flag the song already has is kept: it comes from LRCLIB, not the audio.
func (l *Library) SaveAnalysis(id string, gain float64, outline []byte, f *Features) error {
	if err := writeAtomic(filepath.Join(l.Dir, id+outlineExt), outline); err != nil {
		return err
	}
	_, err := l.UpdateTrack(id, func(t *Track) error {
		t.Gain = &gain
		if f != nil {
			if t.Analysis != nil && f.Instrumental == nil {
				f.Instrumental = t.Analysis.Instrumental
			}
			t.Analysis = f
		}
		return nil
	})
	return err
}

// SetInstrumental records LRCLIB's answer on whether a song has words.
func (l *Library) SetInstrumental(id string, instrumental bool) error {
	_, err := l.UpdateTrack(id, func(t *Track) error {
		if t.Analysis == nil {
			t.Analysis = &Features{}
		}
		t.Analysis.Instrumental = &instrumental
		return nil
	})
	return err
}

// CoverPath is the song's square cover art, or "" when it has none yet.
func (l *Library) CoverPath(id string) string {
	path := filepath.Join(l.Dir, id+coverExt)
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// CoverLookedUp reports whether the song's cover was fetched, or found not to exist.
func (l *Library) CoverLookedUp(id string) bool {
	_, none := os.Stat(filepath.Join(l.Dir, id+noCoverExt))
	return l.CoverPath(id) != "" || none == nil
}

// SaveCover keeps a song's cover art; nil records that it has none, so it isn't looked
// up again.
func (l *Library) SaveCover(id string, jpg []byte) error {
	if jpg == nil {
		return writeAtomic(filepath.Join(l.Dir, id+noCoverExt), nil)
	}
	return writeAtomic(filepath.Join(l.Dir, id+coverExt), jpg)
}

// Outline is the song's loudness over time, one byte per span; nil until analyzed.
func (l *Library) Outline(id string) []byte {
	data, err := os.ReadFile(filepath.Join(l.Dir, id+outlineExt))
	if err != nil {
		return nil
	}
	return data
}

// Lyrics returns the cached synced lyrics, as LRC text. known is true once the song has
// been looked up, whether or not synced lyrics were found.
func (l *Library) Lyrics(id string) (lrc string, known bool) {
	if data, err := os.ReadFile(filepath.Join(l.Dir, id+lyricsExt)); err == nil {
		return string(data), true
	}
	for _, ext := range []string{plainLyricsExt, noLyricsExt} {
		if _, err := os.Stat(filepath.Join(l.Dir, id+ext)); err == nil {
			return "", true
		}
	}
	return "", false
}

// PlainLyrics returns the cached lyrics without timings, kept when LRCLIB had no synced ones.
func (l *Library) PlainLyrics(id string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(l.Dir, id+plainLyricsExt))
	return string(data), err == nil
}

func (l *Library) SavePlainLyrics(id, text string) error {
	return writeAtomic(filepath.Join(l.Dir, id+plainLyricsExt), []byte(text))
}

func (l *Library) SaveLyrics(id, lrc string) error {
	return writeAtomic(filepath.Join(l.Dir, id+lyricsExt), []byte(lrc))
}

// SaveNoLyrics records that the song has no synced lyrics, so it is not looked up again.
func (l *Library) SaveNoLyrics(id string) error {
	return writeAtomic(filepath.Join(l.Dir, id+noLyricsExt), nil)
}

// Radio is the list of similar songs saved for the song, as the finder wrote it, and when.
func (l *Library) Radio(id string) (data []byte, saved time.Time, ok bool) {
	path := filepath.Join(l.Dir, id+radioExt)
	info, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}, false
	}
	data, err = os.ReadFile(path)
	return data, info.ModTime(), err == nil
}

func (l *Library) SaveRadio(id string, data []byte) error {
	return writeAtomic(filepath.Join(l.Dir, id+radioExt), data)
}

func (l *Library) forgetRadio(id string) error {
	if err := os.Remove(filepath.Join(l.Dir, id+radioExt)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("forgetting similar songs: %w", err)
	}
	return nil
}

// ForgetLyrics drops whatever is cached of a song's lyrics, so they are looked up again.
func (l *Library) ForgetLyrics(id string) error { return l.forgetLyrics(id) }

func (l *Library) forgetLyrics(id string) error {
	for _, ext := range []string{lyricsExt, plainLyricsExt, noLyricsExt} {
		if err := os.Remove(filepath.Join(l.Dir, id+ext)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("forgetting lyrics: %w", err)
		}
	}
	return nil
}
