package library

import (
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"time"
)

// DefaultLimit is how many songs a filter returns when no limit is given.
const DefaultLimit = 50

// Query narrows the library by what songs sound like, what they are, what they are for and
// how the person has reacted to them. Every field is optional; they combine with AND.
type Query struct {
	Text                   string
	Tags, AnyTags, NotTags []string
	Genres, Moods          []string
	Instrumental           *bool
	BPMMin, BPMMax         *float64
	EnergyMin, EnergyMax   *float64
	BrightnessMin          *float64
	BrightnessMax          *float64
	LRAMax                 *float64
	Mode, Key              string
	YearMin, YearMax       int
	// Liked true keeps liked songs, false disliked ones; nil keeps all but disliked songs.
	Liked               *bool
	SkippedWithinDays   int
	PlayedWithinDays    int
	NotPlayedWithinDays int
	Sort                string
	Limit               int
	Now                 time.Time
}

// SortOrders are the sorts a query takes.
var SortOrders = []string{"name", "plays", "last_played", "energy", "bpm", "random"}

// minBPMConfidence is how sure the tempo must be for a tempo range to use it.
const minBPMConfidence = 0.3

// Filter returns the songs matching q, sorted and limited.
func Filter(tracks []Track, stats map[string]Stat, q Query) []Track {
	if q.Now.IsZero() {
		q.Now = time.Now()
	}
	var out []Track
	for _, t := range tracks {
		if q.matches(t, stats[t.ID]) {
			out = append(out, t)
		}
	}
	sortBy(out, stats, q.Sort)
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	return out[:min(limit, len(out))]
}

func (q Query) matches(t Track, s Stat) bool {
	if q.Text != "" && len(Match([]Track{t}, q.Text)) == 0 {
		return false
	}
	for _, tag := range q.Tags {
		if !t.HasTag(tag) {
			return false
		}
	}
	if len(q.AnyTags) > 0 && !slices.ContainsFunc(q.AnyTags, t.HasTag) {
		return false
	}
	if slices.ContainsFunc(q.NotTags, t.HasTag) {
		return false
	}
	// Asking for an activity leaves out songs the person keeps away from it.
	if slices.ContainsFunc(q.Tags, t.Avoids) || slices.ContainsFunc(q.AnyTags, t.Avoids) {
		return false
	}
	if !anyOf(t.Genres, q.Genres) || !anyOf(t.Moods, q.Moods) {
		return false
	}
	if q.Instrumental != nil {
		if v, ok := t.IsInstrumental(); !ok || v != *q.Instrumental {
			return false
		}
	}
	f := t.Analysis
	if q.BPMMin != nil || q.BPMMax != nil {
		if f == nil || f.BPM == 0 || f.BPMConfidence < minBPMConfidence || !within(float64(f.BPM), q.BPMMin, q.BPMMax) {
			return false
		}
	}
	if q.EnergyMin != nil || q.EnergyMax != nil || q.BrightnessMin != nil || q.BrightnessMax != nil || q.LRAMax != nil {
		if f == nil || f.V == 0 || !within(f.Energy, q.EnergyMin, q.EnergyMax) ||
			!within(f.Brightness, q.BrightnessMin, q.BrightnessMax) || !within(f.LRA, nil, q.LRAMax) {
			return false
		}
	}
	if q.Mode != "" && (f == nil || !strings.EqualFold(f.Mode, q.Mode)) {
		return false
	}
	if q.Key != "" && (f == nil || !strings.EqualFold(f.Key, q.Key)) {
		return false
	}
	if (q.YearMin > 0 || q.YearMax > 0) && (t.Year == 0 || (q.YearMin > 0 && t.Year < q.YearMin) || (q.YearMax > 0 && t.Year > q.YearMax)) {
		return false
	}
	switch {
	case q.Liked == nil:
		if t.Liked != nil && !*t.Liked {
			return false
		}
	case t.Liked == nil || *t.Liked != *q.Liked:
		return false
	}
	days := func(n int) time.Time { return q.Now.Add(-time.Duration(n) * 24 * time.Hour) }
	if q.SkippedWithinDays > 0 && s.LastSkipped != nil && s.LastSkipped.After(days(q.SkippedWithinDays)) {
		return false
	}
	if q.PlayedWithinDays > 0 && (s.LastPlayed == nil || s.LastPlayed.Before(days(q.PlayedWithinDays))) {
		return false
	}
	if q.NotPlayedWithinDays > 0 && s.LastPlayed != nil && s.LastPlayed.After(days(q.NotPlayedWithinDays)) {
		return false
	}
	return true
}

func anyOf(have, want []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, w := range want {
		for _, h := range have {
			if strings.EqualFold(h, strings.TrimSpace(w)) {
				return true
			}
		}
	}
	return false
}

func within(v float64, lo, hi *float64) bool {
	return (lo == nil || v >= *lo) && (hi == nil || v <= *hi)
}

func sortBy(tracks []Track, stats map[string]Stat, order string) {
	feature := func(t Track, pick func(*Features) float64) float64 {
		if t.Analysis == nil {
			return -1
		}
		return pick(t.Analysis)
	}
	switch order {
	case "plays":
		sort.SliceStable(tracks, func(i, j int) bool { return stats[tracks[i].ID].Plays > stats[tracks[j].ID].Plays })
	case "last_played":
		last := func(t Track) time.Time {
			if p := stats[t.ID].LastPlayed; p != nil {
				return *p
			}
			return time.Time{}
		}
		sort.SliceStable(tracks, func(i, j int) bool { return last(tracks[i]).After(last(tracks[j])) })
	case "energy":
		sort.SliceStable(tracks, func(i, j int) bool {
			return feature(tracks[i], func(f *Features) float64 { return f.Energy }) > feature(tracks[j], func(f *Features) float64 { return f.Energy })
		})
	case "bpm":
		sort.SliceStable(tracks, func(i, j int) bool {
			return feature(tracks[i], func(f *Features) float64 { return float64(f.BPM) }) < feature(tracks[j], func(f *Features) float64 { return float64(f.BPM) })
		})
	case "random":
		rand.Shuffle(len(tracks), func(i, j int) { tracks[i], tracks[j] = tracks[j], tracks[i] })
	}
}
