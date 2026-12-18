package enrich

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	// radioArtists and radioPerArtist size ListenBrainz's radio: the seed artist and up to
	// radioArtists similar ones, radioPerArtist recordings each.
	radioArtists   = 8
	radioPerArtist = 3
)

type listenBrainz struct {
	base string
	c    *client
}

type lbRadioPick struct {
	RecordingMBID string `json:"recording_mbid"`
	Listens       int    `json:"total_listen_count"`
}

type lbTag struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type lbRecording struct {
	Artist struct {
		Name string `json:"name"`
	} `json:"artist"`
	Recording struct {
		Name             string `json:"name"`
		FirstReleaseDate string `json:"first_release_date"`
		URLRels          []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"url_rels"`
	} `json:"recording"`
	Release struct {
		Year int `json:"year"`
	} `json:"release"`
	Tag struct {
		Artist       []lbTag `json:"artist"`
		Recording    []lbTag `json:"recording"`
		ReleaseGroup []lbTag `json:"release_group"`
	} `json:"tag"`
}

// radio returns recordings by the artist and by similar artists, across every popularity, most
// listened first: the answer is a map, so without the sort a lookup's result would vary run to run.
func (l *listenBrainz) radio(ctx context.Context, artistMBID string) ([]lbRadioPick, error) {
	q := url.Values{"mode": {"easy"}, "max_similar_artists": {strconv.Itoa(radioArtists)},
		"max_recordings_per_artist": {strconv.Itoa(radioPerArtist)}, "pop_begin": {"0"}, "pop_end": {"100"}}
	var byArtist map[string][]lbRadioPick
	status, err := l.c.getJSON(ctx, l.base+"/1/lb-radio/artist/"+url.PathEscape(artistMBID)+"?"+q.Encode(), &byArtist)
	if err != nil || status != 200 {
		return nil, failed("listenbrainz radio", status, err)
	}
	var picks []lbRadioPick
	for _, p := range byArtist {
		picks = append(picks, p...)
	}
	slices.SortFunc(picks, func(a, b lbRadioPick) int {
		if a.Listens != b.Listens {
			return b.Listens - a.Listens
		}
		return strings.Compare(a.RecordingMBID, b.RecordingMBID)
	})
	return picks, nil
}

// recordings looks every recording up in one request, keyed by MBID.
func (l *listenBrainz) recordings(ctx context.Context, mbids []string) (map[string]lbRecording, error) {
	q := url.Values{"recording_mbids": {strings.Join(mbids, ",")}, "inc": {"artist release tag"}}
	var out map[string]lbRecording
	status, err := l.c.getJSON(ctx, l.base+"/1/metadata/recording/?"+q.Encode(), &out)
	if err != nil || status != 200 {
		return nil, failed("listenbrainz metadata", status, err)
	}
	return out, nil
}
