package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"encore/internal/analysis"
	"encore/internal/library"
)

// The same choices leaf makes: AAC in MP4 plays everywhere without conversion, and
// YouTube throttles one long download to playback pace while many small ranges are fast.
const (
	format   = "bestaudio[ext=m4a]/bestaudio"
	printTpl = "%(.{id,title,uploader,artist,track,duration,album,release_year,upload_date,genre})j"
)

var (
	ErrMissingTools = errors.New("missing tools")
	ErrNothingFound = errors.New("nothing found")
	ErrNotASong     = errors.New("not a song link")
)

type MissingError struct {
	Tools []string
}

func (e *MissingError) Error() string {
	return fmt.Sprintf("%s not installed: brew install %s",
		strings.Join(e.Tools, " and "), strings.Join(e.Tools, " "))
}

func (e *MissingError) Unwrap() error { return ErrMissingTools }

var (
	lookPath   = exec.LookPath
	runCommand = func(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error) {
		var out, errOut bytes.Buffer
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdout, cmd.Stderr = &out, &errOut
		err = cmd.Run()
		return out.Bytes(), errOut.Bytes(), err
	}
	httpGet = func(ctx context.Context, link string) (string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (encore)")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("%s answered %s", link, resp.Status)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return string(body), err
	}
)

func CheckTools() error {
	var missing []string
	for _, tool := range []string{"yt-dlp", "ffmpeg"} {
		if _, err := lookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) > 0 {
		return &MissingError{Tools: missing}
	}
	return nil
}

type Request struct {
	Text string
	Link bool
}

func ParseRequest(input string) Request {
	input = strings.TrimSpace(input)
	u, err := url.Parse(input)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return Request{Text: input, Link: true}
	}
	return Request{Text: input}
}

// Key is how a request is remembered: links as written, since paths can be
// case-sensitive; words ignoring case and spacing. It matches leaf's found.json keys.
func (r Request) Key() string {
	if r.Link {
		return r.Text
	}
	return strings.ToLower(strings.Join(strings.Fields(r.Text), " "))
}

type Fetcher struct {
	Library *library.Library
	// Analyze measures a new song so it is leveled the first time it plays. A failure
	// leaves it for the server's background pass.
	Analyze func(ctx context.Context, path string) (analysis.Result, error)
}

func NewFetcher(lib *library.Library) *Fetcher {
	return &Fetcher{Library: lib, Analyze: analysis.Analyze}
}

// Fetch finds the song for words or a link, downloading it only when the library
// does not already hold it.
func (f *Fetcher) Fetch(ctx context.Context, input string) (library.Track, error) {
	if path, ok := LocalPath(input); ok {
		return f.fetchFile(ctx, path)
	}
	req := ParseRequest(input)
	if req.Text == "" {
		return library.Track{}, fmt.Errorf("give words or a link: %w", ErrNothingFound)
	}
	if t, ok := f.cached(req); ok {
		return t, nil
	}
	if err := CheckTools(); err != nil {
		return library.Track{}, err
	}
	var (
		t   library.Track
		err error
	)
	switch {
	case req.Link && isSpotify(req.Text):
		var words string
		if words, err = spotifyWords(ctx, req.Text); err == nil {
			t, err = f.search(ctx, words)
		}
	case req.Link:
		t, err = f.download(ctx, req.Text)
	default:
		t, err = f.search(ctx, strings.Join(strings.Fields(req.Text), " "))
	}
	if err != nil {
		return library.Track{}, err
	}
	// Remembering only saves a repeat search, so a failure here is not the caller's problem.
	_ = f.Library.Remember(req.Key(), t.ID)
	return t, nil
}

// fetchFile adds one file from disk; a folder holds many songs and goes through Import.
func (f *Fetcher) fetchFile(ctx context.Context, path string) (library.Track, error) {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return library.Track{}, fmt.Errorf("%s is a folder; import it with encore add on the command line or the import_files tool", path)
	}
	if err := checkLocalTools(); err != nil {
		return library.Track{}, err
	}
	t, _, err := f.importFile(ctx, path)
	return t, err
}

