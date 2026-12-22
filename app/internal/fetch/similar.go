package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"encore/internal/library"
	"encore/internal/lyrics"
)

const (
	// DefaultSimilar is how many songs a lookup returns unless asked for another number.
	DefaultSimilar = 20
	// MaxSimilar is the most a lookup returns.
	MaxSimilar = 50
	// radioSize leaves room for the song itself, so one saved radio answers every limit.
	radioSize = MaxSimilar + 1
	radioTpl  = "%(.{id,title,uploader})j"
	// radioFresh is how long a saved radio is used before YouTube is asked again.
	radioFresh = 7 * 24 * time.Hour
	// similarTimeout bounds a lookup, which can run yt-dlp three times.
	similarTimeout = 45 * time.Second
)

// Candidate is a song like the seed. LibraryID is set when the library holds it;
// Fetch is what to hand the fetcher to download it. Reason is empty when there is nothing
// to say beyond YouTube's picking it.
type Candidate struct {
	Artist    string
	Title     string
	Fetch     string
	LibraryID string
	Reason    string
}

func (c Candidate) Name() string { return library.Track{Artist: c.Artist, Title: c.Title}.Name() }

// Finder looks up songs like a library song in the radio YouTube Music builds from it.
type Finder struct {
	Library *library.Library
}

func NewFinder(lib *library.Library) *Finder { return &Finder{Library: lib} }

// Similar returns up to limit songs like seed in YouTube's order, each marked when tracks
// (the library) holds it.
func (f *Finder) Similar(ctx context.Context, seed library.Track, tracks []library.Track, limit int) ([]Candidate, error) {
	if limit <= 0 {
		limit = DefaultSimilar
	}
	saved, at, ok := f.Library.Radio(seed.ID)
	found := candidates(seed, tracks, saved)
	if !ok || time.Since(at) > radioFresh || len(found) == 0 {
		radio, err := askRadio(ctx, seed)
		if err != nil {
			return nil, err
		}
		if found = candidates(seed, tracks, radio); len(found) == 0 {
			return nil, fmt.Errorf("YouTube has no songs like %s", seed.Name())
		}
		// The song may have been deleted or renamed while YouTube answered. Saving only spares
		// a repeat lookup, so a failure here is not the caller's problem.
		if now, err := f.Library.Get(seed.ID); err == nil && now.Name() == seed.Name() {
			_ = f.Library.SaveRadio(seed.ID, radio)
		}
	}
	return found[:min(len(found), limit, MaxSimilar)], nil
}

// fileIDPattern is the ID of a song imported from disk (fileID), which is as long as a
// YouTube ID but names no video.
var fileIDPattern = regexp.MustCompile(`^L[0-9a-f]{10}$`)

// askRadio starts the radio from the seed's own video. A song that has none, or whose video
// was taken down, starts it from the video a search for its name finds.
func askRadio(ctx context.Context, seed library.Track) ([]byte, error) {
	if _, err := lookPath("yt-dlp"); err != nil {
		return nil, &MissingError{Tools: []string{"yt-dlp"}}
	}
	ctx, cancel := context.WithTimeout(ctx, similarTimeout)
	defer cancel()
	if youtubeIDPattern.MatchString(seed.ID) && !fileIDPattern.MatchString(seed.ID) {
		radio, err := listFlat(ctx, radioLink(seed.ID), radioSize)
		if err == nil || !errors.Is(err, ErrNothingFound) {
			return radio, err
		}
	}
	artist, title := lyrics.Clean(seed.Artist, seed.Title)
	hit, err := listFlat(ctx, musicSearchLink(strings.TrimSpace(artist+" "+title)), 1)
	if err != nil {
		return nil, err
	}
	songs := parseRadio(hit)
	if len(songs) == 0 {
		return nil, fmt.Errorf("YouTube doesn't know %s: %w", seed.Name(), ErrNothingFound)
	}
	radio, err := listFlat(ctx, radioLink(songs[0].ID), radioSize)
	return withoutSong(radio, songs[0].ID), err
}

// withoutSong drops the video a search found from its radio: it is the seed under another ID,
// and perhaps another spelling.
func withoutSong(radio []byte, id string) []byte {
	var kept [][]byte
	for _, line := range bytes.Split(radio, []byte("\n")) {
		if songs := parseRadio(line); len(songs) == 0 || songs[0].ID != id {
			kept = append(kept, line)
		}
	}
	return bytes.Join(kept, []byte("\n"))
}

