package enrich

import (
	"context"
	"net/url"
)

// minLastfmCount drops tags few listeners used.
const minLastfmCount = 10

type lastFM struct {
	base string
	key  string
	c    *client
}

func (l *lastFM) topTags(ctx context.Context, artist, title string) ([]string, error) {
	q := url.Values{"method": {"track.getTopTags"}, "artist": {artist}, "track": {title},
		"api_key": {l.key}, "format": {"json"}, "autocorrect": {"1"}}
	var out struct {
		TopTags struct {
			Tag []struct {
				Name  string `json:"name"`
				Count int    `json:"count"`
			} `json:"tag"`
		} `json:"toptags"`
	}
	status, err := l.c.getJSON(ctx, l.base+"/2.0/?"+q.Encode(), &out)
	if err != nil || status != 200 {
		return nil, failed("last.fm", status, err)
	}
	var tags []string
	for _, t := range out.TopTags.Tag {
		if t.Count >= minLastfmCount {
			tags = append(tags, t.Name)
		}
	}
	return tags, nil
}
