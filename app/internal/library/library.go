package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const foundFile = "found.json"

var (
	ErrNotFound  = errors.New("no song matches")
	ErrAmbiguous = errors.New("more than one song matches")
)

// AmbiguousError carries the matches so a caller can show them.
type AmbiguousError struct {
	Query   string
	Matches []Track
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("%q matches %d songs", e.Query, len(e.Matches))
}

func (e *AmbiguousError) Unwrap() error { return ErrAmbiguous }

type Track struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	// Gain levels the song's loudness, in dB; nil until the song has been analyzed.
	Gain *float64 `json:"gain,omitempty"`

	Album  string   `json:"album,omitempty"`
	Year   int      `json:"year,omitempty"`
	Genres []string `json:"genres,omitempty"`
	Moods  []string `json:"moods,omitempty"`
	// Tags and Description are what the person or an agent says a song is for.
	Tags        []string `json:"tags,omitempty"`
	Description string   `json:"description,omitempty"`
	// Shelf is the group of All songs the person or an agent put the song in; empty leaves
	// it to a guess.
	Shelf string `json:"shelf,omitempty"`
	// Liked is nil until the person says; false means "don't pick this for me".
	Liked    *bool     `json:"liked,omitempty"`
	Analysis *Features `json:"analysis,omitempty"`
	// Enriched is when genres and moods were last looked up, as YYYY-MM-DD.
	Enriched string `json:"enriched,omitempty"`

	N    int    `json:"-"`
	Path string `json:"-"`
	Size int64  `json:"-"`
	// Added is when the song's file was saved to the library.
	Added time.Time `json:"-"`
	// On is the shelf the song shows on, chosen or guessed. Only Load sets it, since a guess
	// needs the whole library.
	On string `json:"-"`
}

func (t Track) Name() string {
	if t.Artist == "" {
		return t.Title
	}
	return t.Artist + " - " + t.Title
}

type Library struct {
	Dir string
}

func NewLibrary(dir string) *Library {
	return &Library{Dir: dir}
}

func (l *Library) AudioPath(id string) string { return filepath.Join(l.Dir, id+".m4a") }

func (l *Library) metaPath(id string) string { return filepath.Join(l.Dir, id+".json") }

// Has reports whether both files of a track are present; leaf lists a track only then too.
func (l *Library) Has(id string) bool {
	_, audioErr := os.Stat(l.AudioPath(id))
	_, metaErr := os.Stat(l.metaPath(id))
	return audioErr == nil && metaErr == nil
}

// Load returns the tracks sorted by artist then title, numbered from 1. A missing
// directory is an empty library.
func (l *Library) Load() ([]Track, error) {
	entries, err := os.ReadDir(l.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading library %s: %w", l.Dir, err)
	}
	var tracks []Track
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == foundFile || name == settingsFile || filepath.Ext(name) != ".json" {
			continue
		}
		t, ok := l.read(strings.TrimSuffix(name, ".json"))
		if ok {
			tracks = append(tracks, t)
		}
	}
	sortTracks(tracks)
	shelve(tracks)
	return tracks, nil
}

func (l *Library) read(id string) (Track, bool) {
	data, err := os.ReadFile(l.metaPath(id))
	if err != nil {
		return Track{}, false
	}
	var t Track
	if json.Unmarshal(data, &t) != nil || t.Title == "" {
		return Track{}, false
	}
	t.ID = id
	t.Path = l.AudioPath(id)
	info, err := os.Stat(t.Path)
	if err != nil {
		return Track{}, false
	}
	t.Size, t.Added = info.Size(), info.ModTime()
	return t, true
}

func (l *Library) Get(id string) (Track, error) {
	t, ok := l.read(id)
	if !ok {
		return Track{}, fmt.Errorf("%s: %w", id, ErrNotFound)
	}
	return t, nil
}

func sortTracks(tracks []Track) {
	sort.SliceStable(tracks, func(i, j int) bool {
		a, b := strings.ToLower(tracks[i].Artist), strings.ToLower(tracks[j].Artist)
		if a != b {
			return a < b
		}
		return strings.ToLower(tracks[i].Title) < strings.ToLower(tracks[j].Title)
	})
	for i := range tracks {
		tracks[i].N = i + 1
	}
}

// Find matches a list number, then an exact ID, then text in "artist title".
func Find(tracks []Track, query string) []Track {
	query = strings.TrimSpace(query)
	if n, err := strconv.Atoi(query); err == nil && n >= 1 && n <= len(tracks) {
		return []Track{tracks[n-1]}
	}
	for _, t := range tracks {
		if t.ID == query {
			return []Track{t}
		}
	}
	q := strings.ToLower(query)
	var matches []Track
	for _, t := range tracks {
		if strings.Contains(strings.ToLower(t.Artist+" "+t.Title), q) {
			matches = append(matches, t)
		}
	}
	return matches
}

