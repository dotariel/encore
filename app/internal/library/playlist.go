package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const playlistDir = "playlists"

var (
	ErrPlaylistExists   = errors.New("a playlist by that name exists")
	ErrPlaylistNotFound = errors.New("no playlist by that name")
)

type Playlist struct {
	Name string   `json:"name"`
	IDs  []string `json:"ids"`

	file string
}

func (l *Library) playlistsDir() string { return filepath.Join(l.Dir, playlistDir) }

func (l *Library) Playlists() ([]Playlist, error) {
	entries, err := os.ReadDir(l.playlistsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading playlists: %w", err)
	}
	var playlists []Playlist
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(l.playlistsDir(), e.Name()))
		if err != nil {
			continue
		}
		var p Playlist
		if json.Unmarshal(data, &p) != nil || p.Name == "" {
			continue
		}
		p.file = e.Name()
		playlists = append(playlists, p)
	}
	sort.Slice(playlists, func(i, j int) bool {
		return strings.ToLower(playlists[i].Name) < strings.ToLower(playlists[j].Name)
	})
	return playlists, nil
}

func (l *Library) Playlist(name string) (Playlist, error) {
	playlists, err := l.Playlists()
	if err != nil {
		return Playlist{}, err
	}
	for _, p := range playlists {
		if strings.EqualFold(p.Name, strings.TrimSpace(name)) {
			return p, nil
		}
	}
	return Playlist{}, fmt.Errorf("%q: %w", name, ErrPlaylistNotFound)
}

func (l *Library) CreatePlaylist(name string) (Playlist, error) {
	name = strings.TrimSpace(name)
	if err := checkPlaylistName(name); err != nil {
		return Playlist{}, err
	}
	if _, err := l.Playlist(name); err == nil {
		return Playlist{}, fmt.Errorf("%q: %w", name, ErrPlaylistExists)
	}
	if err := os.MkdirAll(l.playlistsDir(), 0o755); err != nil {
		return Playlist{}, err
	}
	p := Playlist{Name: name, IDs: []string{}, file: l.freeFile(slug(name))}
	return p, l.SavePlaylist(p)
}

// freeFile avoids a clash between names that differ only in punctuation, such as "Rock!" and "Rock?".
func (l *Library) freeFile(base string) string {
	name := base + ".json"
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(l.playlistsDir(), name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
		name = base + "-" + strconv.Itoa(n) + ".json"
	}
}

func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimSuffix(b.String(), "-")
	if s == "" {
		return "playlist"
	}
	return s
}

func (l *Library) SavePlaylist(p Playlist) error {
	if p.file == "" {
		return fmt.Errorf("%q was not loaded from the library", p.Name)
	}
	if p.IDs == nil {
		p.IDs = []string{}
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(l.playlistsDir(), p.file), data)
}

func (l *Library) DeletePlaylist(p Playlist) error {
	err := os.Remove(filepath.Join(l.playlistsDir(), p.file))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (l *Library) RenamePlaylist(p Playlist, name string) (Playlist, error) {
	name = strings.TrimSpace(name)
	if err := checkPlaylistName(name); err != nil {
		return p, err
	}
	if other, err := l.Playlist(name); err == nil && other.file != p.file {
		return p, fmt.Errorf("%q: %w", name, ErrPlaylistExists)
	}
	p.Name = name
	return p, l.SavePlaylist(p)
}

// AddToPlaylist reports false when the song is already in it.
func (l *Library) AddToPlaylist(p Playlist, id string) (Playlist, bool, error) {
	if indexOf(p.IDs, id) >= 0 {
		return p, false, nil
	}
	p.IDs = append(append([]string{}, p.IDs...), id)
	return p, true, l.SavePlaylist(p)
}

func (l *Library) RemoveFromPlaylist(p Playlist, id string) (Playlist, error) {
	ids := make([]string, 0, len(p.IDs))
	for _, existing := range p.IDs {
		if existing != id {
			ids = append(ids, existing)
		}
	}
	p.IDs = ids
	return p, l.SavePlaylist(p)
}

// MoveInPlaylist moves a song by delta places, stopping at either end.
func (l *Library) MoveInPlaylist(p Playlist, id string, delta int) (Playlist, error) {
	from := indexOf(p.IDs, id)
	if from < 0 {
		return p, fmt.Errorf("%s: %w", id, ErrNotFound)
	}
	to := min(max(from+delta, 0), len(p.IDs)-1)
	ids := append([]string{}, p.IDs...)
	moved := ids[from]
	ids = append(ids[:from], ids[from+1:]...)
	ids = append(ids[:to], append([]string{moved}, ids[to:]...)...)
	p.IDs = ids
	return p, l.SavePlaylist(p)
}

// Songs returns the playlist's songs in its order, numbered by position. Songs no
// longer in the library are skipped.
func (p Playlist) Songs(tracks []Track) []Track {
	byID := make(map[string]Track, len(tracks))
	for _, t := range tracks {
		byID[t.ID] = t
	}
	songs := make([]Track, 0, len(p.IDs))
	for _, id := range p.IDs {
		if t, ok := byID[id]; ok {
			t.N = len(songs) + 1
			songs = append(songs, t)
		}
	}
	return songs
}

func (l *Library) removeFromPlaylists(id string) error {
	playlists, err := l.Playlists()
	if err != nil {
		return err
	}
	for _, p := range playlists {
		if indexOf(p.IDs, id) >= 0 {
			if _, err := l.RemoveFromPlaylist(p, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func indexOf(ids []string, id string) int {
	for i, existing := range ids {
		if existing == id {
			return i
		}
	}
	return -1
}

// Same reports whether two values are the same playlist, even after a rename.
func (p Playlist) Same(other Playlist) bool { return p.file == other.file }

func (p Playlist) Has(id string) bool { return indexOf(p.IDs, id) >= 0 }

// checkPlaylistName keeps names that a source could mistake for a view.
func checkPlaylistName(name string) error {
	switch {
	case name == "":
		return errors.New("a playlist needs a name")
	case strings.HasPrefix(name, viewPrefix):
		return fmt.Errorf("a playlist name can't start with %s", viewPrefix)
	}
	return nil
}
