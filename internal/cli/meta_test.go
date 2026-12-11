package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"encore/internal/library"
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
	for _, want := range []string{"level         on", "enrich        off", "visualizer    waveform", "theme         deck-dark", "contact       (none)"} {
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
