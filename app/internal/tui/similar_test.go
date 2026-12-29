package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"encore/internal/fetch"
	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type fakeSimilar struct {
	SimilarFunc func(seed library.Track) ([]fetch.Candidate, error)
}

func (f fakeSimilar) Similar(_ context.Context, seed library.Track, _ []library.Track, _ int) ([]fetch.Candidate, error) {
	return f.SimilarFunc(seed)
}

// beforeEachSimilar builds the three-song model with a finder that answers two songs to
// download and Cher's Believe, which the library holds. Fetching saves each request as a song
// and records it in fetched; seeds records every song looked up.
func beforeEachSimilar(t *testing.T) (m *Model, fetched, seeds *[]string) {
	m, _, f := beforeEach(t)
	fetched, seeds = &[]string{}, &[]string{}
	m.UseSimilar(fakeSimilar{SimilarFunc: func(seed library.Track) ([]fetch.Candidate, error) {
		*seeds = append(*seeds, seed.ID)
		return []fetch.Candidate{
			{Artist: "Donna Summer", Title: "Hot Stuff", Fetch: "Donna Summer - Hot Stuff", Reason: "more by Donna Summer"},
			{Artist: "Cher", Title: "Believe", Fetch: "Cher - Believe", LibraryID: "c"},
			{Artist: "Earth, Wind & Fire", Title: "September", Fetch: "https://www.youtube.com/watch?v=september"},
		}, nil
	}})
	f.FetchFunc = func(_ context.Context, input string) (library.Track, error) {
		*fetched = append(*fetched, input)
		id := map[string]string{"Donna Summer - Hot Stuff": "d", "https://www.youtube.com/watch?v=september": "e"}[input]
		artist, title, _ := strings.Cut(map[string]string{"d": "Donna Summer - Hot Stuff", "e": "Earth, Wind & Fire - September"}[id], " - ")
		writeTrack(t, m.lib.Dir, id, artist, title)
		return library.Track{ID: id, Artist: artist, Title: title}, nil
	}
	return m, fetched, seeds
}

// runAll runs cmd and every command it leads to, including each of a tea.Sequence, whose
// message type bubbletea does not export.
func runAll(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(cmd) {
		for i := range v.Len() {
			runAll(m, v.Index(i).Interface().(tea.Cmd))
		}
		return
	}
	_, next := m.Update(msg)
	runAll(m, next)
}