func videoLink(id string) string { return "https://www.youtube.com/watch?v=" + id }

func radioLink(id string) string { return videoLink(id) + "&list=RDAMVM" + id }

func musicSearchLink(words string) string {
	return "https://music.youtube.com/search?q=" + url.QueryEscape(words) + "#songs"
}

// listFlat prints a page's first entries, one JSON object a line, without opening each video.
func listFlat(ctx context.Context, link string, most int) ([]byte, error) {
	stdout, stderr, err := runCommand(ctx, "yt-dlp", "-q", "--no-warnings", "--flat-playlist",
		"-I", "1:"+strconv.Itoa(most), "--print", radioTpl, link)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("YouTube did not answer in %s", similarTimeout)
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil:
		return nil, fmt.Errorf("yt-dlp: %s: %w", lastLine(stderr), ErrNothingFound)
	}
	return stdout, nil
}

type radioSong struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Uploader string `json:"uploader"`
}

func parseRadio(printed []byte) []radioSong {
	var songs []radioSong
	for _, line := range bytes.Split(printed, []byte("\n")) {
		var s radioSong
		// Private and deleted videos are listed without a title.
		if json.Unmarshal(line, &s) == nil && s.ID != "" && s.Title != "" {
			songs = append(songs, s)
		}
	}
	return songs
}

// candidates are the radio's songs, leaving out the seed and repeats.
func candidates(seed library.Track, tracks []library.Track, radio []byte) []Candidate {
	seedArtist := artistKey(seed.Artist)
	byID, byName, artists := map[string]bool{}, map[string]string{}, map[string]bool{}
	for _, t := range tracks {
		byID[t.ID] = true
		byName[songKey(t.Artist, t.Title)] = t.ID
		artists[artistKey(t.Artist)] = true
	}
	seen := map[string]bool{songKey(seed.Artist, seed.Title): true}
	var out []Candidate
	for _, s := range parseRadio(radio) {
		artist, title := splitName(s.Uploader, s.Title)
		key := songKey(artist, title)
		if s.ID == seed.ID || seen[key] {
			continue
		}
		seen[key] = true
		c := Candidate{Artist: artist, Title: title, Fetch: videoLink(s.ID), LibraryID: byName[key]}
		if byID[s.ID] {
			c.LibraryID = s.ID
		}
		switch a := artistKey(artist); {
		case a == "":
		case c.LibraryID != "":
		case a == seedArtist:
			c.Reason = "more by " + artist
		case artists[a]:
			c.Reason = "artist in library"
		}
		out = append(out, c)
	}
	return out
}

// versionLabel is the second part of a title that names a version and nothing else, so
// "2011 Remaster", "Kygo Remix" and "Live at Wembley" match and "Live Forever" does not.
var versionLabel = regexp.MustCompile(`(?i)^(live (at|from|in|on) .+|.+ (remix|mix|edit|version)|` +
	`((\d{4}|digital(ly)?|original|radio|extended|single|album|full) )*` +
	`(remaster(ed)?|live|version|remix|mix|edit|mono|stereo|demo|acoustic|instrumental)( (\d{4}|version|mix|edit))*)$`)

// splitName reads the artist and title of a video. A label's or fan's upload leads its title
// with the artist, where the uploader would be the wrong name; a few artists end with theirs.
// A " - Topic" channel is YouTube's own page for the artist, so its name is always right.
func splitName(uploader, title string) (string, string) {
	uploader, topic := strings.CutSuffix(strings.TrimSpace(uploader), " - Topic")
	if head, tail, ok := strings.Cut(title, " - "); ok {
		head, tail = strings.TrimSpace(head), strings.TrimSpace(tail)
		switch {
		case head == "" || tail == "":
		case strings.EqualFold(tail, uploader):
			return uploader, head
		case strings.EqualFold(head, uploader):
			return uploader, tail
		case !topic && (strings.Contains(tail, " - ") || !versionLabel.MatchString(tail)):
			return head, tail
		}
	}
	return uploader, strings.TrimSpace(title)
}

// songKey compares songs by artist and title, ignoring case, spacing and YouTube's noise.
func songKey(artist, title string) string {
	_, title = lyrics.Clean(artist, title)
	return artistKey(artist) + "\x00" + foldName(title)
}

func artistKey(artist string) string {
	artist, _ = lyrics.Clean(artist, "")
	return foldName(artist)
}

func foldName(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }
