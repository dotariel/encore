package library

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// A View is a way to see the library besides a playlist: liked songs, recently added, most
// played, or every song on one shelf, by one artist, in one genre, with one tag or from one
// decade. As a queue's source it's written with viewPrefix ("@liked", "@artist:Daft Punk"), which
// playlist names may not start with.
type View struct {
	Kind, Value string
}

const viewPrefix = "@"

// The kinds of view. Liked, Recent and Top stand alone; the rest hold a value, one per group.
const (
	Liked  = "liked"
	Recent = "recent"
	Top    = "top"
	Shelf  = "shelf"
	Artist = "artist"
	Genre  = "genre"
	Tag    = "tag"
	Decade = "decade"
)

// GroupKinds are the kinds browsed as a list of groups, in the order they're offered.
var GroupKinds = []string{Shelf, Artist, Genre, Tag, Decade}

// RecentDays bounds Recent; TopCount bounds Top.
const (
	RecentDays = 30
	TopCount   = 50
)

// ParseView reads a queue source as a view; ok is false for a playlist name or "".
func ParseView(source string) (View, bool) {
	rest, found := strings.CutPrefix(source, viewPrefix)
	if !found {
		return View{}, false
	}
	kind, value, _ := strings.Cut(rest, ":")
	v := View{Kind: kind, Value: value}
	switch kind {
	case Liked, Recent, Top:
		return v, value == ""
	case Shelf, Artist, Genre, Tag, Decade:
		return v, value != ""
	}
	return View{}, false
}

// Source is the view written as a queue source.
func (v View) Source() string {
	if v.Value == "" {
		return viewPrefix + v.Kind
	}
	return viewPrefix + v.Kind + ":" + v.Value
}

// Name is how the view is shown: "Liked", "Artist · Daft Punk", "1980s".
func (v View) Name() string {
	switch v.Kind {
	case Liked:
		return "Liked"
	case Recent:
		return "Recently added"
	case Top:
		return "Most played"
	case Decade:
		return v.Value + "s"
	}
	return KindName(v.Kind) + " · " + v.Value
}

// KindName is a group kind's singular name: "Artist".
func KindName(kind string) string {
	return map[string]string{Shelf: "Shelf", Artist: "Artist", Genre: "Genre", Tag: "Tag", Decade: "Decade"}[kind]
}

// Songs are the view's songs: liked and grouped views in library order, recently added
// newest first, most played by full listens.
func (v View) Songs(tracks []Track, stats map[string]Stat, now time.Time) []Track {
	var out []Track
	for _, t := range tracks {
		if v.has(t, stats[t.ID], now) {
			out = append(out, t)
		}
	}
	switch v.Kind {
	case Recent:
		slices.SortStableFunc(out, func(a, b Track) int { return b.Added.Compare(a.Added) })
	case Top:
		slices.SortStableFunc(out, func(a, b Track) int { return stats[b.ID].Full - stats[a.ID].Full })
		out = out[:min(len(out), TopCount)]
	}
	return out
}

func (v View) has(t Track, s Stat, now time.Time) bool {
	switch v.Kind {
	case Liked:
		return t.Liked != nil && *t.Liked
	case Recent:
		return now.Sub(t.Added) < RecentDays*24*time.Hour
	case Top:
		return s.Full > 0
	}
	return slices.ContainsFunc(groupsOf(v.Kind, t), func(g string) bool { return strings.EqualFold(g, v.Value) })
}

// groupsOf are the groups a song belongs to for a kind: its shelf, artist, genres, tags (not
// the not: ones, which say where it doesn't belong) or decade.
func groupsOf(kind string, t Track) []string {
	switch kind {
	case Shelf:
		if t.On != "" {
			return []string{t.On}
		}
	case Artist:
		if t.Artist != "" {
			return []string{t.Artist}
		}
	case Genre:
		return t.Genres
	case Tag:
		var tags []string
		for _, tag := range t.Tags {
			if !strings.HasPrefix(tag, "not:") {
				tags = append(tags, tag)
			}
		}
		return tags
	case Decade:
		if t.Year > 0 {
			return []string{strconv.Itoa(t.Year / 10 * 10)}
		}
	}
	return nil
}

// Group is one value of a kind and how many songs it holds.
type Group struct {
	Value string
	Songs int
}

// Groups lists a kind's groups A to Z ignoring case, which puts decades in time order.
func Groups(kind string, tracks []Track) []Group {
	counts := map[string]int{}
	names := map[string]string{}
	for _, t := range tracks {
		for _, g := range groupsOf(kind, t) {
			key := strings.ToLower(g)
			counts[key]++
			if _, ok := names[key]; !ok {
				names[key] = g
			}
		}
	}
	groups := make([]Group, 0, len(counts))
	for key, n := range counts {
		groups = append(groups, Group{Value: names[key], Songs: n})
	}
	slices.SortFunc(groups, func(a, b Group) int { return strings.Compare(strings.ToLower(a.Value), strings.ToLower(b.Value)) })
	return groups
}
