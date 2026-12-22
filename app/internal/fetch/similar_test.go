package fetch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"encore/internal/library"
)

const (
	seedRadio = "https://www.youtube.com/watch?v=XFkzRNyygfk&list=RDAMVMXFkzRNyygfk"
	creep     = `{"id":"XFkzRNyygfk","title":"Radiohead - Creep","uploader":"Radiohead"}`
	radio     = creep + `
{"id":"1V_xRb0x9aw","title":"Gorillaz - Clint Eastwood (Official Video)","uploader":"Gorillaz"}
{"id":"gone0000000","title":null,"uploader":null}
{"id":"creepLyrics","title":"Creep (Lyrics)","uploader":"Radiohead"}
{"id":"6Ejga4kJUts","title":"The Cranberries - Zombie (Official Music Video)","uploader":"TheCranberriesTV"}
{"id":"karma000000","title":"Karma Police - Remastered","uploader":"Radiohead - Topic"}
{"id":"zombieAgain","title":"Zombie","uploader":"The Cranberries"}
{"id":"hTWKbfoikeg","title":"Come As You Are","uploader":"Nirvana"}
{"id":"eVTXPUF4Oz4","title":"In The End [Official HD Music Video] - Linkin Park","uploader":"Linkin Park"}
`
)

var creepSeed = library.Track{ID: "XFkzRNyygfk", Artist: "Radiohead", Title: "Creep"}

// fakeRadio answers yt-dlp by link; a link without an answer fails as an unavailable video
// does. asked records the links and args the last command's arguments.
type fakeRadio struct {
	answers map[string]string
	asked   []string
	args    []string
	RunFunc func()
}

