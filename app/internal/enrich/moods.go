package enrich

import (
	"slices"
	"strings"
)

// maxEach caps how many genres and moods a song keeps.
const maxEach = 8

// moodWords are tags that describe how a song feels rather than what kind of music it is.
var moodWords = map[string]bool{
	"aggressive": true, "angry": true, "atmospheric": true, "calm": true, "chill": true, "chillout": true,
	"cheerful": true, "dark": true, "dreamy": true, "emotional": true, "energetic": true, "epic": true,
	"euphoric": true, "fun": true, "happy": true, "hypnotic": true, "intense": true, "melancholic": true,
	"melancholy": true, "mellow": true, "nostalgic": true, "peaceful": true, "party": true, "relaxing": true,
	"romantic": true, "sad": true, "sensual": true, "sexy": true, "upbeat": true, "uplifting": true,
	"groovy": true, "haunting": true, "playful": true, "soothing": true, "triumphant": true, "moody": true,
}

// noise are tags that say nothing about the music.
var noise = map[string]bool{
	"seen live": true, "favorites": true, "favourite": true, "favorite": true, "my favorite": true,
	"spotify": true, "youtube": true, "albums i own": true, "under 2000 listeners": true, "music": true,
}

// Split sorts tags into genres and moods, lowercased and deduplicated, keeping the order
// they came in (most used first) and at most maxEach of each.
func Split(tags []string) (genres, moods []string) {
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		switch {
		case t == "" || noise[t] || len(t) > 40:
		case moodWords[t]:
			if !slices.Contains(moods, t) && len(moods) < maxEach {
				moods = append(moods, t)
			}
		default:
			if !slices.Contains(genres, t) && len(genres) < maxEach {
				genres = append(genres, t)
			}
		}
	}
	return genres, moods
}

// merge appends add to have without repeats, up to maxEach.
func merge(have, add []string) []string {
	out := slices.Clone(have)
	for _, a := range add {
		if !slices.Contains(out, a) && len(out) < maxEach {
			out = append(out, a)
		}
	}
	return out
}
