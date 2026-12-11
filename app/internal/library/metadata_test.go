package library

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func f64(v float64) *float64 { return &v }
func yes() *bool             { v := true; return &v }
func no() *bool              { v := false; return &v }

func TestUpdateTrackKeepsEveryConcurrentChange(t *testing.T) {
	l := beforeEachSong(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.UpdateTrack("a", func(t *Track) error {
				var err error
				t.Tags, err = Retag(t.Tags, []string{"tag-" + string(rune('a'+i))}, nil)
				return err
			})
		}()
	}
	wg.Wait()

	got, _ := l.Get("a")
	if len(got.Tags) != 20 {
		t.Errorf("tags %v, want all 20 writers' tags", got.Tags)
	}
}

func TestRetagNormalizesAndLimits(t *testing.T) {
	got, err := Retag([]string{"party"}, []string{"Deep Work", "#Focus", "+focus"}, []string{"PARTY"})
	_, tooMany := Retag(nil, strings.Fields("a b c d e f g h i j k l m n o p q r s t u"), nil)

	if err != nil || strings.Join(got, ",") != "deep-work,focus" || tooMany == nil {
		t.Errorf("tags %v err %v; 21 tags err %v", got, err, tooMany)
	}
}

func TestOutcomeDrawsTheSkipLine(t *testing.T) {
	testCases := []struct {
		seconds, of float64
		want        string
	}{
		{10, 240, OutcomeSkip},
		{59, 240, OutcomeSkip},
		{61, 240, OutcomePartial},
		{29, 90, OutcomeSkip},
		{31, 90, OutcomePartial},
		{220, 240, OutcomeFull},
		{5, 0, OutcomeSkip},
	}

	for _, tc := range testCases {
		if got := Outcome(tc.seconds, tc.of); got != tc.want {
			t.Errorf("Outcome(%v, %v) = %s, want %s", tc.seconds, tc.of, got, tc.want)
		}
	}
}

func TestListensAreCountedAndCountersRebuildFromHistory(t *testing.T) {
	l := beforeEachSong(t)
	at := time.Date(2026, 12, 1, 22, 0, 0, 0, time.Local)

	l.RecordListen(Listen{ID: "a", At: at, Seconds: 230, Of: 240, By: ByAgent})
	l.RecordListen(Listen{ID: "a", At: at.Add(time.Hour), Seconds: 5, Of: 240})
	counted := l.Stats()["a"]
	os.Remove(filepath.Join(l.Dir, statsFile))
	s := l.Stats()["a"]
	if counted.Plays != 2 {
		t.Errorf("counted %d plays as they happened, want 2", counted.Plays)
	}

	if s.Plays != 2 || s.Full != 1 || s.Skips != 1 || s.ByAgent != 1 || !s.LastSkipped.Equal(at.Add(time.Hour)) {
		t.Errorf("stats %+v", s)
	}
	if h := l.History(); len(h) != 2 || h[0].Hour != 22 || h[1].By != ByPerson {
		t.Errorf("history %+v", h)
	}
}

