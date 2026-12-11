package tui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tapedeck/internal/library"
	"tapedeck/internal/player"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type fakePlayer struct {
	PlayFunc    func(path string, duration float64) error
	SeekFunc    func(delta float64) error
	SamplesFunc func(count int) []float64
	played      []string
	seeks       []float64
	state       player.State
	volume      float64
	stopped     int
	toggles     int
	done        chan struct{}
}

func (f *fakePlayer) Play(path string, duration float64) error {
	f.played = append(f.played, filepath.Base(path))
	if f.PlayFunc != nil {
		if err := f.PlayFunc(path, duration); err != nil {
			return err
		}
	}
	f.state = player.Playing
	return nil
}

func (f *fakePlayer) TogglePause() { f.toggles++ }

func (f *fakePlayer) Seek(delta float64) error {
	f.seeks = append(f.seeks, delta)
	if f.SeekFunc != nil {
		return f.SeekFunc(delta)
	}
	return nil
}

func (f *fakePlayer) ChangeVolume(delta float64) float64 {
	f.volume += delta
	return f.volume
}

func (f *fakePlayer) Volume() float64 { return f.volume }

func (f *fakePlayer) Stop() {
	f.stopped++
	f.state = player.Stopped
}

func (f *fakePlayer) State() player.State { return f.state }

func (f *fakePlayer) Position() float64 { return 30 }

func (f *fakePlayer) Samples(count int) []float64 {
	if f.SamplesFunc != nil {
		return f.SamplesFunc(count)
	}
	return nil
}

func (f *fakePlayer) Done() <-chan struct{} { return f.done }

type fakeFetcher struct {
	FetchFunc func(ctx context.Context, input string) (library.Track, error)
}

func (f fakeFetcher) Fetch(ctx context.Context, input string) (library.Track, error) {
	return f.FetchFunc(ctx, input)
}

