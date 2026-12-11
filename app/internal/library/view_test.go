package library

import (
	"strings"
	"testing"
	"time"
)

func viewTracks(now time.Time) []Track {
	yes := true
	return []Track{
		{ID: "a", Artist: "Abba", Title: "Waterloo", Year: 1974, Genres: []string{"Pop"}, Tags: []string{"party"}, Added: now.Add(-90 * 24 * time.Hour)},
		{ID: "b", Artist: "Daft Punk", Title: "Da Funk", Year: 1995, Genres: []string{"house"}, Tags: []string{"deep-work", "not:party"}, Liked: &yes, Added: now.Add(-2 * 24 * time.Hour)},
		{ID: "c", Artist: "daft punk", Title: "One More Time", Year: 2000, Genres: []string{"House"}, Added: now.Add(-24 * time.Hour)},
		{ID: "d", Artist: "Cher", Title: "Believe", Added: now.Add(-40 * 24 * time.Hour)},
	}
}

func viewIDs(tracks []Track) string {
	var out []string
	for _, t := range tracks {
		out = append(out, t.ID)
	}
	return strings.Join(out, ",")
}

func TestEachViewHoldsItsSongsInItsOrder(t *testing.T) {
	now := time.Now()
	stats := map[string]Stat{"a": {Full: 1}, "c": {Full: 5}, "d": {Plays: 3}}
	cases := []struct {
		source, want, name string
	}{
		{"@liked", "b", "Liked"},
		{"@recent", "c,b", "Recently added"},
		{"@top", "c,a", "Most played"},
		{"@artist:Daft Punk", "b,c", "Artist · Daft Punk"},
		{"@genre:house", "b,c", "Genre · house"},
		{"@tag:party", "a", "Tag · party"},
		{"@decade:1990", "b", "1990s"},
	}

	for _, c := range cases {
		v, ok := ParseView(c.source)
		got := viewIDs(v.Songs(viewTracks(now), stats, now))
		if !ok || got != c.want || v.Name() != c.name || v.Source() != c.source {
			t.Errorf("%s: ok %v songs %s name %q source %q, want %s %q", c.source, ok, got, v.Name(), v.Source(), c.want, c.name)
		}
	}
}

func TestOnlyViewSourcesParseAsViews(t *testing.T) {
	for _, source := range []string{"", "Road Trip", "@", "@artist", "@liked:x", "@unknown:x"} {
		if v, ok := ParseView(source); ok {
			t.Errorf("ParseView(%q) = %+v", source, v)
		}
	}
}

func TestGroupsCountSongsPerValueIgnoringCase(t *testing.T) {
	tracks := viewTracks(time.Now())
	cases := []struct {
		kind, want string
	}{
		{Artist, "Abba 1, Cher 1, Daft Punk 2"},
		{Genre, "house 2, Pop 1"},
		{Tag, "deep-work 1, party 1"},
		{Decade, "1970 1, 1990 1, 2000 1"},
	}

	for _, c := range cases {
		var got []string
		for _, g := range Groups(c.kind, tracks) {
			got = append(got, g.Value+" "+string(rune('0'+g.Songs)))
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%s groups %v, want %s", c.kind, got, c.want)
		}
	}
}

func TestPlaylistNamesCantLookLikeViews(t *testing.T) {
	lib := NewLibrary(t.TempDir())

	_, err := lib.CreatePlaylist("@liked")

	if err == nil {
		t.Errorf("created a playlist named @liked")
	}
}
