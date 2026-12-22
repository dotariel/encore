package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"encore/internal/library"
	"encore/internal/lyrics"
	"encore/internal/server"
)

func TestListFiltersAndShowsDetails(t *testing.T) {
	lib, _ := beforeEach(t)
	l := library.NewLibrary(lib)
	instrumental := true
	l.UpdateTrack("aaaaaaaaaaa", func(tr *library.Track) error {
		tr.Tags = []string{"focus"}
		tr.Analysis = &library.Features{V: 2, BPM: 100, BPMConfidence: 0.9, Energy: 0.3, Key: "C", Mode: "major", Instrumental: &instrumental}
		return nil
	})

	r := runCLI("", "list", "--tag", "focus", "--bpm", "90-110", "--instrumental", "--long")
	none := runCLI("", "list", "--energy", "0.9-")
	bad := runCLI("", "list", "--bpm", "fast")

	if r.code != 0 || !strings.Contains(r.out, "1. Kenny Loggins - Danger Zone") || strings.Contains(r.out, "Shakira") ||
		!strings.Contains(r.out, "100 bpm · energy 0.30 · C major · instrumental · #focus") {
		t.Errorf("filtered list: %q", r.out)
	}
	if none.out != "No songs.\n" || bad.code != 1 || !strings.Contains(bad.err, "not a range") {
		t.Errorf("none %q; bad %d %q", none.out, bad.code, bad.err)
	}
}

func TestTagLikeAndDescribeChangeASong(t *testing.T) {
	lib, _ := beforeEach(t)

	runCLI("", "tag", "danger", "zone", "+Deep Work", "+focus")
	runCLI("", "tag", "1", "-focus")
	runCLI("", "like", "shakira")
	runCLI("", "dislike", "1")
	runCLI("", "describe", "1", "starts", "with", "a", "jet")

	l := library.NewLibrary(lib)
	a, _ := l.Get("aaaaaaaaaaa")
	b, _ := l.Get("bbbbbbbbbbb")
	if strings.Join(a.Tags, ",") != "deep-work" || a.Liked == nil || *a.Liked || a.Description != "starts with a jet" {
		t.Errorf("a %+v", a)
	}
	if b.Liked == nil || !*b.Liked {
		t.Errorf("b liked %v", b.Liked)
	}
	if off := runCLI("", "like", "--off", "shakira"); off.code != 0 {
		t.Errorf("like --off: %q", off.err)
	}
	if b, _ = l.Get("bbbbbbbbbbb"); b.Liked != nil {
		t.Errorf("like --off left %v", *b.Liked)
	}
}

func TestShelfPlacesASongAndEmptyClearsIt(t *testing.T) {
	lib, _ := beforeEach(t)

	placed := runCLI("", "shelf", "danger zone", "80s & classics")
	a, _ := library.NewLibrary(lib).Get("aaaaaaaaaaa")
	cleared := runCLI("", "shelf", "danger zone", "")
	after, _ := library.NewLibrary(lib).Get("aaaaaaaaaaa")
	missing := runCLI("", "shelf", "danger zone")

	if a.Shelf != "80s & classics" || !strings.Contains(placed.out, "shelf: 80s & classics") {
		t.Errorf("shelf %q, printed %q", a.Shelf, placed.out)
	}
	if cleared.code != 0 || after.Shelf != "" || missing.code == 0 {
		t.Errorf("cleared %d %q, no name given %d", cleared.code, after.Shelf, missing.code)
	}
}

type fakeEnricher struct {
	SaveFunc func(t library.Track) (library.Track, error)
}

func (f fakeEnricher) Save(_ context.Context, _ *library.Library, t library.Track) (library.Track, error) {
	return f.SaveFunc(t)
}

func TestEnrichRunsOnceAndTurnsTheBackgroundOnAndOff(t *testing.T) {
	lib, _ := beforeEach(t)
	l := library.NewLibrary(lib)
	original := newEnricher
	defer func() { newEnricher = original }()
	newEnricher = func(library.Settings) server.Enricher {
		return fakeEnricher{SaveFunc: func(tr library.Track) (library.Track, error) {
			if tr.ID == "bbbbbbbbbbb" {
				return tr, errors.New("offline")
			}
			return l.UpdateTrack(tr.ID, func(t *library.Track) error { t.Genres = []string{"rock"}; t.Enriched = "2026-12-10"; return nil })
		}}
	}

	once := runCLI("", "enrich")
	on := runCLI("", "enrich", "--on")

	if once.code != 0 || !strings.Contains(once.out, "Looked up 1 songs.") || !strings.Contains(once.out, "Shakira - Dai Dai: offline") {
		t.Errorf("enrich: %q", once.out)
	}
	if on.code != 0 || !l.Settings().EnrichOn() {
		t.Errorf("enrich --on: %q, on %v", on.out, l.Settings().EnrichOn())
	}
}

