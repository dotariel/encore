package fetch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"encore/internal/analysis"
	"encore/internal/library"
)

type call struct {
	name string
	args []string
}

// fakeYtdlp answers each yt-dlp target from results; a target without a result fails.
type fakeYtdlp struct {
	results map[string]string
	ext     string
	calls   []call
}

func (f *fakeYtdlp) run(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
	f.calls = append(f.calls, call{name, args})
	if name == "ffmpeg" {
		dst := args[len(args)-1]
		return nil, nil, os.WriteFile(dst, []byte("converted"), 0o644)
	}
	target := args[len(args)-1]
	printed, ok := f.results[target]
	if !ok {
		return nil, []byte("WARNING: x\nERROR: [youtube] Video unavailable\n"), errors.New("exit status 1")
	}
	out := ""
	for i, a := range args {
		if a == "-o" {
			out = args[i+1]
		}
	}
	id := strings.SplitN(strings.TrimPrefix(printed, `{"id":"`), `"`, 2)[0]
	path := strings.Replace(strings.Replace(out, "%(id)s", id, 1), "%(ext)s", f.ext, 1)
	if err := os.WriteFile(path, []byte("audio"), 0o644); err != nil {
		return nil, nil, err
	}
	return []byte(printed + "\n"), nil, nil
}

func (f *fakeYtdlp) targets() []string {
	var targets []string
	for _, c := range f.calls {
		if c.name == "yt-dlp" {
			targets = append(targets, c.args[len(c.args)-1])
		}
	}
	return targets
}

func beforeEach(t *testing.T, results map[string]string) (*Fetcher, *fakeYtdlp, func()) {
	fake := &fakeYtdlp{results: results, ext: "m4a"}
	origRun, origLook, origGet := runCommand, lookPath, httpGet
	runCommand = fake.run
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	httpGet = func(context.Context, string) (string, error) { return "", errors.New("no network in tests") }
	restore := func() { runCommand, lookPath, httpGet = origRun, origLook, origGet }
	f := NewFetcher(library.NewLibrary(t.TempDir()))
	f.Analyze = func(context.Context, string) (analysis.Result, error) {
		return analysis.Result{Gain: -1.5, Outline: []byte{7}}, nil
	}
	return f, fake, restore
}

const dangerZone = `{"id":"CG2Kyq8llOw","title":"Danger Zone (Official)","track":"Danger Zone","artist":null,"uploader":"Kenny Loggins - Topic","duration":215}`

func musicSearch(words string) string {
	return "https://music.youtube.com/search?q=" + strings.ReplaceAll(words, " ", "+") + "#songs"
}

func TestWordsSearchYoutubeMusicAndSaveTheSong(t *testing.T) {
	f, fake, restore := beforeEach(t, map[string]string{musicSearch("Danger Zone"): dangerZone})
	defer restore()

	track, err := f.Fetch(context.Background(), "Danger  Zone")

	if err != nil {
		t.Fatal(err)
	}
	if track.ID != "CG2Kyq8llOw" || track.Title != "Danger Zone" || track.Artist != "Kenny Loggins" || track.Duration != 215 {
		t.Errorf("track = %+v", track)
	}
	if !f.Library.Has("CG2Kyq8llOw") {
		t.Error("song not saved in the library")
	}
	if id, _ := f.Library.Remembered("danger zone"); id != "CG2Kyq8llOw" {
		t.Errorf("remembered %q, want the song", id)
	}
	if got := fake.targets(); len(got) != 1 {
		t.Errorf("yt-dlp targets = %v, want one", got)
	}
}

func TestSearchFallsBackToYoutubeWhenMusicFindsNothing(t *testing.T) {
	f, fake, restore := beforeEach(t, map[string]string{"ytsearch1:dan lebatard show": dangerZone})
	defer restore()

	_, err := f.Fetch(context.Background(), "dan lebatard show")

	if err != nil {
		t.Fatal(err)
	}
	want := []string{musicSearch("dan lebatard show"), "ytsearch1:dan lebatard show"}
	got := fake.targets()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("targets = %v, want %v", got, want)
	}
}