func (f *Fetcher) cached(req Request) (library.Track, bool) {
	id := ""
	if req.Link {
		id = YoutubeID(req.Text)
	}
	if id == "" || !f.Library.Has(id) {
		remembered, ok := f.Library.Remembered(req.Key())
		if !ok {
			return library.Track{}, false
		}
		id = remembered
	}
	t, err := f.Library.Get(id)
	return t, err == nil
}

func (f *Fetcher) search(ctx context.Context, words string) (library.Track, error) {
	t, err := f.download(ctx, musicSearchLink(words))
	if err == nil {
		return t, nil
	}
	if ctx.Err() != nil {
		return library.Track{}, ctx.Err()
	}
	return f.download(ctx, "ytsearch1:"+words)
}

func ytdlpArgs(work, target string) []string {
	return []string{
		"-q", "--no-warnings", "--no-playlist", "-I", "1",
		"-f", format,
		"-N", "8", "--http-chunk-size", "512K",
		"--print", printTpl, "--no-simulate",
		"-o", filepath.Join(work, "%(id)s.%(ext)s"),
		target,
	}
}

func (f *Fetcher) download(ctx context.Context, target string) (library.Track, error) {
	work, err := os.MkdirTemp("", "encore-")
	if err != nil {
		return library.Track{}, err
	}
	defer os.RemoveAll(work)

	stdout, stderr, runErr := runCommand(ctx, "yt-dlp", ytdlpArgs(work, target)...)
	if ctx.Err() != nil {
		return library.Track{}, ctx.Err()
	}
	t, ok := parsePrinted(stdout)
	if runErr != nil || !ok {
		return library.Track{}, fmt.Errorf("yt-dlp: %s: %w", lastLine(stderr), ErrNothingFound)
	}
	audio, err := downloaded(work)
	if err != nil {
		return library.Track{}, err
	}
	if filepath.Ext(audio) != ".m4a" {
		if audio, err = convert(ctx, audio, work); err != nil {
			return library.Track{}, err
		}
	}
	if t, err = f.Library.Add(t, audio); err != nil {
		return t, err
	}
	if res, err := f.Analyze(ctx, f.Library.AudioPath(t.ID)); err == nil && f.Library.SaveAnalysis(t.ID, res.Gain, res.Outline, res.Features) == nil {
		t.Gain = &res.Gain
	}
	return t, nil
}

func downloaded(work string) (string, error) {
	entries, err := os.ReadDir(work)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() && !strings.HasSuffix(e.Name(), ".part") {
			return filepath.Join(work, e.Name()), nil
		}
	}
	return "", fmt.Errorf("yt-dlp saved no file: %w", ErrNothingFound)
}

func convert(ctx context.Context, src, work string) (string, error) {
	dst := filepath.Join(work, "converted.m4a")
	_, stderr, err := runCommand(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-i", src, "-vn", "-c:a", "aac", "-b:a", "192k", dst)
	if err != nil {
		return "", fmt.Errorf("ffmpeg could not convert %s: %s", filepath.Base(src), lastLine(stderr))
	}
	return dst, nil
}

func lastLine(text []byte) string {
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return strings.TrimPrefix(line, "ERROR: ")
		}
	}
	return "it printed no track"
}