func TestConfigListsSetsAndRefuses(t *testing.T) {
	lib, _ := beforeEach(t)

	set := runCLI("", "config", "idle_minutes", "60")
	key := runCLI("", "config", "lastfm_key", "abcdef1234")
	all := runCLI("", "config")
	badName := runCLI("", "config", "volume", "3")
	badValue := runCLI("", "config", "enrich", "maybe")

	if set.out != "idle_minutes 60\n" || key.out != "lastfm_key ••••1234\n" {
		t.Errorf("set %q key %q", set.out, key.out)
	}
	for _, want := range []string{"level         on", "enrich        off", "visualizer    waveform", "theme         encore", "contact       (none)"} {
		if !strings.Contains(all.out, want) {
			t.Errorf("config lacks %q:\n%s", want, all.out)
		}
	}
	if badName.code != 1 || !strings.Contains(badName.err, "settings are") || badValue.code != 1 || !strings.Contains(badValue.err, "on or off") {
		t.Errorf("bad name %q; bad value %q", badName.err, badValue.err)
	}
	if library.NewLibrary(lib).Settings().Idle() != 60 {
		t.Error("idle_minutes not saved")
	}
}

type fakeLooker struct {
	LookupFunc func(title string) (lyrics.Answer, error)
}

func (f fakeLooker) Lookup(_ context.Context, _, title string, _ float64) (lyrics.Answer, error) {
	return f.LookupFunc(title)
}

func TestLyricsPrintsTheWordsAndCachesThem(t *testing.T) {
	lib, _ := beforeEach(t)
	original := lyricsLooker
	defer func() { lyricsLooker = original }()
	asked := 0
	lyricsLooker = fakeLooker{LookupFunc: func(title string) (lyrics.Answer, error) {
		asked++
		if title == "Dai Dai" {
			return lyrics.Answer{Plain: "Oh, yeah\noh, yeah"}, nil
		}
		return lyrics.Answer{Synced: "[ar:Kenny]\n[00:05.00]Revvin' up your engine\n[00:08.00]Listen to her howlin' roar"}, nil
	}}

	words := runCLI("", "lyrics", "danger")
	again := runCLI("", "lyrics", "1", "--synced")
	plain := runCLI("", "lyrics", "shakira")
	plainSynced := runCLI("", "lyrics", "shakira", "--synced")

	if words.out != "Revvin' up your engine\nListen to her howlin' roar\n" || !strings.HasPrefix(again.out, "[ar:Kenny]") || asked != 2 {
		t.Errorf("words %q again %q asked %d", words.out, again.out, asked)
	}
	if plain.out != "Oh, yeah\noh, yeah\n" || plainSynced.code != 1 || !strings.Contains(plainSynced.err, "without timings only") {
		t.Errorf("plain %q; plain --synced %d %q", plain.out, plainSynced.code, plainSynced.err)
	}
	if _, ok := library.NewLibrary(lib).PlainLyrics("bbbbbbbbbbb"); !ok {
		t.Error("plain lyrics were not kept")
	}
}

func TestAgentsListsSessionsAndTheLog(t *testing.T) {
	lib, _ := beforeEach(t)
	l := library.NewLibrary(lib)
	empty := runCLI("", "agents")
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local)
	l.RecordAgent(library.AgentEvent{At: at, Session: "s", Kind: library.AgentConnect, Client: "claude-code", Folder: "~/git/pay"})
	l.RecordAgent(library.AgentEvent{At: at.Add(time.Minute), Session: "s", Kind: library.AgentCall, Client: "claude-code", Summary: "playing Jump"})
	l.RecordAgent(library.AgentEvent{At: at.Add(2 * time.Minute), Session: "s", Kind: library.AgentDisconnect})
	original := timeNow
	defer func() { timeNow = original }()
	timeNow = func() time.Time { return at.Add(time.Hour) }

	sessions := runCLI("", "agents")
	log := runCLI("", "agents", "--log")

	if !strings.Contains(empty.out, "No agent has connected yet") {
		t.Errorf("empty %q", empty.out)
	}
	if sessions.out != "claude-code · left · active 58m ago · 1 calls · ~/git/pay\n    playing Jump\n" {
		t.Errorf("sessions %q", sessions.out)
	}
	if !strings.Contains(log.out, "Dec 11 09:00:00  claude-code           connected from ~/git/pay") || !strings.Contains(log.out, "09:01:00  claude-code           playing Jump") || !strings.Contains(log.out, "left") {
		t.Errorf("log %q", log.out)
	}
}
