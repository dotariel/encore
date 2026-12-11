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
}

// Fetch returns the song's LRC text. found is false when LRCLIB has no synced lyrics for
// it, an answer worth keeping; err is for failures worth retrying.
func (f *Fetcher) Fetch(ctx context.Context, artist, title string, duration float64) (lrc string, found bool, err error) {
	artist, title = Clean(artist, title)
	q := url.Values{"artist_name": {artist}, "track_name": {title}, "duration": {strconv.Itoa(int(math.Round(duration)))}}
	var r record
	status, err := f.get(ctx, "/api/get?"+q.Encode(), &r)
	switch {
	case err != nil:
		return "", false, err
	case status == http.StatusOK:
		if r.Instrumental || r.SyncedLyrics == "" {
			return "", false, nil
		}
		return r.SyncedLyrics, true, nil
	case status != http.StatusNotFound:
		return "", false, fmt.Errorf("lrclib answered %d", status)
	}
	var results []record
	q = url.Values{"artist_name": {artist}, "track_name": {title}}
	if status, err = f.get(ctx, "/api/search?"+q.Encode(), &results); err != nil {
		return "", false, err
	}
	if status != http.StatusOK {
		return "", false, fmt.Errorf("lrclib search answered %d", status)
	}
	for _, r := range results {
		if r.SyncedLyrics != "" && !r.Instrumental && math.Abs(r.Duration-duration) <= durationSlack {
			return r.SyncedLyrics, true, nil
		}
	}
	return "", false, nil
}

func (f *Fetcher) get(ctx context.Context, path string, into any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.BaseURL+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "tapedeck")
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