// Match keeps the tracks whose "Artist Title" contains filter, ignoring case. Unlike Find
// it never reads a list number, so typing a digit into a filter does not jump to one song.
func Match(tracks []Track, filter string) []Track {
	q := strings.ToLower(strings.TrimSpace(filter))
	var out []Track
	for _, t := range tracks {
		if strings.Contains(strings.ToLower(t.Artist+" "+t.Title), q) {
			out = append(out, t)
		}
	}
	return out
}

func One(tracks []Track, query string) (Track, error) {
	matches := Find(tracks, query)
	switch len(matches) {
	case 0:
		return Track{}, fmt.Errorf("%q: %w", query, ErrNotFound)
	case 1:
		return matches[0], nil
	default:
		return Track{}, &AmbiguousError{Query: query, Matches: matches}
	}
}

// Delete removes the track's files, its playlist entries and every remembered request that found it.
func (l *Library) Delete(t Track) error {
	for _, p := range append([]string{l.AudioPath(t.ID), l.metaPath(t.ID)}, l.sidecars(t.ID)...) {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("deleting %s: %w", p, err)
		}
	}
	if err := l.removeFromPlaylists(t.ID); err != nil {
		return err
	}
	found, err := l.found()
	if err != nil {
		return err
	}
	changed := false
	for k, v := range found {
		if v == t.ID {
			delete(found, k)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return l.writeFound(found)
}

func (l *Library) Rename(t Track, artist, title string) (Track, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return t, errors.New("a song needs a title")
	}
	t.Artist = strings.TrimSpace(artist)
	t.Title = title
	if err := l.writeMeta(t); err != nil {
		return t, err
	}
	// The saved radio was made for the old name.
	if err := l.forgetRadio(t.ID); err != nil {
		return t, err
	}
	// A corrected title is the usual reason no lyrics were found, so they are looked up again.
	return t, l.forgetLyrics(t.ID)
}

func (l *Library) Add(t Track, audio string) (Track, error) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return t, fmt.Errorf("creating library %s: %w", l.Dir, err)
	}
	if err := moveFile(audio, l.AudioPath(t.ID)); err != nil {
		return t, err
	}
	if err := l.writeMeta(t); err != nil {
		return t, err
	}
	return l.Get(t.ID)
}

func (l *Library) writeMeta(t Track) error {
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return writeAtomic(l.metaPath(t.ID), data)
}

func (l *Library) Remembered(key string) (string, bool) {
	found, err := l.found()
	if err != nil {
		return "", false
	}
	id, ok := found[key]
	return id, ok
}

func (l *Library) Remember(key, id string) error {
	found, err := l.found()
	if err != nil {
		return err
	}
	found[key] = id
	return l.writeFound(found)
}

func (l *Library) found() (map[string]string, error) {
	found := map[string]string{}
	data, err := os.ReadFile(filepath.Join(l.Dir, foundFile))
	if errors.Is(err, os.ErrNotExist) {
		return found, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", foundFile, err)
	}
	// A corrupt map only costs a repeat search, so it starts over rather than blocking.
	if json.Unmarshal(data, &found) != nil {
		return map[string]string{}, nil
	}
	return found, nil
}

func (l *Library) writeFound(found map[string]string) error {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(found)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(l.Dir, foundFile), data)
}

// Import copies the tracks of another library that this one lacks, and the requests
// that found them.
func (l *Library) Import(from *Library) (copied, skipped int, err error) {
	tracks, err := from.Load()
	if err != nil {
		return 0, 0, err
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return 0, 0, err
	}
	for _, t := range tracks {
		if l.Has(t.ID) {
			skipped++
			continue
		}
		if err := copyFile(t.Path, l.AudioPath(t.ID)); err != nil {
			return copied, skipped, err
		}
		if err := l.writeMeta(t); err != nil {
			return copied, skipped, err
		}
		copied++
	}
	theirs, err := from.found()
	if err != nil {
		return copied, skipped, err
	}
	ours, err := l.found()
	if err != nil {
		return copied, skipped, err
	}
	for k, id := range theirs {
		if _, ok := ours[k]; !ok && l.Has(id) {
			ours[k] = id
		}
	}
	return copied, skipped, l.writeFound(ours)
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Rename fails across volumes, such as from the temp directory to another disk.
	if err := copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

// copyFile writes beside dst first, so a half-copied file never looks like a track.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