func TestRepeatRequestUsesTheLibraryWithoutDownloading(t *testing.T) {
	f, fake, restore := beforeEach(t, map[string]string{musicSearch("danger zone"): dangerZone})
	defer restore()
	f.Fetch(context.Background(), "danger zone")
	fake.calls = nil

	byWords, err1 := f.Fetch(context.Background(), "DANGER zone")
	byLink, err2 := f.Fetch(context.Background(), "https://youtu.be/CG2Kyq8llOw")

	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if byWords.ID != "CG2Kyq8llOw" || byLink.ID != "CG2Kyq8llOw" {
		t.Errorf("got %s and %s", byWords.ID, byLink.ID)
	}
	if len(fake.calls) != 0 {
		t.Errorf("yt-dlp ran %d times, want none", len(fake.calls))
	}
}

func TestLinkDownloadsDirectlyAndConvertsNonM4a(t *testing.T) {
	link := "https://soundcloud.com/artist/song"
	f, fake, restore := beforeEach(t, map[string]string{link: `{"id":"sc123","title":"Song","uploader":"Artist","duration":10}`})
	defer restore()
	fake.ext = "webm"

	track, err := f.Fetch(context.Background(), link)

	if err != nil {
		t.Fatal(err)
	}
	if track.Artist != "Artist" || !f.Library.Has("sc123") {
		t.Errorf("track = %+v, saved=%v", track, f.Library.Has("sc123"))
	}
	if len(fake.calls) != 2 || fake.calls[1].name != "ffmpeg" {
		t.Errorf("calls = %v, want yt-dlp then ffmpeg", fake.calls)
	}
	if data, _ := os.ReadFile(f.Library.AudioPath("sc123")); string(data) != "converted" {
		t.Errorf("library audio = %q, want the converted file", data)
	}
}

func TestFailureReportsYtdlpLastError(t *testing.T) {
	f, _, restore := beforeEach(t, nil)
	defer restore()

	_, err := f.Fetch(context.Background(), "https://youtu.be/AAAAAAAAAAA")

	if !errors.Is(err, ErrNothingFound) || !strings.Contains(err.Error(), "[youtube] Video unavailable") {
		t.Errorf("err = %v", err)
	}
}

func TestMissingToolsAreNamedWithTheInstallCommand(t *testing.T) {
	f, _, restore := beforeEach(t, nil)
	defer restore()
	lookPath = func(name string) (string, error) { return "", errors.New("not found") }

	_, err := f.Fetch(context.Background(), "anything")

	if !errors.Is(err, ErrMissingTools) || !strings.Contains(err.Error(), "brew install yt-dlp ffmpeg") {
		t.Errorf("err = %v", err)
	}
}

func TestSpotifyTrackBecomesASearchAndOtherKindsAreRefused(t *testing.T) {
	f, fake, restore := beforeEach(t, map[string]string{musicSearch("Kenny Loggins Danger Zone"): dangerZone})
	defer restore()
	page, _ := os.ReadFile(filepath.Join("testdata", "spotify-track.html"))
	httpGet = func(context.Context, string) (string, error) { return string(page), nil }

	track, err := f.Fetch(context.Background(), "https://open.spotify.com/track/abc")
	_, albumErr := f.Fetch(context.Background(), "https://open.spotify.com/album/xyz")

	if err != nil || track.ID != "CG2Kyq8llOw" {
		t.Errorf("track = %+v, err = %v; targets %v", track, err, fake.targets())
	}
	if !errors.Is(albumErr, ErrNotASong) || !strings.Contains(albumErr.Error(), "is an album") {
		t.Errorf("album err = %v", albumErr)
	}
}

