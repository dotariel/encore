package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Files kept beside <id>.m4a: the analysis outline and the lyrics cache.
const (
	outlineExt  = ".outline"
	lyricsExt   = ".lrc"
	noLyricsExt = ".nolyrics"
)

func (l *Library) sidecars(id string) []string {
	var paths []string
	for _, ext := range []string{outlineExt, lyricsExt, noLyricsExt} {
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

// Outline is the song's loudness over time, one byte per span; nil until analyzed.
func (l *Library) Outline(id string) []byte {
	data, err := os.ReadFile(filepath.Join(l.Dir, id+outlineExt))
	if err != nil {
		return nil
	}
	return data
}

// Lyrics returns the cached LRC text. known is true once the song has been looked up,
// whether or not lyrics were found.
func (l *Library) Lyrics(id string) (lrc string, known bool) {
	if data, err := os.ReadFile(filepath.Join(l.Dir, id+lyricsExt)); err == nil {
		return string(data), true
	}
	_, err := os.Stat(filepath.Join(l.Dir, id+noLyricsExt))
	return "", err == nil
}

func (l *Library) SaveLyrics(id, lrc string) error {
	return writeAtomic(filepath.Join(l.Dir, id+lyricsExt), []byte(lrc))
}

// SaveNoLyrics records that the song has no synced lyrics, so it is not looked up again.
func (l *Library) SaveNoLyrics(id string) error {
	return writeAtomic(filepath.Join(l.Dir, id+noLyricsExt), nil)
}

func (l *Library) forgetLyrics(id string) error {
	for _, ext := range []string{lyricsExt, noLyricsExt} {
		if err := os.Remove(filepath.Join(l.Dir, id+ext)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("forgetting lyrics: %w", err)
		}
	}
	return nil
}
