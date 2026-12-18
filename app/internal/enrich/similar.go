package enrich

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"

	"encore/internal/library"
	"encore/internal/lyrics"
)

const (
	// DefaultSimilar is how many songs a lookup returns unless asked for another number.
	DefaultSimilar = 20
	// Weights of the score's parts: shared genres and moods count most, then how the
	// artist's songs in the library sound, then the release year.
	genreWeight = 3
	soundWeight = 2
	yearWeight  = 1
	// soundsClose is the sound part from which a reason says the songs sound alike.
	soundsClose = 0.75
	// bpmSpan is the tempo gap at which two songs share nothing in tempo, yearSpan the same
	// for release years, sameEra the gap a reason still calls the same era.
	bpmSpan  = 40.0
	yearSpan = 20.0
	sameEra  = 3
)

// Candidate is a song like the seed, found online. LibraryID is set when the library already
// holds it; Fetch is what to hand the fetcher to download it.
type Candidate struct {
	Artist    string
	Title     string
	Year      int
	Genres    []string
	Moods     []string
	Listens   int
	Fetch     string
	LibraryID string
	Reason    string
	score     float64
}

func (c Candidate) Name() string { return c.Artist + " - " + c.Title }

// Finder looks up songs like a library song on MusicBrainz and ListenBrainz.
type Finder struct {
	mb *musicBrainz
	lb *listenBrainz
}

func NewFinder(o Options) *Finder {
	o = o.withDefaults()
	return &Finder{
		mb: newMusicBrainz(o),
		lb: &listenBrainz{base: o.ListenBrainzURL, c: &client{http: o.HTTP, userAgent: o.userAgent()}},
	}
}

// Similar returns up to limit songs like seed, best first, each marked when tracks (the
// library) already holds it.
func (f *Finder) Similar(ctx context.Context, seed library.Track, tracks []library.Track, limit int) ([]Candidate, error) {
	if limit <= 0 {
		limit = DefaultSimilar
	}
	artist, _ := lyrics.Clean(seed.Artist, seed.Title)
	if artist == "" {
		return nil, fmt.Errorf("%s has no artist to look up", seed.Name())
	}
	mbid, err := f.mb.findArtist(ctx, artist)
	if err != nil {
		return nil, err
	}
	if mbid == "" {
		return nil, fmt.Errorf("MusicBrainz doesn't know the artist %q", artist)
	}
	picks, err := f.lb.radio(ctx, mbid)
	if err != nil {
		return nil, err
	}
	var found []Candidate
	if len(picks) > 0 {
		mbids := make([]string, len(picks))
		for i, p := range picks {
			mbids[i] = p.RecordingMBID
		}
		recs, err := f.lb.recordings(ctx, mbids)
		if err != nil {
			return nil, err
		}
		found = rank(seed, tracks, picks, recs)
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("ListenBrainz has no songs like %s", seed.Name())
	}
	return found[:min(len(found), limit)], nil
}

// rank turns the radio's picks into candidates, leaving out the seed and repeats, and orders
// them by score, then listens, then name.
func rank(seed library.Track, tracks []library.Track, picks []lbRadioPick, recs map[string]lbRecording) []Candidate {
	seedKey := songKey(seed.Artist, seed.Title)
	seedArtist, _ := lyrics.Clean(seed.Artist, seed.Title)
	seedTags := lower(append(slices.Clone(seed.Genres), seed.Moods...))
	inLibrary := map[string]string{}
	byArtist := map[string][]library.Track{}
	for _, t := range tracks {
		inLibrary[songKey(t.Artist, t.Title)] = t.ID
		if t.ID == seed.ID {
			continue
		}
		a, _ := lyrics.Clean(t.Artist, t.Title)
		byArtist[norm(a)] = append(byArtist[norm(a)], t)
	}
	seen := map[string]bool{seedKey: true}
	var out []Candidate
	for _, p := range picks {
		r, ok := recs[p.RecordingMBID]
		key := songKey(r.Artist.Name, r.Recording.Name)
		if !ok || r.Recording.Name == "" || seen[key] {
			continue
		}
		seen[key] = true
		c := Candidate{Artist: r.Artist.Name, Title: r.Recording.Name,
			Year: r.Release.Year, Listens: p.Listens, LibraryID: inLibrary[key], Fetch: r.Artist.Name + " - " + r.Recording.Name}
		if c.Year == 0 {
			c.Year = year(r.Recording.FirstReleaseDate)
		}
		if u := bandcamp(r); u != "" {
			c.Fetch = u
		}
		c.Genres, c.Moods = Split(names(r.Tag.Recording, r.Tag.ReleaseGroup, r.Tag.Artist))
		shared := sharedTags(seedTags, append(slices.Clone(c.Genres), c.Moods...))
		g := 0.0
		if len(seedTags) > 0 {
			g = float64(len(shared)) / float64(len(seedTags))
		}
		same := byArtist[norm(c.Artist)]
		s := soundCloseness(seed, same)
		y := yearCloseness(seed.Year, c.Year)
		c.score = genreWeight*g + soundWeight*s + yearWeight*y
		c.Reason = reason(shared, len(same) > 0, s, seed.Year, c.Year, c.Artist, seedArtist)
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b Candidate) int {
		if a.score != b.score {
			return cmp.Compare(b.score, a.score)
		}
		if a.Listens != b.Listens {
			return b.Listens - a.Listens
		}
		return strings.Compare(a.Name(), b.Name())
	})
	return out
}