func TestSFindsSongsLikeTheSelectedOneAndEnterDownloadsTheTickedInOrder(t *testing.T) {
	m, fetched, seeds := beforeEachSimilar(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	cmd := press(m, "j", "S")
	finding := m.status
	runAll(m, cmd)
	open := ansi.Strip(m.View())
	press(m, "space", "j", "space", "j", "space")
	runAll(m, press(m, "enter"))

	if finding != "Finding songs like Blondie - Call Me…" || strings.Join(*seeds, ",") != "b" {
		t.Errorf("status %q, seeds %v", finding, *seeds)
	}
	for _, want := range []string{"Songs like Blondie - Call Me", "3 songs, 1 in your library", "[ ] Donna Summer - Hot Stuff  more by Donna Summer", "[·] Cher - Believe  in library"} {
		if !strings.Contains(open, want) {
			t.Errorf("checklist lacks %q:\n%s", want, open)
		}
	}
	if _, row, ok := strings.Cut(open, "[ ] Earth, Wind & Fire - September"); !ok || strings.TrimSpace(strings.Split(row, "│")[0]) != "" {
		t.Errorf("want September with no reason:\n%s", open)
	}
	if strings.Join(*fetched, ",") != "Donna Summer - Hot Stuff,https://www.youtube.com/watch?v=september" {
		t.Errorf("fetched %v, want Hot Stuff then September, never Believe", *fetched)
	}
	upNext := m.state.Queue.UpNext
	if m.mode != normal || len(upNext) != 2 || upNext[0].ID != "d" || upNext[1].ID != "e" {
		t.Errorf("mode %v, up next %+v", m.mode, upNext)
	}
	if !strings.Contains(m.status, "Added Earth, Wind & Fire - September to the end of the queue") {
		t.Errorf("status %q", m.status)
	}
}

func TestSUsesThePlayingSongWhileTheListIsHidden(t *testing.T) {
	m, _, seeds := beforeEachSimilar(t)

	runAll(m, press(m, "enter", "G", "b", "S"))

	if strings.Join(*seeds, ",") != "a" {
		t.Errorf("looked up %v, want the playing song a", *seeds)
	}
}

func TestATicksEverySongTheLibraryLacks(t *testing.T) {
	m, fetched, _ := beforeEachSimilar(t)

	runAll(m, press(m, "S"))
	runAll(m, press(m, "a", "enter"))

	if strings.Join(*fetched, ",") != "Donna Summer - Hot Stuff,https://www.youtube.com/watch?v=september" {
		t.Errorf("fetched %v", *fetched)
	}
}

func TestNothingIsFetchedOnEscAnEmptyEnterOrNoSong(t *testing.T) {
	m, fetched, seeds := beforeEachSimilar(t)

	runAll(m, press(m, "S"))
	press(m, "space", "esc")
	afterEsc := m.mode
	runAll(m, press(m, "S"))
	emptyEnter := press(m, "enter")
	emptyStatus := m.status
	press(m, "/")
	typeText(m, "zzz")
	press(m, "enter")
	noSong := press(m, "S")

	if afterEsc != normal || emptyEnter != nil || emptyStatus != "" || m.mode != normal || len(*fetched) != 0 {
		t.Errorf("after esc %v, empty enter cmd %v status %q, fetched %v", afterEsc, emptyEnter != nil, emptyStatus, *fetched)
	}
	if noSong != nil || len(*seeds) != 2 {
		t.Errorf("S with no song looked up %v", *seeds)
	}
}

func TestSongsInTheLibraryCannotBeTickedAndAnAllKnownListSaysSo(t *testing.T) {
	m, fetched, _ := beforeEachSimilar(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.UseSimilar(fakeSimilar{SimilarFunc: func(library.Track) ([]fetch.Candidate, error) {
		return []fetch.Candidate{{Artist: "Cher", Title: "Believe", Fetch: "Cher - Believe", LibraryID: "c"}}, nil
	}})

	runAll(m, press(m, "S"))
	view := ansi.Strip(m.View())
	runAll(m, press(m, "space", "a", "enter"))

	if !strings.Contains(view, "All of these are in your library already") || len(*fetched) != 0 {
		t.Errorf("fetched %v; view:\n%s", *fetched, view)
	}
}

func TestAFailedLookupAlertsAndOpensNothing(t *testing.T) {
	m, _, _ := beforeEachSimilar(t)
	m.UseSimilar(fakeSimilar{SimilarFunc: func(library.Track) ([]fetch.Candidate, error) {
		return nil, errors.New(`YouTube doesn't know Abba - Waterloo`)
	}})

	runAll(m, press(m, "S"))

	if m.mode != normal || m.status != `Couldn't find songs like Abba - Waterloo: YouTube doesn't know Abba - Waterloo` {
		t.Errorf("mode %v status %q", m.mode, m.status)
	}
}

func TestAFailedDownloadDoesNotStopTheRest(t *testing.T) {
	m, fetched, _ := beforeEachSimilar(t)
	m.fetcher = fakeFetcher{FetchFunc: func(ctx context.Context, input string) (library.Track, error) {
		*fetched = append(*fetched, input)
		if strings.HasPrefix(input, "Donna") {
			return library.Track{}, errors.New("no match")
		}
		writeTrack(t, m.lib.Dir, "e", "Earth, Wind & Fire", "September")
		return library.Track{ID: "e", Artist: "Earth, Wind & Fire", Title: "September"}, nil
	}}

	runAll(m, press(m, "S"))
	runAll(m, press(m, "a", "enter"))

	if len(*fetched) != 2 || len(m.state.Queue.UpNext) != 1 || m.state.Queue.UpNext[0].ID != "e" {
		t.Errorf("fetched %v, up next %+v", *fetched, m.state.Queue.UpNext)
	}
}

func TestAFailedDownloadIsNamedByItsSongNotItsLink(t *testing.T) {
	m, _, _ := beforeEachSimilar(t)
	m.fetcher = fakeFetcher{FetchFunc: func(context.Context, string) (library.Track, error) {
		return library.Track{}, errors.New("no match")
	}}

	runAll(m, press(m, "S"))
	runAll(m, press(m, "G", "j", "j", "space", "enter"))

	if m.status != "Couldn't add Earth, Wind & Fire - September: no match" || len(m.fetching) != 0 {
		t.Errorf("status %q, still fetching %v", m.status, m.fetching)
	}
}

func TestResultsWaitWhileAnotherBoxIsOpen(t *testing.T) {
	m, _, _ := beforeEachSimilar(t)

	cmd := press(m, "S")
	press(m, "?")
	runAll(m, cmd)

	if m.mode != helping || m.status != "Songs like Abba - Waterloo are ready: press S again" {
		t.Errorf("mode %v status %q", m.mode, m.status)
	}
}

func TestSInTheQueueUsesTheHighlightedComingSongOrThePlayingOne(t *testing.T) {
	m, _, seeds := beforeEachSimilar(t)
	press(m, "enter", "G", "e", "u")

	runAll(m, press(m, "S"))
	press(m, "esc", "u", "k")
	runAll(m, press(m, "S"))
	press(m, "esc", "u", "E")
	runAll(m, press(m, "S"))

	if strings.Join(*seeds, ",") != "c,a,a" {
		t.Errorf("looked up %v, want the coming Believe, then the playing Waterloo twice", *seeds)
	}
}