func TestSongWordsReadsSpotifyMetaTags(t *testing.T) {
	testCases := []struct {
		page string
		want string
		ok   bool
	}{
		{`<meta property="og:title" content="Danger Zone"/><meta name="music:musician_description" content="Kenny Loggins"/>`, "Kenny Loggins Danger Zone", true},
		{`<meta property="og:title" content="Rock &amp; Roll"/><meta property="og:description" content="Band · Album · Song · 1982"/>`, "Band Rock & Roll", true},
		{`<meta property="og:title" content="Alone"/>`, "Alone", true},
		{`<html></html>`, "", false},
	}

	for _, tc := range testCases {
		got, ok := songWords(tc.page)
		if got != tc.want || ok != tc.ok {
			t.Errorf("songWords(%q) = %q %v, want %q %v", tc.page, got, ok, tc.want, tc.ok)
		}
	}
}

func TestYoutubeIDFromLinks(t *testing.T) {
	testCases := []struct {
		link string
		want string
	}{
		{"https://youtu.be/CG2Kyq8llOw", "CG2Kyq8llOw"},
		{"https://www.youtube.com/watch?v=CG2Kyq8llOw&t=1", "CG2Kyq8llOw"},
		{"https://music.youtube.com/watch?v=CG2Kyq8llOw", "CG2Kyq8llOw"},
		{"https://youtube.com/shorts/CG2Kyq8llOw", "CG2Kyq8llOw"},
		{"https://youtube.com/watch?v=short", ""},
		{"https://soundcloud.com/a/b", ""},
		{"not a link", ""},
	}

	for _, tc := range testCases {
		if got := YoutubeID(tc.link); got != tc.want {
			t.Errorf("YoutubeID(%q) = %q, want %q", tc.link, got, tc.want)
		}
	}
}

func TestParsePrintedPrefersTrackAndArtist(t *testing.T) {
	testCases := []struct {
		line   string
		title  string
		artist string
		ok     bool
	}{
		{`{"id":"a","title":"Video","track":"Song","artist":"Real","uploader":"Up"}`, "Song", "Real", true},
		{`{"id":"a","title":"Video","uploader":"Band - Topic"}`, "Video", "Band", true},
		{`{"id":"a","title":"A-HA - Take On Me (Official Video)","uploader":"a-ha"}`, "Take On Me (Official Video)", "a-ha", true},
		{`{"id":"a","title":"The Cranberries - Zombie (Official Music Video)","uploader":"TheCranberriesTV"}`, "Zombie (Official Music Video)", "The Cranberries", true},
		{`{"id":"a","title":"In The End - Linkin Park","uploader":"Linkin Park"}`, "In The End", "Linkin Park", true},
		{`{"id":"a","title":"Karma Police - Remastered","uploader":"Radiohead - Topic"}`, "Karma Police - Remastered", "Radiohead", true},
		{`{"id":"a","title":"Oasis - Live Forever","uploader":"OasisVEVO"}`, "Live Forever", "Oasis", true},
		{`{"id":"a","title":"Oasis - Supersonic (Live) [Remastered]","uploader":"OasisVEVO"}`, "Supersonic (Live) [Remastered]", "Oasis", true},
		{`{"id":"a","title":"Oasis - Supersonic - Remastered 2014","uploader":"OasisVEVO"}`, "Supersonic - Remastered 2014", "Oasis", true},
		{`{"id":"a","title":"Oasis - Supersonic - Radio Edit","uploader":"OasisVEVO"}`, "Supersonic - Radio Edit", "Oasis", true},
		{`{"id":"a","title":"Prince - 1999","uploader":"PrinceVEVO"}`, "1999", "Prince", true},
		{`{"id":"a","title":"Supersonic - 2014 Remaster","uploader":"OasisVEVO"}`, "Supersonic - 2014 Remaster", "OasisVEVO", true},
		{`{"id":"a","title":"Supersonic - Live at Knebworth","uploader":"OasisVEVO"}`, "Supersonic - Live at Knebworth", "OasisVEVO", true},
		{`{"id":"a","title":"Firestone - Kygo Remix","uploader":"Label"}`, "Firestone - Kygo Remix", "Label", true},
		{`{"id":"a","title":"Symphony No. 5 - Allegro","uploader":"Vienna - Topic"}`, "Symphony No. 5 - Allegro", "Vienna", true},
		{`{"id":"a","title":"One - Two","track":"One - Two","uploader":"Band"}`, "One - Two", "Band", true},
		{`{"id":"a","title":"One - Two","artist":"Real","uploader":"Up"}`, "One - Two", "Real", true},
		{`{"id":"a","title":"Band - ","uploader":"Band"}`, "Band -", "Band", true},
		{`{"id":"a","title":""}`, "", "", false},
		{`{"title":"no id"}`, "", "", false},
		{`not json`, "", "", false},
	}

	for _, tc := range testCases {
		got, ok := parsePrinted([]byte(tc.line))
		if ok != tc.ok || got.Title != tc.title || got.Artist != tc.artist {
			t.Errorf("parsePrinted(%s) = %+v %v, want %q %q %v", tc.line, got, ok, tc.title, tc.artist, tc.ok)
		}
	}
}

