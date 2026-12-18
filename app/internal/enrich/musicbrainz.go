package enrich

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
)

const (
	// minScore is how sure MusicBrainz's search must be of a recording, minArtistScore of an
	// artist found by name alone.
	minScore       = 90
	minArtistScore = 95
	// lengthSlack is how far, in seconds, a recording's length may be from the song's.
	lengthSlack = 5.0
)

type musicBrainz struct {
	base string
	c    *client
}

type mbTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type mbRecording struct {
	ID               string  `json:"id"`
	Disambiguation   string  `json:"disambiguation"`
	Score            int     `json:"score"`
	Length           float64 `json:"length"`
	FirstReleaseDate string  `json:"first-release-date"`
	Releases         []struct {
		Title string `json:"title"`
		Date  string `json:"date"`
	} `json:"releases"`
	ArtistCredit []struct {
		Artist struct {
			ID string `json:"id"`
		} `json:"artist"`
	} `json:"artist-credit"`
	Genres []mbTag `json:"genres"`
	Tags   []mbTag `json:"tags"`
}

type mbFound struct {
	Year  int
	Album string
	Tags  []string
}

// lookup finds the recording and gathers its genres and tags, then its artist's when the
// recording has few of its own.
func (m *musicBrainz) lookup(ctx context.Context, artist, title string, seconds float64) (mbFound, bool, error) {
	// Live recordings and compilations crowd the search for a well-known song, and their
	// years are not the song's, so the first search leaves them out. Releases the search
	// can't classify fall out of it too, so a plain search follows when it finds nothing.
	base := fmt.Sprintf(`recording:"%s" AND artist:"%s"`, escape(title), escape(artist))
	var rec *mbRecording
	for _, q := range []string{base + " AND status:official AND NOT secondarytype:live AND NOT secondarytype:compilation", base} {
		var search struct {
			Recordings []mbRecording `json:"recordings"`
		}
		status, err := m.c.getJSON(ctx, m.base+"/ws/2/recording?fmt=json&limit=15&query="+url.QueryEscape(q), &search)
		if err != nil || status != 200 {
			return mbFound{}, false, failed("musicbrainz search", status, err)
		}
		if rec = earliest(search.Recordings, seconds); rec != nil {
			break
		}
	}
	if rec == nil {
		tags, err := m.artistTags(ctx, artist)
		return mbFound{Tags: tags}, len(tags) > 0, err
	}
	found := mbFound{Year: year(rec.FirstReleaseDate)}
	if len(rec.Releases) > 0 {
		found.Album = rec.Releases[0].Title
	}
	var full mbRecording
	if status, err := m.c.getJSON(ctx, m.base+"/ws/2/recording/"+rec.ID+"?fmt=json&inc=genres+tags+artist-credits", &full); err == nil && status == 200 {
		found.Tags = topTags(full.Genres, full.Tags)
		rec = &full
	}
	if len(found.Tags) < 3 && len(rec.ArtistCredit) > 0 {
		var a struct {
			Genres []mbTag `json:"genres"`
			Tags   []mbTag `json:"tags"`
		}
		if status, err := m.c.getJSON(ctx, m.base+"/ws/2/artist/"+rec.ArtistCredit[0].Artist.ID+"?fmt=json&inc=genres+tags", &a); err == nil && status == 200 {
			found.Tags = append(found.Tags, topTags(a.Genres, a.Tags)...)
		}
	}
	return found, true, nil
}

// artistTags finds the artist by name and returns their genres and tags, for a song whose
// recording could not be told apart from its other versions.
func (m *musicBrainz) artistTags(ctx context.Context, artist string) ([]string, error) {
	id, err := m.findArtist(ctx, artist)
	if id == "" || err != nil {
		return nil, err
	}
	var a struct {
		Genres []mbTag `json:"genres"`
		Tags   []mbTag `json:"tags"`
	}
	status, err := m.c.getJSON(ctx, m.base+"/ws/2/artist/"+id+"?fmt=json&inc=genres+tags", &a)
	if err != nil || status != 200 {
		return nil, failed("musicbrainz artist", status, err)
	}
	return topTags(a.Genres, a.Tags), nil
}

// findArtist returns the MBID of the artist by that name, or "" when no artist scores
// minArtistScore.
func (m *musicBrainz) findArtist(ctx context.Context, artist string) (string, error) {
	var search struct {
		Artists []struct {
			ID    string `json:"id"`
			Score int    `json:"score"`
		} `json:"artists"`
	}
	q := fmt.Sprintf(`artist:"%s"`, escape(artist))
	status, err := m.c.getJSON(ctx, m.base+"/ws/2/artist?fmt=json&limit=1&query="+url.QueryEscape(q), &search)
	switch {
	case status == 404:
		return "", nil
	case err != nil || status != 200:
		return "", failed("musicbrainz artist search", status, err)
	}
	if len(search.Artists) == 0 || search.Artists[0].Score < minArtistScore {
		return "", nil
	}
	return search.Artists[0].ID, nil
}

// earliest is the close match released first: later ones are remasters and reissues. A
// recording with a disambiguation ("2002 5.1 mix", "live, 1981") is a version, not the song.
func earliest(recs []mbRecording, seconds float64) *mbRecording {
	var best *mbRecording
	for i, r := range recs {
		if r.Score < minScore || r.Disambiguation != "" ||
			(seconds != 0 && (r.Length == 0 || math.Abs(r.Length/1000-seconds) > lengthSlack)) {
			continue
		}
		if y := year(r.FirstReleaseDate); best == nil || (y > 0 && (year(best.FirstReleaseDate) == 0 || y < year(best.FirstReleaseDate))) {
			best = &recs[i]
		}
	}
	return best
}

func topTags(lists ...[]mbTag) []string {
	var all []mbTag
	for _, l := range lists {
		all = append(all, l...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Count > all[j].Count })
	var out []string
	for _, t := range all {
		if t.Count > 0 {
			out = append(out, t.Name)
		}
	}
	return out
}

func year(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

// escape guards Lucene's special characters in a MusicBrainz query.
func escape(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		switch r {
		case '"', '\\':
			out = append(out, '\\', r)
		default:
			out = append(out, r)
		}
	}
	return string(out)
}

func failed(what string, status int, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return fmt.Errorf("%s answered %d", what, status)
}
