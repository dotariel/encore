// Package enrich looks a song up on MusicBrainz, Last.fm and LRCLIB for what its audio and
// its download don't say: genres, moods, year, album, and whether it has words.
package enrich

import (
	"context"
	"net/http"
	"time"

	"encore/internal/library"
	"encore/internal/lyrics"
)

// Stale is how old an enrich stamp may get before the song is looked up again.
const Stale = 90 * 24 * time.Hour

// Lyrics answers whether a song has words; lyrics.Fetcher does.
type Lyrics interface {
	Lookup(ctx context.Context, artist, title string, duration float64) (lyrics.Answer, error)
}

type Enricher struct {
	mb     *musicBrainz
	lastfm *lastFM
	lyrics Lyrics
	now    func() time.Time
}

// Options name the services; tests point them at fakes.
type Options struct {
	Version, Contact, LastfmKey                string
	MusicBrainzURL, LastfmURL, ListenBrainzURL string
	HTTP                                       *http.Client
	Lyrics                                     Lyrics
}

// withDefaults fills the services' public addresses and a client with a timeout.
func (o Options) withDefaults() Options {
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 15 * time.Second}
	}
	if o.MusicBrainzURL == "" {
		o.MusicBrainzURL = "https://musicbrainz.org"
	}
	if o.LastfmURL == "" {
		o.LastfmURL = "https://ws.audioscrobbler.com"
	}
	if o.ListenBrainzURL == "" {
		o.ListenBrainzURL = "https://api.listenbrainz.org"
	}
	return o
}

// userAgent is "encore/<version>", with the contact in parentheses when the person gave one;
// nothing else about them.
func (o Options) userAgent() string {
	if o.Contact == "" {
		return "encore/" + o.Version
	}
	return "encore/" + o.Version + " (" + o.Contact + ")"
}

// newMusicBrainz waits a second between requests, the most MusicBrainz allows.
func newMusicBrainz(o Options) *musicBrainz {
	return &musicBrainz{base: o.MusicBrainzURL, c: &client{http: o.HTTP, userAgent: o.userAgent(), gap: time.Second}}
}

func New(o Options) *Enricher {
	o = o.withDefaults()
	if o.Lyrics == nil {
		o.Lyrics = lyrics.NewFetcher()
	}
	ua := o.userAgent()
	e := &Enricher{
		mb:     newMusicBrainz(o),
		lyrics: o.Lyrics,
		now:    time.Now,
	}
	if o.LastfmKey != "" {
		e.lastfm = &lastFM{base: o.LastfmURL, key: o.LastfmKey, c: &client{http: o.HTTP, userAgent: ua, gap: 200 * time.Millisecond}}
	}
	return e
}

// Due reports whether a song has never been looked up or was looked up over Stale ago.
func Due(t library.Track, now time.Time) bool {
	at, err := time.Parse("2006-01-02", t.Enriched)
	return err != nil || now.Sub(at) > Stale
}

// Change is what a lookup found, applied to the song by Apply.
type Change struct {
	Year         int
	Album        string
	Genres       []string
	Moods        []string
	Instrumental *bool
	// Lyrics is LRCLIB's answer, kept beside the song when it has none cached.
	Lyrics *lyrics.Answer
	Day    string
}

// Lookup asks every service about the song. A service that fails is skipped; the error
// returned is only for when nothing answered, so the song is tried again later.
func (e *Enricher) Lookup(ctx context.Context, t library.Track) (Change, error) {
	ch := Change{Day: e.now().Format("2006-01-02")}
	artist, title := lyrics.Clean(t.Artist, t.Title)
	var tags []string
	var errs []error
	if found, ok, err := e.mb.lookup(ctx, artist, title, t.Duration); err != nil {
		errs = append(errs, err)
	} else if ok {
		ch.Year, ch.Album, tags = found.Year, found.Album, found.Tags
	}
	if e.lastfm != nil {
		if more, err := e.lastfm.topTags(ctx, artist, title); err != nil {
			errs = append(errs, err)
		} else {
			tags = append(more, tags...)
		}
	}
	ch.Genres, ch.Moods = Split(tags)
	if a, err := e.lyrics.Lookup(ctx, t.Artist, t.Title, t.Duration); err != nil {
		errs = append(errs, err)
	} else {
		ch.Instrumental, ch.Lyrics = a.Instrumental, &a
	}
	if len(errs) == 3 || (e.lastfm == nil && len(errs) == 2) {
		return ch, errs[0]
	}
	return ch, nil
}

// Apply adds what was found without overwriting what the song already says: a year and an
// album only fill gaps, genres and moods are added after its own.
func (ch Change) Apply(t *library.Track) {
	if t.Year == 0 {
		t.Year = ch.Year
	}
	if t.Album == "" {
		t.Album = ch.Album
	}
	t.Genres = merge(t.Genres, ch.Genres)
	t.Moods = merge(t.Moods, ch.Moods)
	if ch.Instrumental != nil {
		if t.Analysis == nil {
			t.Analysis = &library.Features{}
		}
		t.Analysis.Instrumental = ch.Instrumental
	}
	t.Enriched = ch.Day
}

// Save looks the song up and stores what was found, with the lyrics LRCLIB sent when the
// song had none cached.
func (e *Enricher) Save(ctx context.Context, lib *library.Library, t library.Track) (library.Track, error) {
	ch, err := e.Lookup(ctx, t)
	if err != nil {
		return t, err
	}
	if _, known := lib.Lyrics(t.ID); !known && ch.Lyrics != nil {
		lyrics.Store(lib, t.ID, *ch.Lyrics)
	}
	return lib.UpdateTrack(t.ID, func(tr *library.Track) error {
		ch.Apply(tr)
		return nil
	})
}