// parsePrinted reads yt-dlp's first printed line. A channel named "Artist - Topic"
// is YouTube's page for that artist, so the suffix is dropped.
func parsePrinted(stdout []byte) (library.Track, bool) {
	line, _, _ := bytes.Cut(bytes.TrimSpace(stdout), []byte("\n"))
	var printed struct {
		ID          string  `json:"id"`
		Title       string  `json:"title"`
		Track       string  `json:"track"`
		Artist      string  `json:"artist"`
		Uploader    string  `json:"uploader"`
		Duration    float64 `json:"duration"`
		Album       string  `json:"album"`
		ReleaseYear int     `json:"release_year"`
		UploadDate  string  `json:"upload_date"`
		Genre       string  `json:"genre"`
	}
	if json.Unmarshal(line, &printed) != nil || printed.ID == "" {
		return library.Track{}, false
	}
	title := firstNonEmpty(printed.Track, printed.Title)
	if title == "" {
		return library.Track{}, false
	}
	artist := firstNonEmpty(printed.Artist, strings.TrimSuffix(strings.TrimSpace(printed.Uploader), " - Topic"))
	if firstNonEmpty(printed.Artist, printed.Track) == "" {
		artist, title = splitName(printed.Uploader, title)
	}
	// Video titles often lead with the artist, which the name already shows.
	if rest, ok := cutPrefixFold(title, artist+" - "); ok && artist != "" && rest != "" {
		title = rest
	}
	t := library.Track{ID: printed.ID, Title: title, Artist: artist, Duration: printed.Duration, Album: printed.Album, Year: printed.ReleaseYear}
	if t.Year == 0 && len(printed.UploadDate) >= 4 {
		t.Year, _ = strconv.Atoi(printed.UploadDate[:4])
	}
	for _, g := range strings.Split(printed.Genre, ",") {
		if g = strings.ToLower(strings.TrimSpace(g)); g != "" && !slices.Contains(t.Genres, g) {
			t.Genres = append(t.Genres, g)
		}
	}
	return t, true
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return s, false
	}
	return strings.TrimSpace(s[len(prefix):]), true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

var youtubeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// YoutubeID is the video ID in a YouTube or YouTube Music link, or "".
func YoutubeID(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	id := ""
	switch host {
	case "youtu.be":
		id = segments[0]
	case "youtube.com", "m.youtube.com", "music.youtube.com":
		switch segments[0] {
		case "watch":
			id = u.Query().Get("v")
		case "shorts", "live", "embed":
			if len(segments) > 1 {
				id = segments[1]
			}
		}
	}
	if !youtubeIDPattern.MatchString(id) {
		return ""
	}
	return id
}

func isSpotify(link string) bool {
	u, err := url.Parse(link)
	return err == nil && u.Hostname() == "open.spotify.com"
}

var spotifyKinds = []string{"track", "album", "playlist", "artist", "episode", "show"}

func spotifyWords(ctx context.Context, link string) (string, error) {
	u, _ := url.Parse(link)
	kind := ""
	for _, segment := range strings.Split(u.Path, "/") {
		for _, k := range spotifyKinds {
			if segment == k && kind == "" {
				kind = k
			}
		}
	}
	if kind != "track" {
		what := "not a song"
		switch kind {
		case "album", "artist", "episode":
			what = "an " + kind
		case "playlist", "show":
			what = "a " + kind
		}
		return "", fmt.Errorf("that Spotify link is %s; open a song: %w", what, ErrNotASong)
	}
	page, err := httpGet(ctx, link)
	if err != nil {
		return "", fmt.Errorf("reading the Spotify page: %w", err)
	}
	words, ok := songWords(page)
	if !ok {
		return "", fmt.Errorf("the Spotify page names no song: %w", ErrNothingFound)
	}
	return words, nil
}

// songWords is "Artist Title" from a Spotify song page's meta tags.
func songWords(page string) (string, bool) {
	meta := func(name string) string {
		re := regexp.MustCompile(`(?:property|name)="` + regexp.QuoteMeta(name) + `"\s+content="([^"]*)"`)
		m := re.FindStringSubmatch(page)
		if m == nil {
			return ""
		}
		return strings.TrimSpace(unescape(m[1]))
	}
	title := meta("og:title")
	if title == "" {
		return "", false
	}
	artist := meta("music:musician_description")
	if artist == "" {
		artist, _, _ = strings.Cut(meta("og:description"), " · ")
	}
	if artist == "" {
		return title, true
	}
	return artist + " " + title, true
}

func unescape(text string) string {
	return strings.NewReplacer("&amp;", "&", "&quot;", `"`, "&#x27;", "'", "&#39;", "'", "&lt;", "<", "&gt;", ">").Replace(text)
}