func writeTrack(t *testing.T, dir, id, artist, title string) {
	meta, _ := json.Marshal(library.Track{ID: id, Artist: artist, Title: title, Duration: 200})
	if err := os.WriteFile(filepath.Join(dir, id+".json"), meta, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".m4a"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// beforeEach builds a model over three songs, sorted a, b, c, with a leaf cache holding one more.
func beforeEach(t *testing.T) (*Model, *fakePlayer, *fakeFetcher) {
	dir, leafDir := t.TempDir(), t.TempDir()
	writeTrack(t, dir, "a", "Abba", "Waterloo")
	writeTrack(t, dir, "b", "Blondie", "Call Me")
	writeTrack(t, dir, "c", "Cher", "Believe")
	writeTrack(t, leafDir, "z", "Zappa", "Peaches")
	p := &fakePlayer{volume: 0.5, done: make(chan struct{})}
	f := &fakeFetcher{FetchFunc: func(context.Context, string) (library.Track, error) {
		return library.Track{}, errors.New("unexpected fetch")
	}}
	m := New(library.NewLibrary(dir), library.NewLibrary(leafDir), p, f)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	return m, p, f
}

func press(m *Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "backspace":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func typeText(m *Model, text string) {
	for _, r := range text {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	m.Update(cmd())
}

func TestEnterPlaysTheSelectedSongAndShowsIt(t *testing.T) {
	m, p, _ := beforeEach(t)

	press(m, "j", "enter")

	if strings.Join(p.played, ",") != "b.m4a" {
		t.Errorf("played %v, want b.m4a", p.played)
	}
	view := m.View()
	for _, want := range []string{"Call Me", "Blondie", "0:30", "-2:50", "vol 50%", "❚❚"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
}

func TestPlaybackKeysReachThePlayer(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "enter")

	press(m, "space", "left", "right", "H", "L", "+", "-", "-")

	if p.toggles != 1 {
		t.Errorf("toggles = %d, want 1", p.toggles)
	}
	want := []float64{-5, 5, -30, 30}
	if len(p.seeks) != len(want) {
		t.Fatalf("seeks = %v, want %v", p.seeks, want)
	}
	for i := range want {
		if p.seeks[i] != want[i] {
			t.Errorf("seek %d = %v, want %v", i, p.seeks[i], want[i])
		}
	}
	if p.volume < 0.39 || p.volume > 0.41 {
		t.Errorf("volume = %v, want 0.4", p.volume)
	}
}

func TestNextAndPreviousWrapAroundTheList(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "G", "enter")

	press(m, "n", "p", "p")

	if strings.Join(p.played, ",") != "c.m4a,a.m4a,c.m4a,b.m4a" {
		t.Errorf("played %v", p.played)
	}
	if m.selected().ID != "b" {
		t.Errorf("cursor on %s, want b", m.selected().ID)
	}
}

func TestFinishedSongPlaysTheNextOne(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "enter")

	m.Update(doneMsg{})

	if strings.Join(p.played, ",") != "a.m4a,b.m4a" {
		t.Errorf("played %v, want a then b", p.played)
	}
}

func TestShuffleNeverRepeatsTheCurrentSong(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "enter", "s")

	for range 30 {
		before := m.playing.ID
		m.Update(doneMsg{})
		if m.playing.ID == before {
			t.Fatalf("shuffle replayed %s", before)
		}
	}
	if !strings.Contains(m.View(), "shuffle") || len(p.played) != 31 {
		t.Errorf("played %d songs; view:\n%s", len(p.played), m.View())
	}
}

func TestFilterNarrowsTheListAndEscClearsIt(t *testing.T) {
	m, p, _ := beforeEach(t)

	press(m, "/")
	typeText(m, "CHER")
	press(m, "enter", "enter")

	if len(m.visible) != 1 || m.visible[0].ID != "c" {
		t.Errorf("visible = %v, want c only", m.visible)
	}
	if strings.Join(p.played, ",") != "c.m4a" {
		t.Errorf("played %v, want c.m4a", p.played)
	}
	press(m, "esc")
	if len(m.visible) != 3 || m.filter != "" {
		t.Errorf("after esc visible %d filter %q", len(m.visible), m.filter)
	}
}

func TestFilterMatchingNothingSaysSo(t *testing.T) {
	m, _, _ := beforeEach(t)

	press(m, "/")
	typeText(m, "zzz")

	if len(m.visible) != 0 || !strings.Contains(m.View(), "Nothing matches") {
		t.Errorf("visible %d; view:\n%s", len(m.visible), m.View())
	}
}

func TestAddFetchesInTheBackgroundThenPlaysTheSong(t *testing.T) {
	m, p, f := beforeEach(t)
	f.FetchFunc = func(_ context.Context, input string) (library.Track, error) {
		if input != "donna summer" {
			t.Errorf("fetched %q", input)
		}
		writeTrack(t, m.lib.Dir, "d", "Donna Summer", "Hot Stuff")
		return library.Track{ID: "d", Artist: "Donna Summer", Title: "Hot Stuff"}, nil
	}

	press(m, "a")
	typeText(m, "donna summer")
	cmd := press(m, "enter")
	finding := m.View()
	run(m, cmd)

	if !strings.Contains(finding, "finding 1…") {
		t.Errorf("view while fetching lacks the count:\n%s", finding)
	}
	if len(m.tracks) != 4 || m.selected().ID != "d" {
		t.Errorf("tracks %d, selected %s", len(m.tracks), m.selected().ID)
	}
	if strings.Join(p.played, ",") != "d.m4a" || !strings.Contains(m.status, "Added Donna Summer - Hot Stuff") {
		t.Errorf("played %v, status %q", p.played, m.status)
	}
}

func TestFailedAddShowsTheReason(t *testing.T) {
	m, p, f := beforeEach(t)
	f.FetchFunc = func(context.Context, string) (library.Track, error) {
		return library.Track{}, errors.New("yt-dlp: Video unavailable")
	}

	press(m, "a")
	typeText(m, "nope")
	run(m, press(m, "enter"))

	if len(p.played) != 0 || !strings.Contains(m.View(), "Couldn't add nope: yt-dlp: Video unavailable") {
		t.Errorf("played %v; view:\n%s", p.played, m.View())
	}
}

func TestDeleteAsksFirstAndStopsThePlayingSong(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "enter", "d")

	if !strings.Contains(m.View(), "Delete Abba - Waterloo from the library? y/n") {
		t.Fatalf("no confirmation:\n%s", m.View())
	}
	press(m, "y")

	if m.lib.Has("a") || len(m.tracks) != 2 {
		t.Errorf("a still present: has=%v tracks=%d", m.lib.Has("a"), len(m.tracks))
	}
	if p.stopped != 1 || m.playing.ID != "" {
		t.Errorf("stopped %d, playing %q", p.stopped, m.playing.ID)
	}
}

