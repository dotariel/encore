package lyrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseSortsStampsAndAppliesTheOffset(t *testing.T) {
	lrc := "[ar:Abba]\n[offset:+500]\n[00:12.00][01:30.50]chorus\nno stamp\n[00:05.25] verse\n[00:20.00]"

	got := Parse(lrc)

	want := Lines{{5.75, "verse"}, {12.5, "chorus"}, {20.5, ""}, {91, "chorus"}}
	if len(got) != len(want) {
		t.Fatalf("lines %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAtIsTheLastLineStarted(t *testing.T) {
	lines := Lines{{5, "one"}, {10, "two"}}
	testCases := []struct {
		at   float64
		want string
	}{
		{0, ""},
		{5, "one"},
		{9.9, "one"},
		{60, "two"},
	}

	for _, tc := range testCases {
		if got := lines.At(tc.at); got != tc.want {
			t.Errorf("At(%v) = %q, want %q", tc.at, got, tc.want)
		}
	}
}

func TestCleanStripsYouTubeNoise(t *testing.T) {
	testCases := []struct {
		artist, title, wantArtist, wantTitle string
	}{
		{"Shakira, Burna Boy", "Dai Dai", "Shakira", "Dai Dai"},
		{"Kenny Loggins - Topic", "Danger Zone (From \"Top Gun\" Original Motion Picture)", "Kenny Loggins", "Danger Zone (From \"Top Gun\" Original Motion Picture)"},
		{"Daft Punk", "One More Time (Official Video) [HD]", "Daft Punk", "One More Time"},
		{"The Chemical Brothers & Q-Tip", "Galvanize (Remastered 2009)", "The Chemical Brothers", "Galvanize"},
		{"Calvin Harris x Dua Lipa", "One Kiss ft. Somebody", "Calvin Harris", "One Kiss"},
		{"Mylo", "Drop the Pressure (Live)", "Mylo", "Drop the Pressure (Live)"},
	}

	for _, tc := range testCases {
		artist, title := Clean(tc.artist, tc.title)
		if artist != tc.wantArtist || title != tc.wantTitle {
			t.Errorf("Clean(%q, %q) = %q, %q", tc.artist, tc.title, artist, title)
		}
	}
}

// beforeEach serves canned LRCLIB answers by path and records the requests.
func beforeEach(t *testing.T, answers map[string]string) (*Fetcher, *[]string) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RequestURI())
		if r.Header.Get("User-Agent") != "encore" {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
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
	return &Fetcher{BaseURL: srv.URL, Client: srv.Client()}, &seen
}

func TestFetchFindsSyncedLyricsDirectlyOrBySearch(t *testing.T) {
	testCases := []struct {
		name    string
		answers map[string]string
		lrc     string
		found   bool
		failed  bool
	}{
		{"direct", map[string]string{"/api/get": `{"duration":215,"syncedLyrics":"[00:01.00]hi"}`}, "[00:01.00]hi", true, false},
		{"instrumental", map[string]string{"/api/get": `{"instrumental":true}`}, "", false, false},
		{"search, close enough", map[string]string{"/api/search": `[{"duration":300,"syncedLyrics":"far"},{"duration":212,"syncedLyrics":"near"}]`}, "near", true, false},
		{"search, nothing", map[string]string{"/api/search": `[]`}, "", false, false},
		{"server error", map[string]string{"/api/get": "500"}, "", false, true},
	}

	for _, tc := range testCases {
		f, _ := beforeEach(t, tc.answers)
		lrc, found, err := f.Fetch(context.Background(), "Kenny Loggins - Topic", "Danger Zone (Official Audio)", 215)
		if lrc != tc.lrc || found != tc.found || (err != nil) != tc.failed {
			t.Errorf("%s: lrc %q found %v err %v", tc.name, lrc, found, err)
		}
	}
}

func TestFetchAsksWithCleanNamesAndTheRoundedDuration(t *testing.T) {
	f, seen := beforeEach(t, map[string]string{"/api/get": `{"syncedLyrics":"x"}`})

	f.Fetch(context.Background(), "Shakira, Burna Boy", "Dai Dai (Official Video)", 223.4)

	if len(*seen) != 1 || !strings.Contains((*seen)[0], "artist_name=Shakira&duration=223&track_name=Dai+Dai") {
		t.Errorf("asked %v", *seen)
	}
}

func TestLookupSaysWhetherASongHasWords(t *testing.T) {
	testCases := []struct {
		name    string
		answers map[string]string
		want    string
	}{
		{"instrumental", map[string]string{"/api/get": `{"instrumental":true}`}, "true"},
		{"plain lyrics only", map[string]string{"/api/get": `{"plainLyrics":"la la"}`}, "false"},
		{"synced", map[string]string{"/api/get": `{"syncedLyrics":"[00:01.00]hi"}`}, "false"},
		{"unknown", map[string]string{"/api/search": `[]`}, "unknown"},
	}

	for _, tc := range testCases {
		f, _ := beforeEach(t, tc.answers)
		a, err := f.Lookup(context.Background(), "Tycho", "Awake", 200)
		got := "unknown"
		if a.Instrumental != nil {
			got = map[bool]string{true: "true", false: "false"}[*a.Instrumental]
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: instrumental %s, err %v", tc.name, got, err)
		}
	}
}