func TestRequestKeysMatchLeafs(t *testing.T) {
	testCases := []struct {
		input string
		link  bool
		key   string
	}{
		{"  Danger   ZONE ", false, "danger zone"},
		{" https://youtu.be/X?a=B ", true, "https://youtu.be/X?a=B"},
		{"ftp://host/file", false, "ftp://host/file"},
	}

	for _, tc := range testCases {
		r := ParseRequest(tc.input)
		if r.Link != tc.link || r.Key() != tc.key {
			t.Errorf("ParseRequest(%q) = %+v key %q, want link=%v key %q", tc.input, r, r.Key(), tc.link, tc.key)
		}
	}
}

func TestYtdlpArgsUseLeafsFormatAndChunking(t *testing.T) {
	args := strings.Join(ytdlpArgs("/w", "target"), " ")

	for _, want := range []string{"-f bestaudio[ext=m4a]/bestaudio", "-N 8 --http-chunk-size 512K", "--no-playlist", "-o /w/%(id)s.%(ext)s target"} {
		if !strings.Contains(args, want) {
			t.Errorf("args %q lack %q", args, want)
		}
	}
}

func TestANewSongIsAnalyzedBeforeFetchReturns(t *testing.T) {
	f, _, restore := beforeEach(t, map[string]string{musicSearch("danger zone"): dangerZone})
	defer restore()

	got, err := f.Fetch(context.Background(), "danger zone")

	saved, _ := f.Library.Get(got.ID)
	if err != nil || got.Gain == nil || *got.Gain != -1.5 || saved.Gain == nil || string(f.Library.Outline(got.ID)) != "\x07" {
		t.Errorf("err %v gain %v saved %v outline %v", err, got.Gain, saved.Gain, f.Library.Outline(got.ID))
	}
}

func TestParsePrintedKeepsAlbumYearAndGenres(t *testing.T) {
	testCases := []struct {
		printed string
		album   string
		year    int
		genres  string
	}{
		{`{"id":"x","title":"Jump","artist":"Van Halen","album":"1984","release_year":1984,"genre":"Rock, Hard Rock, rock"}`, "1984", 1984, "rock,hard rock"},
		{`{"id":"y","title":"Song","uploader":"Someone","upload_date":"20190301"}`, "", 2019, ""},
	}

	for _, tc := range testCases {
		got, ok := parsePrinted([]byte(tc.printed))
		if !ok || got.Album != tc.album || got.Year != tc.year || strings.Join(got.Genres, ",") != tc.genres {
			t.Errorf("parsePrinted(%s) = %+v", tc.printed, got)
		}
	}
}