func TestDeclinedDeleteKeepsTheSong(t *testing.T) {
	m, _, _ := beforeEach(t)

	press(m, "d", "n")

	if !m.lib.Has("a") || !strings.Contains(m.status, "Kept") {
		t.Errorf("has a = %v, status %q", m.lib.Has("a"), m.status)
	}
}

func TestRenameSplitsArtistAndTitle(t *testing.T) {
	testCases := []struct {
		input  string
		artist string
		title  string
	}{
		{"ABBA - Waterloo (Live)", "ABBA", "Waterloo (Live)"},
		{"Just A Title", "", "Just A Title"},
	}

	for _, tc := range testCases {
		m, _, _ := beforeEach(t)
		press(m, "r")
		m.input.SetValue(tc.input)
		press(m, "enter")

		got, _ := m.lib.Get("a")
		if got.Artist != tc.artist || got.Title != tc.title {
			t.Errorf("rename %q gave %q / %q", tc.input, got.Artist, got.Title)
		}
	}
}

func TestRenamePromptStartsWithTheCurrentName(t *testing.T) {
	m, _, _ := beforeEach(t)

	press(m, "j", "r")

	if m.input.Value() != "Blondie - Call Me" || !strings.Contains(m.View(), "Rename (Artist - Title):") {
		t.Errorf("input %q; view:\n%s", m.input.Value(), m.View())
	}
	press(m, "esc")
	if m.mode != normal {
		t.Errorf("mode = %v after esc", m.mode)
	}
}

func TestImportCopiesLeafsSongsIntoTheList(t *testing.T) {
	m, _, _ := beforeEach(t)

	run(m, press(m, "i"))

	if len(m.tracks) != 4 || !strings.Contains(m.status, "Imported 1 songs from leaf, 0 already here") {
		t.Errorf("tracks %d, status %q", len(m.tracks), m.status)
	}
}

func TestPlayErrorShowsInTheStatusLine(t *testing.T) {
	m, p, _ := beforeEach(t)
	p.PlayFunc = func(string, float64) error { return errors.New("ffmpeg missing") }

	press(m, "enter")

	if m.playing.ID != "" || !strings.Contains(m.status, "couldn't play Abba - Waterloo: ffmpeg missing") {
		t.Errorf("playing %q, status %q", m.playing.ID, m.status)
	}
}

func TestPlayFirstStartsTheMatchingSong(t *testing.T) {
	m, p, _ := beforeEach(t)

	err := m.PlayFirst("blondie")
	missing := m.PlayFirst("nobody")

	if err != nil || strings.Join(p.played, ",") != "b.m4a" || m.selected().ID != "b" {
		t.Errorf("err %v played %v selected %s", err, p.played, m.selected().ID)
	}
	if !errors.Is(missing, library.ErrNotFound) {
		t.Errorf("missing err = %v", missing)
	}
}

func TestQuitStopsThePlayer(t *testing.T) {
	m, p, _ := beforeEach(t)

	cmd := press(m, "q")

	if p.stopped != 1 || cmd == nil {
		t.Errorf("stopped %d, cmd nil = %v", p.stopped, cmd == nil)
	}
}