func TestFilterCombinesFeaturesTagsAndHistory(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	yesterday := now.Add(-24 * time.Hour)
	tracks := []Track{
		{ID: "calm", Artist: "Tycho", Title: "Awake", Tags: []string{"deep-work"}, Year: 2014, Genres: []string{"ambient"},
			Analysis: &Features{V: 2, BPM: 100, BPMConfidence: 0.8, Energy: 0.3, LRA: 5, Mode: "major", Instrumental: yes()}},
		{ID: "loud", Artist: "Van Halen", Title: "Jump", Year: 1984, Liked: yes(), Moods: []string{"energetic"},
			Analysis: &Features{V: 2, BPM: 130, BPMConfidence: 0.8, Energy: 0.9, LRA: 9, Mode: "major", Instrumental: no()}},
		{ID: "hated", Artist: "Nobody", Title: "Bad", Liked: no()},
		{ID: "skipped", Artist: "Abba", Title: "Waterloo", Tags: []string{"deep-work", "instrumental"}},
	}
	stats := map[string]Stat{"skipped": {LastSkipped: &yesterday, LastPlayed: &yesterday}, "loud": {Plays: 9, LastPlayed: &yesterday}}
	testCases := []struct {
		name string
		q    Query
		want string
	}{
		{"everything but disliked", Query{}, "calm,loud,skipped"},
		{"disliked on request", Query{Liked: no()}, "hated"},
		{"focus", Query{Instrumental: yes(), BPMMin: f64(60), BPMMax: f64(115), LRAMax: f64(8)}, "calm"},
		{"tag overrides the measure", Query{Instrumental: yes()}, "calm,skipped"},
		{"not skipped lately", Query{Tags: []string{"Deep Work"}, SkippedWithinDays: 7}, "calm"},
		{"energy and mood", Query{EnergyMin: f64(0.7), Moods: []string{"Energetic"}}, "loud"},
		{"years and genre", Query{YearMax: 2000, Genres: []string{"ambient"}}, ""},
		{"most played first", Query{Sort: "plays", Limit: 1}, "loud"},
		{"played lately", Query{PlayedWithinDays: 2}, "loud,skipped"},
		{"not played lately", Query{NotPlayedWithinDays: 2}, "calm"},
	}

	for _, tc := range testCases {
		tc.q.Now = now
		var ids []string
		for _, tr := range Filter(tracks, stats, tc.q) {
			ids = append(ids, tr.ID)
		}
		if got := strings.Join(ids, ","); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSettingsDefaultsEnvironmentAndPermissions(t *testing.T) {
	l := beforeEachSong(t)
	defaults := l.Settings()

	l.UpdateSettings(func(s *Settings) { s.LastfmKey = "secret"; s.Enrich = yes() })
	info, _ := os.Stat(filepath.Join(l.Dir, settingsFile))
	t.Setenv("ENCORE_LASTFM_KEY", "from-env")
	key, fromEnv := l.Settings().LastfmKeyValue()

	if defaults.EnrichOn() || !defaults.LevelOn() || defaults.Idle() != 30 {
		t.Errorf("defaults: enrich %v level %v idle %d", defaults.EnrichOn(), defaults.LevelOn(), defaults.Idle())
	}
	if info.Mode().Perm() != 0o600 || !l.Settings().EnrichOn() || key != "from-env" || !fromEnv {
		t.Errorf("mode %v enrich %v key %q env %v", info.Mode().Perm(), l.Settings().EnrichOn(), key, fromEnv)
	}
}

func TestAvoidTagsNormalizeAndReplaceTheirOpposite(t *testing.T) {
	testCases := []struct {
		have, add []string
		want      string
	}{
		{nil, []string{"Not: Code Review"}, "not:code-review"},
		{[]string{"debugging"}, []string{"not:debugging"}, "not:debugging"},
		{[]string{"not:debugging", "focus"}, []string{"debugging"}, "debugging,focus"},
		{nil, []string{"not:", "not:not:x"}, ""},
	}

	for _, tc := range testCases {
		got, err := Retag(tc.have, tc.add, nil)
		if err != nil || strings.Join(got, ",") != tc.want {
			t.Errorf("Retag(%v, %v) = %v, %v; want %q", tc.have, tc.add, got, err, tc.want)
		}
	}
}

func TestAskingForAnActivityLeavesOutSongsKeptAwayFromIt(t *testing.T) {
	tracks := []Track{
		{ID: "a", Title: "A", Tags: []string{"debugging", "focus"}},
		{ID: "b", Title: "B", Tags: []string{"focus", "not:debugging"}},
		{ID: "c", Title: "C", Tags: []string{"not:debugging"}},
	}
	testCases := []struct {
		q    Query
		want string
	}{
		{Query{Tags: []string{"debugging"}}, "a"},
		{Query{AnyTags: []string{"debugging", "focus"}}, "a"},
		{Query{Tags: []string{"focus"}}, "a,b"},
		{Query{}, "a,b,c"},
	}

	for _, tc := range testCases {
		var ids []string
		for _, tr := range Filter(tracks, nil, tc.q) {
			ids = append(ids, tr.ID)
		}
		if got := strings.Join(ids, ","); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.q, got, tc.want)
		}
	}
}
