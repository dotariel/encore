package enrich

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"encore/internal/library"
)

// beforeEachSimilar serves canned MusicBrainz and ListenBrainz answers by path and checks
// every request's User-Agent; the finder waits no time between requests.
func beforeEachSimilar(t *testing.T, answers map[string]string) *Finder {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != "encore/test (me@example.com)" {
			t.Errorf("user agent %q", ua)
		}
		body, ok := answers[r.URL.Path]
		switch {
		case !ok:
			http.NotFound(w, r)
		case body == "500":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Write([]byte(body))
		}
	}))
	t.Cleanup(srv.Close)
	f := NewFinder(Options{Version: "test", Contact: "me@example.com", MusicBrainzURL: srv.URL, ListenBrainzURL: srv.URL, HTTP: srv.Client()})
	f.mb.c.gap = 0
	return f
}

const (
	kiasmosSearch = `{"artists":[{"id":"kiasmos","score":100}]}`
	kiasmosRadio  = `{
 "kiasmos":[{"recording_mbid":"looped","total_listen_count":500},{"recording_mbid":"blurred","total_listen_count":300},{"recording_mbid":"swayed","total_listen_count":10}],
 "rival":[{"recording_mbid":"persona-again","total_listen_count":90},{"recording_mbid":"persona","total_listen_count":100}],
 "hopkins":[{"recording_mbid":"open-eye","total_listen_count":5}],
 "others":[{"recording_mbid":"ghost","total_listen_count":50},{"recording_mbid":"echo","total_listen_count":80},{"recording_mbid":"saman","total_listen_count":1}]}`
	kiasmosMetadata = `{
 "looped":{"artist":{"name":"Kiasmos"},"recording":{"name":"Looped"},"release":{"year":2014}},
 "blurred":{"artist":{"name":"Kiasmos"},"recording":{"name":"Blurred","length":312000},"release":{"year":2014},
  "tag":{"recording":[{"tag":"Ambient","count":3}],"release_group":[{"tag":"electronic","count":1}]}},
 "swayed":{"artist":{"name":"Kiasmos"},"recording":{"name":"Swayed"}},
 "persona":{"artist":{"name":"Rival Consoles"},"recording":{"name":"Persona","first_release_date":"2015-04-20",
  "url_rels":[{"type":"streaming","url":"https://tidal.com/track/1"},{"type":"free streaming","url":"https://rivalconsoles.bandcamp.com/track/persona"}]},
  "tag":{"artist":[{"tag":"idm","count":5},{"tag":"ambient","count":2}]}},
 "persona-again":{"artist":{"name":"Rival Consoles"},"recording":{"name":"Persona"}},
 "open-eye":{"artist":{"name":"Jon Hopkins"},"recording":{"name":"Open Eye Signal"},"release":{"year":2013}},
 "ghost":{"artist":{"name":"Nobody"},"recording":{"name":"Ghost",
  "url_rels":[{"type":"purchase for download","url":"https://example.com/ghost"},{"type":"streaming","url":"https://nobody.bandcamp.com/track/ghost"}]}},
 "echo":{"artist":{"name":"Somebody"},"recording":{"name":"Echo"}},
 "saman":{"artist":{"name":"Ólafur Arnalds"},"recording":{"name":"Saman"},
  "tag":{"recording":[{"tag":"calm","count":2},{"tag":"electronic","count":2},{"tag":"ambient","count":2}]}}}`
)

var (
	seedSong = library.Track{ID: "seed", Artist: "Kiasmos", Title: "Looped (Official Video)", Year: 2014,
		Genres: []string{"ambient", "electronic"}, Moods: []string{"calm"},
		Analysis: &library.Features{BPM: 120, Energy: 0.5, Brightness: 0.4, Mode: "minor"}}
	similarLibrary = []library.Track{
		seedSong,
		{ID: "recovery", Artist: "Rival Consoles", Title: "Recovery", Analysis: &library.Features{BPM: 118, Energy: 0.5, Brightness: 0.45, Mode: "minor"}},
		{ID: "jh", Artist: "Jon Hopkins", Title: "Open Eye Signal"},
	}
)

func TestSimilarRanksByGenresSoundAndYearWithListensBreakingTies(t *testing.T) {
	f := beforeEachSimilar(t, map[string]string{
		"/ws/2/artist":               kiasmosSearch,
		"/1/lb-radio/artist/kiasmos": kiasmosRadio,
		"/1/metadata/recording/":     kiasmosMetadata,
	})

	found, err := f.Similar(context.Background(), seedSong, similarLibrary, 0)

	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range found {
		got = append(got, c.Name()+" | "+c.Reason+" | "+c.Fetch+" | "+c.LibraryID)
	}
	want := []string{
		"Rival Consoles - Persona | shares ambient; artist in library, sounds close; same era (2015) | https://rivalconsoles.bandcamp.com/track/persona | ",
		"Kiasmos - Blurred | shares ambient, electronic; same era (2014) | Kiasmos - Blurred | ",
		"Ólafur Arnalds - Saman | shares ambient, electronic | Ólafur Arnalds - Saman | ",
		"Jon Hopkins - Open Eye Signal | artist in library; same era (2013) | Jon Hopkins - Open Eye Signal | jh",
		"Somebody - Echo | similar artist to Kiasmos | Somebody - Echo | ",
		"Nobody - Ghost | similar artist to Kiasmos | Nobody - Ghost | ",
		"Kiasmos - Swayed | more by Kiasmos | Kiasmos - Swayed | ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSimilarStopsAtTheLimit(t *testing.T) {
	f := beforeEachSimilar(t, map[string]string{
		"/ws/2/artist":               kiasmosSearch,
		"/1/lb-radio/artist/kiasmos": kiasmosRadio,
		"/1/metadata/recording/":     kiasmosMetadata,
	})

	found, err := f.Similar(context.Background(), seedSong, similarLibrary, 2)

	if err != nil || len(found) != 2 || found[0].Title != "Persona" {
		t.Errorf("err %v found %+v", err, found)
	}
}

func TestSimilarFailsWithAClearMessage(t *testing.T) {
	testCases := []struct {
		seed    library.Track
		answers map[string]string
		want    string
	}{
		{library.Track{Title: "Untitled"}, map[string]string{}, "Untitled has no artist to look up"},
		{seedSong, map[string]string{"/ws/2/artist": `{"artists":[{"id":"kiasmo","score":60}]}`}, `MusicBrainz doesn't know the artist "Kiasmos"`},
		{seedSong, map[string]string{"/ws/2/artist": "500"}, "musicbrainz artist search answered 500"},
		{seedSong, map[string]string{"/ws/2/artist": kiasmosSearch, "/1/lb-radio/artist/kiasmos": `{}`}, "ListenBrainz has no songs like Kiasmos - Looped (Official Video)"},
		{seedSong, map[string]string{"/ws/2/artist": kiasmosSearch, "/1/lb-radio/artist/kiasmos": `{"kiasmos":[{"recording_mbid":"looped"}]}`,
			"/1/metadata/recording/": kiasmosMetadata}, "ListenBrainz has no songs like"},
		{seedSong, map[string]string{"/ws/2/artist": kiasmosSearch, "/1/lb-radio/artist/kiasmos": "500"}, "listenbrainz radio answered 500"},
		{seedSong, map[string]string{"/ws/2/artist": kiasmosSearch, "/1/lb-radio/artist/kiasmos": kiasmosRadio,
			"/1/metadata/recording/": `{"looped":`}, "listenbrainz metadata: reading"},
	}

	for _, tc := range testCases {
		f := beforeEachSimilar(t, tc.answers)
		found, err := f.Similar(context.Background(), tc.seed, similarLibrary, 0)
		if err == nil || !strings.Contains(err.Error(), tc.want) || found != nil {
			t.Errorf("answers %v: err %v found %v, want %q", tc.answers, err, found, tc.want)
		}
	}
}
