package enrich

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"encore/internal/library"
	"encore/internal/lyrics"
)

type fakeLyrics struct {
	LookupFunc func(artist, title string) (lyrics.Answer, error)
}

func (f fakeLyrics) Lookup(_ context.Context, artist, title string, _ float64) (lyrics.Answer, error) {
	if f.LookupFunc == nil {
		return lyrics.Answer{}, nil
	}
	return f.LookupFunc(artist, title)
}

// beforeEach serves canned MusicBrainz and Last.fm answers by path and checks every request's
// User-Agent; the enricher waits no time between requests.
func beforeEach(t *testing.T, answers map[string]string, lastfmKey string) (*Enricher, *atomic.Int32) {
	var busy atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != "encore/test (me@example.com)" {
			t.Errorf("user agent %q", ua)
		}
		if answers[r.URL.Path] == "503 once" && busy.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		body, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if body == "503 once" {
			body = `{"recordings":[]}`
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	e := New(Options{Version: "test", Contact: "me@example.com", LastfmKey: lastfmKey,
		MusicBrainzURL: srv.URL, LastfmURL: srv.URL, HTTP: srv.Client(), Lyrics: fakeLyrics{}})
	e.mb.c.gap = 0
	if e.lastfm != nil {
		e.lastfm.c.gap = 0
	}
	e.now = func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) }
	return e, &busy
}

const jumpSearch = `{"recordings":[
 {"id":"far","score":100,"length":400000,"first-release-date":"1980"},
 {"id":"remaster","score":100,"length":242000,"first-release-date":"2015-03-01","releases":[{"title":"Best Of"}]},
 {"id":"mix","score":100,"length":242000,"first-release-date":"1979","disambiguation":"early demo"},
 {"id":"jump","score":98,"length":241000,"first-release-date":"1984-01-09","releases":[{"title":"1984"}],
  "artist-credit":[{"artist":{"id":"vh"}}]}]}`

func TestLookupTakesTheCloseMatchAndSortsGenresFromMoods(t *testing.T) {
	e, _ := beforeEach(t, map[string]string{
		"/ws/2/recording":      jumpSearch,
		"/ws/2/recording/jump": `{"id":"jump","genres":[{"name":"Hard Rock","count":5}],"tags":[{"name":"energetic","count":3}],"artist-credit":[{"artist":{"id":"vh"}}]}`,
		"/ws/2/artist/vh":      `{"genres":[{"name":"rock","count":9}],"tags":[{"name":"seen live","count":20}]}`,
		"/2.0/":                `{"toptags":{"tag":[{"name":"80s","count":100},{"name":"Uplifting","count":40},{"name":"rare","count":2}]}}`,
	}, "key")

	ch, err := e.Lookup(context.Background(), library.Track{Artist: "Van Halen", Title: "Jump (2015 Remaster)", Duration: 242})

	if err != nil || ch.Year != 1984 || ch.Album != "1984" || ch.Day != "2026-12-10" {
		t.Errorf("err %v change %+v", err, ch)
	}
	if strings.Join(ch.Genres, ",") != "80s,hard rock,rock" || strings.Join(ch.Moods, ",") != "uplifting,energetic" {
		t.Errorf("genres %v moods %v", ch.Genres, ch.Moods)
	}
}

func TestLookupRetriesABusyMusicBrainzOnce(t *testing.T) {
	e, busy := beforeEach(t, map[string]string{"/ws/2/recording": "503 once"}, "")

	_, err := e.Lookup(context.Background(), library.Track{Artist: "A", Title: "B"})

	if err != nil || busy.Load() != 3 {
		t.Errorf("err %v, requests %d, want the strict search, its retry after the 503, then the plain search", err, busy.Load())
	}
}

func TestLookupFailsOnlyWhenNothingAnswers(t *testing.T) {
	e, _ := beforeEach(t, map[string]string{"/ws/2/recording": `{"recordings":[]}`}, "")
	e.lyrics = fakeLyrics{LookupFunc: func(string, string) (lyrics.Answer, error) { return lyrics.Answer{}, errors.New("offline") }}
	someAnswered, err := e.Lookup(context.Background(), library.Track{Artist: "A", Title: "B"})
	down, _ := beforeEach(t, map[string]string{}, "")
	down.mb.base = "http://127.0.0.1:1"
	down.lyrics = e.lyrics
	_, downErr := down.Lookup(context.Background(), library.Track{Artist: "A", Title: "B"})

	if err != nil || someAnswered.Day == "" || downErr == nil {
		t.Errorf("partial err %v; all down err %v", err, downErr)
	}
}

func TestApplyFillsGapsAndKeepsWhatTheSongSays(t *testing.T) {
	instrumental := true
	tr := library.Track{Year: 1999, Genres: []string{"house"}}
	Change{Year: 1984, Album: "1984", Genres: []string{"rock", "house"}, Moods: []string{"chill"}, Instrumental: &instrumental, Day: "2026-12-10"}.Apply(&tr)

	if tr.Year != 1999 || tr.Album != "1984" || strings.Join(tr.Genres, ",") != "house,rock" || !*tr.Analysis.Instrumental || tr.Enriched != "2026-12-10" {
		t.Errorf("track %+v", tr)
	}
}

func TestDueAfterNinetyDays(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	testCases := []struct {
		enriched string
		want     bool
	}{
		{"", true},
		{"2026-12-01", false},
		{"2026-08-01", true},
	}

	for _, tc := range testCases {
		if got := Due(library.Track{Enriched: tc.enriched}, now); got != tc.want {
			t.Errorf("Due(%q) = %v", tc.enriched, got)
		}
	}
}

func TestSplitDropsNoiseAndCaps(t *testing.T) {
	genres, moods := Split([]string{"Seen Live", "Chill", "chill", "electronic", "a b c d e f g h i j k l m n o p q r s t u v w x y z ab"})

	if strings.Join(genres, ",") != "electronic" || strings.Join(moods, ",") != "chill" {
		t.Errorf("genres %v moods %v", genres, moods)
	}
}

func TestASongWithNoClearRecordingGetsItsArtistsGenres(t *testing.T) {
	e, _ := beforeEach(t, map[string]string{
		"/ws/2/recording":    `{"recordings":[{"id":"x","score":100,"length":356000,"disambiguation":"2002 5.1 mix"}]}`,
		"/ws/2/artist":       `{"artists":[{"id":"queen","score":100}]}`,
		"/ws/2/artist/queen": `{"genres":[{"name":"rock","count":12},{"name":"glam rock","count":8}]}`,
	}, "")

	ch, err := e.Lookup(context.Background(), library.Track{Artist: "Queen", Title: "Bohemian Rhapsody", Duration: 355})

	if err != nil || ch.Year != 0 || strings.Join(ch.Genres, ",") != "rock,glam rock" {
		t.Errorf("err %v change %+v", err, ch)
	}
}