func (f *fakeRadio) run(ctx context.Context, _ string, args ...string) ([]byte, []byte, error) {
	link := args[len(args)-1]
	f.asked, f.args = append(f.asked, link), args
	if f.RunFunc != nil {
		f.RunFunc()
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if out, ok := f.answers[link]; ok {
		return []byte(out), nil, nil
	}
	return nil, []byte("ERROR: [youtube] This video is unavailable\n"), errors.New("exit status 1")
}

// beforeEachSimilar is a library holding the seed, and a finder over it; restore puts the
// real commands back.
func beforeEachSimilar(t *testing.T, seed library.Track, answers map[string]string) (f *Finder, fake *fakeRadio, restore func()) {
	fake = &fakeRadio{answers: answers}
	origRun, origLook := runCommand, lookPath
	runCommand = fake.run
	lookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	lib := library.NewLibrary(t.TempDir())
	audio := filepath.Join(t.TempDir(), "a.m4a")
	if err := os.WriteFile(audio, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Add(seed, audio); err != nil {
		t.Fatal(err)
	}
	return NewFinder(lib), fake, func() { runCommand, lookPath = origRun, origLook }
}

func names(found []Candidate) string {
	var out []string
	for _, c := range found {
		out = append(out, c.Name()+" | "+c.Reason+" | "+c.Fetch+" | "+c.LibraryID)
	}
	return strings.Join(out, "\n")
}

func TestSimilarListsTheRadioInOrderWithoutTheSeedOrRepeats(t *testing.T) {
	f, fake, restore := beforeEachSimilar(t, creepSeed, map[string]string{seedRadio: radio})
	defer restore()
	tracks := []library.Track{creepSeed,
		{ID: "Lc0ffee1234", Artist: "Gorillaz", Title: "Clint Eastwood"},
		{ID: "hTWKbfoikeg", Artist: "nirvana", Title: "Renamed By Me"},
		{ID: "other", Artist: "Linkin Park", Title: "Numb"}}

	found, err := f.Similar(context.Background(), creepSeed, tracks, 0)

	want := strings.Join([]string{
		"Gorillaz - Clint Eastwood (Official Video) |  | https://www.youtube.com/watch?v=1V_xRb0x9aw | Lc0ffee1234",
		"The Cranberries - Zombie (Official Music Video) |  | https://www.youtube.com/watch?v=6Ejga4kJUts | ",
		"Radiohead - Karma Police - Remastered | more by Radiohead | https://www.youtube.com/watch?v=karma000000 | ",
		"Nirvana - Come As You Are |  | https://www.youtube.com/watch?v=hTWKbfoikeg | hTWKbfoikeg",
		"Linkin Park - In The End [Official HD Music Video] | artist in library | https://www.youtube.com/watch?v=eVTXPUF4Oz4 | ",
	}, "\n")
	if err != nil || names(found) != want {
		t.Errorf("err %v, got\n%s\nwant\n%s", err, names(found), want)
	}
	if args := strings.Join(fake.args, " "); args != "-q --no-warnings --flat-playlist -I 1:51 --print %(.{id,title,uploader})j "+seedRadio {
		t.Errorf("yt-dlp ran with %s", args)
	}
}

func TestSimilarAsksYoutubeOnceAWeekAndMarksTheLibraryEveryTime(t *testing.T) {
	f, fake, restore := beforeEachSimilar(t, creepSeed, map[string]string{seedRadio: radio})
	defer restore()
	age := func(days int) {
		at := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		if err := os.Chtimes(filepath.Join(f.Library.Dir, "XFkzRNyygfk.radio"), at, at); err != nil {
			t.Fatal(err)
		}
	}

	two, err1 := f.Similar(context.Background(), creepSeed, nil, 2)
	age(6)
	all, err2 := f.Similar(context.Background(), creepSeed, []library.Track{{ID: "1V_xRb0x9aw"}}, 50)
	fresh := len(fake.asked)
	age(8)
	_, err3 := f.Similar(context.Background(), creepSeed, nil, 0)

	if err1 != nil || err2 != nil || err3 != nil || len(two) != 2 || len(all) != 5 {
		t.Fatalf("errs %v %v %v, %d and %d songs", err1, err2, err3, len(two), len(all))
	}
	if two[0].LibraryID != "" || all[0].LibraryID != "1V_xRb0x9aw" {
		t.Errorf("marks %q then %q, want the song marked once the library holds it", two[0].LibraryID, all[0].LibraryID)
	}
	if fresh != 1 || len(fake.asked) != 2 {
		t.Errorf("asked %d times within the week and %d in all, want 1 and 2", fresh, len(fake.asked))
	}
}

func TestSimilarReturnsTwentyUnlessAskedForMoreAndFiftyAtMost(t *testing.T) {
	long := creep
	for i := range 60 {
		long += fmt.Sprintf("\n{\"id\":\"video%06d\",\"title\":\"Song %d\",\"uploader\":\"Band\"}", i, i)
	}
	f, _, restore := beforeEachSimilar(t, creepSeed, map[string]string{seedRadio: long})
	defer restore()

	unset, err1 := f.Similar(context.Background(), creepSeed, nil, 0)
	most, err2 := f.Similar(context.Background(), creepSeed, nil, 80)

	if err1 != nil || err2 != nil || len(unset) != 20 || len(most) != 50 {
		t.Errorf("errs %v %v, %d and %d songs, want 20 and 50", err1, err2, len(unset), len(most))
	}
}

func TestSimilarLeavesOutTheSeedUnderAnotherName(t *testing.T) {
	search := musicSearch("Radio Head Creep")
	testCases := []struct {
		id    string
		asked int
	}{
		{"XFkzRNyygfk", 1},
		{"L0123456789", 2},
	}

	for _, tc := range testCases {
		func() {
			seed := library.Track{ID: tc.id, Artist: "Radio Head", Title: "Creep"}
			f, fake, restore := beforeEachSimilar(t, seed, map[string]string{search: creep, seedRadio: creep + "\n" + `{"id":"hTWKbfoikeg","title":"Come As You Are","uploader":"Nirvana"}`})
			defer restore()
			found, err := f.Similar(context.Background(), seed, nil, 0)
			if err != nil || len(found) != 1 || found[0].Artist != "Nirvana" || len(fake.asked) != tc.asked {
				t.Errorf("%s: err %v, asked %v, found\n%s", tc.id, err, fake.asked, names(found))
			}
		}()
	}
}

func TestSimilarSearchesByNameWhenTheSongHasNoVideo(t *testing.T) {
	search := musicSearch("Radiohead Creep")
	testCases := []struct {
		id   string
		want []string
	}{
		{"1112939256", []string{search, seedRadio}},
		{"L0123456789", []string{search, seedRadio}},
		{"takenDown00", []string{"https://www.youtube.com/watch?v=takenDown00&list=RDAMVMtakenDown00", search, seedRadio}},
	}

	for _, tc := range testCases {
		func() {
			seed := library.Track{ID: tc.id, Artist: "Radiohead", Title: "Creep (Official Video)"}
			f, fake, restore := beforeEachSimilar(t, seed, map[string]string{search: creep, seedRadio: radio})
			defer restore()
			found, err := f.Similar(context.Background(), seed, nil, 0)
			if err != nil || len(found) != 5 || strings.Join(fake.asked, " ") != strings.Join(tc.want, " ") {
				t.Errorf("%s: err %v, %d songs, asked %v, want %v", tc.id, err, len(found), fake.asked, tc.want)
			}
		}()
	}
}

func TestSimilarFailsWithAClearMessageAndSavesNothing(t *testing.T) {
	search := musicSearch("Radiohead Creep")
	unavailable := "yt-dlp: [youtube] This video is unavailable: nothing found"
	testCases := []struct {
		id      string
		answers map[string]string
		want    string
	}{
		{"XFkzRNyygfk", map[string]string{}, unavailable},
		{"L0123456789", map[string]string{search: creep}, unavailable},
		{"XFkzRNyygfk", map[string]string{search: ""}, "YouTube doesn't know Radiohead - Creep: nothing found"},
		{"XFkzRNyygfk", map[string]string{seedRadio: creep}, "YouTube has no songs like Radiohead - Creep"},
	}

	for _, tc := range testCases {
		func() {
			seed := library.Track{ID: tc.id, Artist: "Radiohead", Title: "Creep"}
			f, _, restore := beforeEachSimilar(t, seed, tc.answers)
			defer restore()
			found, err := f.Similar(context.Background(), seed, nil, 0)
			_, _, saved := f.Library.Radio(tc.id)
			if err == nil || err.Error() != tc.want || found != nil || saved {
				t.Errorf("err %v found %v saved %v, want %q", err, found, saved, tc.want)
			}
		}()
	}
}

func TestSimilarSavesNothingForASongDeletedOrRenamedMeanwhile(t *testing.T) {
	testCases := []struct {
		change func(*library.Library) error
	}{
		{func(l *library.Library) error { return l.Delete(creepSeed) }},
		{func(l *library.Library) error { _, err := l.Rename(creepSeed, "Radiohead", "Creep 2"); return err }},
	}

	for i, tc := range testCases {
		func() {
			f, fake, restore := beforeEachSimilar(t, creepSeed, map[string]string{seedRadio: radio})
			defer restore()
			var changeErr error
			fake.RunFunc = func() { changeErr = tc.change(f.Library) }
			found, err := f.Similar(context.Background(), creepSeed, nil, 0)
			_, _, saved := f.Library.Radio(creepSeed.ID)
			if err != nil || changeErr != nil || len(found) != 5 || saved {
				t.Errorf("case %d: errs %v %v, %d songs, saved %v", i, err, changeErr, len(found), saved)
			}
		}()
	}
}

func TestSimilarStopsWhenCanceledAndNamesAMissingTool(t *testing.T) {
	f, fake, restore := beforeEachSimilar(t, creepSeed, map[string]string{})
	defer restore()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, canceled := f.Similar(ctx, creepSeed, nil, 0)
	askedOnce := len(fake.asked)
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	_, missing := f.Similar(context.Background(), creepSeed, nil, 0)

	if !errors.Is(canceled, context.Canceled) || askedOnce != 1 {
		t.Errorf("canceled: err %v after %d requests", canceled, askedOnce)
	}
	if missing == nil || missing.Error() != "yt-dlp not installed: brew install yt-dlp" || len(fake.asked) != 1 {
		t.Errorf("missing tool: err %v", missing)
	}
}