func reason(shared []string, artistInLibrary bool, sound float64, seedYear, year int, artist, seedArtist string) string {
	var parts []string
	if len(shared) > 0 {
		parts = append(parts, "shares "+strings.Join(shared[:min(len(shared), 2)], ", "))
	}
	if artistInLibrary {
		part := "artist in library"
		if sound >= soundsClose {
			part += ", sounds close"
		}
		parts = append(parts, part)
	}
	if seedYear > 0 && year > 0 && abs(seedYear-year) <= sameEra {
		parts = append(parts, fmt.Sprintf("same era (%d)", year))
	}
	switch {
	case len(parts) > 0:
		return strings.Join(parts, "; ")
	case norm(artist) == norm(seedArtist):
		return "more by " + artist
	default:
		return "similar artist to " + seedArtist
	}
}

func soundCloseness(seed library.Track, same []library.Track) float64 {
	if seed.Analysis == nil {
		return 0
	}
	total, n := 0.0, 0
	for _, t := range same {
		if t.Analysis == nil {
			continue
		}
		total += featureCloseness(*seed.Analysis, *t.Analysis)
		n++
	}
	if n == 0 {
		return 0
	}
	return total / float64(n)
}

// featureCloseness averages the parts of the sound both songs have, each from 0 to 1.
func featureCloseness(a, b library.Features) float64 {
	parts := []float64{1 - math.Abs(a.Energy-b.Energy), 1 - math.Abs(a.Brightness-b.Brightness)}
	if a.BPM > 0 && b.BPM > 0 {
		parts = append(parts, 1-min(math.Abs(float64(a.BPM-b.BPM))/bpmSpan, 1))
	}
	if a.Mode != "" && b.Mode != "" {
		parts = append(parts, same(a.Mode == b.Mode))
	}
	if a.Instrumental != nil && b.Instrumental != nil {
		parts = append(parts, same(*a.Instrumental == *b.Instrumental))
	}
	total := 0.0
	for _, p := range parts {
		total += p
	}
	return total / float64(len(parts))
}

func yearCloseness(a, b int) float64 {
	if a == 0 || b == 0 {
		return 0
	}
	return 1 - min(float64(abs(a-b))/yearSpan, 1)
}

// bandcamp is the recording's Bandcamp track page, which yt-dlp downloads without the bot
// checks YouTube puts in front of a search.
func bandcamp(r lbRecording) string {
	for _, rel := range r.Recording.URLRels {
		if rel.Type != "free streaming" && rel.Type != "purchase for download" {
			continue
		}
		if u, err := url.Parse(rel.URL); err == nil && (u.Hostname() == "bandcamp.com" || strings.HasSuffix(u.Hostname(), ".bandcamp.com")) {
			return rel.URL
		}
	}
	return ""
}

func names(lists ...[]lbTag) []string {
	var all []lbTag
	for _, l := range lists {
		all = append(all, l...)
	}
	slices.SortStableFunc(all, func(a, b lbTag) int { return b.Count - a.Count })
	out := make([]string, len(all))
	for i, t := range all {
		out[i] = t.Tag
	}
	return out
}

// sharedTags are the seed's tags the candidate also has, in the seed's order.
func sharedTags(seed, cand []string) []string {
	var out []string
	for _, t := range seed {
		if slices.Contains(cand, t) && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// songKey compares songs by artist and title, ignoring case, spacing and YouTube's noise.
func songKey(artist, title string) string {
	a, t := lyrics.Clean(artist, title)
	return norm(a) + "\x00" + norm(t)
}

func norm(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func lower(tags []string) []string {
	out := make([]string, len(tags))
	for i, t := range tags {
		out[i] = norm(t)
	}
	return out
}

func same(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
