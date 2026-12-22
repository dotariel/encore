package cli

import (
	"context"
	"errors"
	"testing"

	"encore/internal/fetch"
	"encore/internal/library"
	"encore/internal/tui"
)

type fakeSimilar struct {
	SimilarFunc func(seed library.Track) ([]fetch.Candidate, error)
}

func (f fakeSimilar) Similar(_ context.Context, seed library.Track, _ []library.Track, _ int) ([]fetch.Candidate, error) {
	return f.SimilarFunc(seed)
}

// beforeEachSimilar is beforeEach with similar answering every lookup.
func beforeEachSimilar(t *testing.T, similar func(seed library.Track) ([]fetch.Candidate, error)) {
	beforeEach(t)
	original := newSimilar
	newSimilar = func(*library.Library) tui.SimilarFinder { return fakeSimilar{SimilarFunc: similar} }
	t.Cleanup(func() { newSimilar = original })
}

func TestSimilarPrintsTheRankedSongsAndHowToAddEach(t *testing.T) {
	beforeEachSimilar(t, func(seed library.Track) ([]fetch.Candidate, error) {
		if seed.ID != "bbbbbbbbbbb" {
			t.Errorf("seed %s", seed.ID)
		}
		return []fetch.Candidate{
			{Artist: "Shakira", Title: "Hips Don't Lie", Reason: "more by Shakira", Fetch: "https://www.youtube.com/watch?v=hips"},
			{Artist: "Kenny Loggins", Title: "Danger Zone", LibraryID: "aaaaaaaaaaa"},
		}, nil
	})

	r := runCLI("", "similar", "dai", "dai")

	want := "Songs like Shakira - Dai Dai:\n" +
		"  1. Shakira - Hips Don't Lie  (more by Shakira)\n     encore add https://www.youtube.com/watch?v=hips\n" +
		"  2. Kenny Loggins - Danger Zone\n     in the library (aaaaaaaaaaa)\n"
	if r.code != 0 || r.out != want {
		t.Errorf("code %d, out:\n%s\nwant:\n%s", r.code, r.out, want)
	}
}

func TestSimilarReportsALookupFailure(t *testing.T) {
	beforeEachSimilar(t, func(library.Track) ([]fetch.Candidate, error) {
		return nil, errors.New("YouTube has no songs like Shakira - Dai Dai")
	})

	r := runCLI("", "similar", "shakira")
	none := runCLI("", "similar")

	if r.code != 1 || r.err != "YouTube has no songs like Shakira - Dai Dai\n" || r.out != "" {
		t.Errorf("code %d out %q err %q", r.code, r.out, r.err)
	}
	if none.code != 1 || none.err != "similar needs a song number, id or text\n" {
		t.Errorf("no song: code %d err %q", none.code, none.err)
	}
}
