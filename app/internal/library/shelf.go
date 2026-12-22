package library

import (
	"fmt"
	"slices"
	"strings"
)

// Unshelved is the shelf of a song nobody placed and nothing in the library suggests a place for.
const Unshelved = "Not shelved"

const maxShelf = 40

// SetShelf puts t on a shelf, new or in use; an empty name leaves its place to the guess.
func SetShelf(t *Track, name string) error {
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > maxShelf {
		return fmt.Errorf("a shelf's name takes at most %d characters", maxShelf)
	}
	t.Shelf = name
	return nil
}

type shelf struct {
	name  string
	songs []Track
}

// shelve fills in On for every track. Until the person or an agent places a first song the
// library has no shelves, and On stays empty.
func shelve(tracks []Track) {
	var shelves []*shelf
	for i, t := range tracks {
		if t.Shelf == "" {
			continue
		}
		at := slices.IndexFunc(shelves, func(s *shelf) bool { return strings.EqualFold(s.name, t.Shelf) })
		if at < 0 {
			at = len(shelves)
			shelves = append(shelves, &shelf{name: t.Shelf})
		}
		shelves[at].songs = append(shelves[at].songs, t)
		tracks[i].On = shelves[at].name
	}
	if len(shelves) == 0 {
		return
	}
	for i, t := range tracks {
		if t.Shelf == "" {
			tracks[i].On = guessShelf(t, shelves)
		}
	}
}

// guessShelf is the shelf holding a song by the same artist, else the one whose songs share
// the most genres with t on average, so a big shelf doesn't win by its size.
func guessShelf(t Track, shelves []*shelf) string {
	best, most := Unshelved, 0.0
	for _, s := range shelves {
		shared := 0
		for _, other := range s.songs {
			if t.Artist != "" && strings.EqualFold(other.Artist, t.Artist) {
				return s.name
			}
			for _, g := range t.Genres {
				if slices.ContainsFunc(other.Genres, func(o string) bool { return strings.EqualFold(o, g) }) {
					shared++
				}
			}
		}
		if score := float64(shared) / float64(len(s.songs)); score > most {
			best, most = s.name, score
		}
	}
	return best
}

// ByShelf orders tracks as All songs shows them: shelf by shelf from A to Z with the
// unshelved last, each in library order. The server queues All songs in the same order.
func ByShelf(tracks []Track) []Track {
	out := slices.Clone(tracks)
	slices.SortStableFunc(out, func(a, b Track) int {
		if (a.On == Unshelved) != (b.On == Unshelved) {
			if a.On == Unshelved {
				return 1
			}
			return -1
		}
		return strings.Compare(strings.ToLower(a.On), strings.ToLower(b.On))
	})
	return out
}