func TestListScrollsToKeepTheCursorVisible(t *testing.T) {
	m, _, _ := beforeEach(t)
	for i := range 40 {
		writeTrack(t, m.lib.Dir, "x"+string(rune('a'+i%26))+string(rune('a'+i/26)), "Zz", "Song")
	}
	press(m, "R", "G")

	if m.offset == 0 || m.cursor != len(m.visible)-1 {
		t.Errorf("offset %d cursor %d of %d", m.offset, m.cursor, len(m.visible))
	}
	if lines := strings.Count(m.View(), "\n"); lines >= 20 {
		t.Errorf("view is %d lines, taller than the 20-line window", lines+1)
	}
}

func TestEmptyLibraryExplainsHowToStart(t *testing.T) {
	p := &fakePlayer{done: make(chan struct{})}
	m := New(library.NewLibrary(t.TempDir()), library.NewLibrary(t.TempDir()), p, fakeFetcher{})

	press(m, "enter", "d", "r")

	if view := ansi.Strip(m.View()); !strings.Contains(view, "No songs. Press a to") || !strings.Contains(view, "import") || len(p.played) != 0 || m.mode != normal {
		t.Errorf("played %v mode %v; view:\n%s", p.played, m.mode, m.View())
	}
}

func TestFormatDuration(t *testing.T) {
	testCases := []struct {
		seconds float64
		want    string
	}{
		{0, "0:00"},
		{59.9, "0:59"},
		{215, "3:35"},
		{3600, "60:00"},
	}

	for _, tc := range testCases {
		if got := FormatDuration(tc.seconds); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.seconds, got, tc.want)
		}
	}
}

func TestKeysArrivingTogetherEachTakeEffect(t *testing.T) {
	m, p, _ := beforeEach(t)

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("jj---")})

	if m.cursor != 2 || p.volume > 0.21 || p.volume < 0.19 {
		t.Errorf("cursor %d volume %v, want 2 and 0.2", m.cursor, p.volume)
	}
}

func TestEveryLineFitsANarrowWindow(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 20})

	press(m, "enter")

	view := m.View()
	for _, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > 70 {
			t.Errorf("line is %d wide: %q", w, line)
		}
	}
	if !strings.Contains(view, "Waterloo") || !strings.Contains(view, "Abba") {
		t.Errorf("view lacks the playing song:\n%s", view)
	}
}

func TestVCyclesWaveformSpectrumAndOff(t *testing.T) {
	m, p, _ := beforeEach(t)
	p.SamplesFunc = func(count int) []float64 {
		samples := make([]float64, count)
		for i := range samples {
			samples[i] = 1 - 2*float64(i%2)
		}
		return samples
	}
	press(m, "enter")

	wave := m.View()
	press(m, "v")
	bars := m.View()
	press(m, "v")
	off := m.View()

	if !strings.Contains(wave, strings.Repeat("⣿", 54)) {
		t.Errorf("first style is not a full waveform:\n%s", wave)
	}
	if !strings.Contains(bars, "Visualizer: spectrum") || !strings.Contains(bars, "▁ ▁") {
		t.Errorf("second style is not the spectrum:\n%s", bars)
	}
	if strings.Count(wave, "\n") != strings.Count(off, "\n") || strings.Contains(off, "▁ ▁") || strings.Contains(off, "⣿") {
		t.Errorf("off still draws or changes height:\n%s", off)
	}
}

func TestQuestionMarkOpensTheKeysAndEscClosesThem(t *testing.T) {
	m, p, _ := beforeEach(t)

	press(m, "?")
	open := m.View()
	press(m, "j", "esc")

	if !strings.Contains(open, "Playback") || !strings.Contains(open, "import from leaf") {
		t.Errorf("keys modal missing:\n%s", open)
	}
	if m.mode != normal || m.cursor != 0 || len(p.played) != 0 {
		t.Errorf("mode %v cursor %d: keys behind the modal took effect", m.mode, m.cursor)
	}
}
