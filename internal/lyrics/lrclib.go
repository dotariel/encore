package lyrics

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// durationSlack is how far a search result's length may be from the song's and still be it.
const durationSlack = 5.0

// Fetcher asks LRCLIB, which needs no key, for a song's synced lyrics.
type Fetcher struct {
	BaseURL string
	Client  *http.Client
}

func NewFetcher() *Fetcher {
	return &Fetcher{BaseURL: "https://lrclib.net", Client: &http.Client{Timeout: 10 * time.Second}}
}

type record struct {
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
}

// Answer is what LRCLIB knows of a song: its synced lyrics, when it has them, and whether
// it has words at all (nil when LRCLIB has never heard of it).
type Answer struct {
	Synced       string
	Plain        string
	Instrumental *bool
}

func (r record) answer() Answer {
	instrumental := r.Instrumental
	a := Answer{Instrumental: &instrumental}
	if !r.Instrumental {
		a.Synced, a.Plain = r.SyncedLyrics, r.PlainLyrics
		if r.SyncedLyrics == "" && r.PlainLyrics == "" {
			a.Instrumental = nil
		}
	}
	return a
}

// Fetch returns the song's LRC text. found is false when LRCLIB has no synced lyrics for
// it, an answer worth keeping; err is for failures worth retrying.
func (f *Fetcher) Fetch(ctx context.Context, artist, title string, duration float64) (lrc string, found bool, err error) {
	a, err := f.Lookup(ctx, artist, title, duration)
	return a.Synced, a.Synced != "", err
}

// Lookup asks LRCLIB for the song by its cleaned names and length, then searches when that
// finds nothing, taking the first result within durationSlack seconds.
func (f *Fetcher) Lookup(ctx context.Context, artist, title string, duration float64) (Answer, error) {
	artist, title = Clean(artist, title)
	q := url.Values{"artist_name": {artist}, "track_name": {title}, "duration": {strconv.Itoa(int(math.Round(duration)))}}
	var r record
	status, err := f.get(ctx, "/api/get?"+q.Encode(), &r)
	switch {
	case err != nil:
		return Answer{}, err
	case status == http.StatusOK:
		return r.answer(), nil
	case status != http.StatusNotFound:
		return Answer{}, fmt.Errorf("lrclib answered %d", status)
	}
	var results []record
	q = url.Values{"artist_name": {artist}, "track_name": {title}}
	if status, err = f.get(ctx, "/api/search?"+q.Encode(), &results); err != nil {
		return Answer{}, err
	}
	if status != http.StatusOK {
		return Answer{}, fmt.Errorf("lrclib search answered %d", status)
	}
	var best *record
	for i, r := range results {
		if math.Abs(r.Duration-duration) > durationSlack {
			continue
		}
		if r.SyncedLyrics != "" || r.PlainLyrics != "" || r.Instrumental {
			if r.SyncedLyrics != "" || r.Instrumental {
				return r.answer(), nil
			}
			if best == nil || best.PlainLyrics == "" {
				best = &results[i]
			}
			continue
		}
		if best == nil {
			best = &results[i]
		}
	}
	if best != nil {
		return best.answer(), nil
	}
	return Answer{}, nil
}

func (f *Fetcher) get(ctx context.Context, path string, into any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.BaseURL+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "encore")
	resp, err := f.Client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("asking lrclib: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
		return 0, fmt.Errorf("reading lrclib's answer: %w", err)
	}
	return resp.StatusCode, nil
}
