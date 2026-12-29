package tui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"encore/internal/client"
	"encore/internal/fetch"
	"encore/internal/library"
	"encore/internal/lyrics"
	"encore/internal/player"
	"encore/internal/protocol"
	"encore/internal/server"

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

func (f *fakePlayer) Play(path string, duration, _ float64) error {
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

// fakeServer runs a real server around the fake player, in process. GoneFunc, when set and
// true, plays a server that has stopped: requests that may not start one get ErrNoServer.
// FailFunc, when set, answers a request with its error instead of the server.
type fakeServer struct {
	srv      *server.Server
	GoneFunc func() bool
	FailFunc func(req protocol.Request) error
	requests []string
}

func newFakeServer(lib *library.Library, p *fakePlayer) *fakeServer {
	srv := server.New(lib, p, "test")
	srv.Logf = func(string, ...any) {}
	return &fakeServer{srv: srv}
}

func (f *fakeServer) Do(req protocol.Request, start bool) (protocol.Reply, error) {
	f.requests = append(f.requests, req.Cmd)
	if f.GoneFunc != nil && f.GoneFunc() && !start {
		return protocol.Reply{}, client.ErrNoServer
	}
	if f.FailFunc != nil {
		if err := f.FailFunc(req); err != nil {
			return protocol.Reply{}, err
		}
	}
	reply := f.srv.Do(req)
	if !reply.OK {
		return reply, errors.New(reply.Error)
	}
	return reply, nil
}

func (f *fakeServer) last() string {
	return f.requests[len(f.requests)-1]
}

// fakeLyrics answers with LookupFunc, or that a song has no lyrics, and counts lookups.
type fakeLyrics struct {
	LookupFunc func(artist, title string) (lyrics.Answer, error)
	asked      int
}

func (f *fakeLyrics) Lookup(_ context.Context, artist, title string, _ float64) (lyrics.Answer, error) {
	f.asked++
	if f.LookupFunc != nil {
		return f.LookupFunc(artist, title)
	}
	return lyrics.Answer{}, nil
}

type fakeFetcher struct {
	FetchFunc  func(ctx context.Context, input string) (library.Track, error)
	ImportFunc func(path string, each func(fetch.Imported)) error
}

func (f fakeFetcher) Fetch(ctx context.Context, input string) (library.Track, error) {
	return f.FetchFunc(ctx, input)
}

func (f fakeFetcher) Import(_ context.Context, path string, each func(fetch.Imported)) error {
	return f.ImportFunc(path, each)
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
	lib := library.NewLibrary(dir)
	m := New(lib, library.NewLibrary(leafDir), newFakeServer(lib, p), f, &fakeLyrics{})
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

// tickAndFrame delivers a tick, then the reply to the frame request it sent, as the program
// does when the server answers before the next tick.
func tickAndFrame(t *testing.T, m *Model) {
	t.Helper()
	before := m.framing
	_, cmd := m.Update(tickMsg{})
	if before || !m.framing {
		return
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("a tick that sends a frame returns more than one command")
	}
	reply, ok := batch[0]().(frameMsg)
	if !ok {
		t.Fatal("the tick's first command is not its frame request")
	}
	m.Update(reply)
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

func TestNextAndPreviousMoveThroughTheQueue(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "P")

	press(m, "n", "p", "p")

	if strings.Join(p.played, ",") != "a.m4a,b.m4a,a.m4a,a.m4a" {
		t.Errorf("played %v, want a, b, back to a, and a again at the start", p.played)
	}
	if m.selected().ID != "a" {
		t.Errorf("cursor on %s, want a", m.selected().ID)
	}
}

func TestShuffleIsTheServersAndShows(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, "enter", "s")
	on := m.state.Shuffle
	press(m, "s")

	if !on || m.state.Shuffle {
		t.Errorf("shuffle after s = %v, after s again = %v", on, m.state.Shuffle)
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

func TestAddFetchesInTheBackgroundThenQueuesTheSongAtTheEnd(t *testing.T) {
	m, p, f := beforeEach(t)
	f.FetchFunc = func(_ context.Context, input string) (library.Track, error) {
		if input != "donna summer" {
			t.Errorf("fetched %q", input)
		}
		writeTrack(t, m.lib.Dir, "d", "Donna Summer", "Hot Stuff")
		return library.Track{ID: "d", Artist: "Donna Summer", Title: "Hot Stuff"}, nil
	}

	press(m, "enter", "G", "e", "a")
	typeText(m, "donna summer")
	cmd := press(m, "enter")
	finding := m.View()
	run(m, cmd)
	playing := strings.Join(p.played, ",")
	status := m.status

	press(m, "n", "n")

	if !strings.Contains(finding, "finding 1…") {
		t.Errorf("view while fetching lacks the count:\n%s", finding)
	}
	if len(m.tracks) != 4 || m.selected().ID != "d" {
		t.Errorf("tracks %d, selected %s", len(m.tracks), m.selected().ID)
	}
	if playing != "a.m4a" || status != "Added Donna Summer - Hot Stuff to the end of the queue (2 to come)" {
		t.Errorf("played %q after the add, status %q; want the song playing kept", playing, status)
	}
	if strings.Join(p.played, ",") != "a.m4a,c.m4a,d.m4a" {
		t.Errorf("played %v, want the added song after the one queued before it", p.played)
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

func TestDeletingThePlayingSongMovesTheServerToTheNext(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "P", "d")

	if !strings.Contains(m.View(), "Delete Abba - Waterloo from the library? y/n") {
		t.Fatalf("no confirmation:\n%s", m.View())
	}
	press(m, "y")

	if m.lib.Has("a") || len(m.tracks) != 2 {
		t.Errorf("a still present: has=%v tracks=%d", m.lib.Has("a"), len(m.tracks))
	}
	if strings.Join(p.played, ",") != "a.m4a,b.m4a" || m.playingID() != "b" {
		t.Errorf("played %v, playing %q", p.played, m.playingID())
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

	press(m, "P")

	if m.playingID() != "" || !strings.Contains(m.status, "stopped after 3 songs failed") || !strings.Contains(m.status, "ffmpeg missing") {
		t.Errorf("playing %q, status %q", m.playingID(), m.status)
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

func TestQLeavesTheMusicPlayingAndCapitalQStopsTheServer(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "enter")

	detach := press(m, "q")
	playing := p.state
	stop := press(m, "Q")

	if detach == nil || playing != player.Playing || stop == nil || m.server.(*fakeServer).last() != protocol.Quit {
		t.Errorf("q cmd %v left %v; Q cmd %v sent %s", detach != nil, playing, stop != nil, m.server.(*fakeServer).last())
	}
}

func TestTheCursorFollowsTheMusicUntilThePersonMovesIt(t *testing.T) {
	testCases := []struct {
		keys []string
		want string
	}{
		{[]string{"P", "n"}, "b"},
		{[]string{"P", "G", "n"}, "c"},
		{[]string{"P", "G", "n", "w", "n"}, "c"},
		{[]string{"P", "G", "n", "w", "p"}, "a"},
	}

	for _, tc := range testCases {
		m, _, _ := beforeEach(t)
		press(m, tc.keys...)
		if got := m.row().track.ID; got != tc.want {
			t.Errorf("after %v the cursor is on %q, want %q", tc.keys, got, tc.want)
		}
	}
}

func TestTheCursorStillFollowsAfterTheMusicStopped(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, "enter")
	m.server.Do(protocol.Request{Cmd: protocol.Stop}, false)
	tickAndFrame(t, m)
	stopped := m.playingID()

	m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "c"}, true)
	tickAndFrame(t, m)

	if stopped != "" || m.row().track.ID != "c" {
		t.Errorf("playing %q after stop; cursor on %s, want c", stopped, m.row().track.ID)
	}
}

func TestSongKeysUseThePlayingSongWhileTheListIsHidden(t *testing.T) {
	testCases := []struct {
		key  string
		used func(m *Model) string
	}{
		{"f", func(m *Model) string { return likedIDs(m, true) }},
		{"F", func(m *Model) string { return likedIDs(m, false) }},
		{"m", func(m *Model) string { return m.boxed }},
		{"o", func(m *Model) string { return m.boxed }},
		{"t", func(m *Model) string { return m.pending.ID }},
		{"O", func(m *Model) string { return m.pending.ID }},
		{"r", func(m *Model) string { return m.pending.ID }},
		{"d", func(m *Model) string { return m.pending.ID }},
		{"e", func(m *Model) string { return m.state.Queue.UpNext[0].ID }},
	}

	for _, tc := range testCases {
		m, _, _ := beforeEach(t)
		press(m, "enter", "G", "b", tc.key)
		if got := tc.used(m); got != "a" {
			t.Errorf("%s used %q, want the playing song a", tc.key, got)
		}
	}
}

func likedIDs(m *Model, liked bool) string {
	var ids []string
	for _, tr := range m.tracks {
		if tr.Liked != nil && *tr.Liked == liked {
			ids = append(ids, tr.ID)
		}
	}
	return strings.Join(ids, ",")
}

func TestListKeysKeepTheCursorsSongWhileTheListIsHidden(t *testing.T) {
	m, p, _ := beforeEach(t)

	press(m, "enter", "G", "b", "enter")
	mix, err := m.lib.CreatePlaylist("Mix")
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range m.tracks {
		if mix, _, err = m.lib.AddToPlaylist(mix, tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	m.show(&mix)
	press(m, "g", "x")

	if strings.Join(p.played, ",") != "a.m4a,c.m4a" {
		t.Errorf("played %v, want a then c", p.played)
	}
	if left, _ := m.lib.Playlist("Mix"); strings.Join(left.IDs, ",") != "b,c" {
		t.Errorf("x with c playing and the cursor on a left %v, want b and c", left.IDs)
	}
}

func TestEditingThePlayingSongWithTheListHiddenLeavesTheCursor(t *testing.T) {
	testCases := []struct {
		name string
		edit func(m *Model)
	}{
		{"delete", func(m *Model) { press(m, "d", "y") }},
		{"rename", func(m *Model) { press(m, "r"); typeText(m, "!"); press(m, "enter") }},
		{"shelve", func(m *Model) { press(m, "O"); typeText(m, "Pop"); press(m, "enter") }},
	}

	for _, tc := range testCases {
		m, _, _ := beforeEach(t)
		press(m, "enter", "j", "b")
		m.updateSettings(func(s *library.Settings) { s.OpenShelves = []string{"Pop", library.Unshelved} })
		tc.edit(m)
		if got := m.row().track.ID; got != "b" {
			t.Errorf("after %s the cursor is on %q, want b", tc.name, got)
		}
	}
}

func TestTheCursorFollowsWhenTheLibraryChangesWithTheSong(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, "enter")
	a, _ := m.lib.Get("a")
	if err := m.lib.Delete(a); err != nil {
		t.Fatal(err)
	}
	m.server.Do(protocol.Request{Cmd: protocol.Reload}, false)
	m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "c"}, true)

	tickAndFrame(t, m)

	if m.row().track.ID != "c" {
		t.Errorf("cursor on %q, want c", m.row().track.ID)
	}
}

func TestTheKeysBoxFits80Columns(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 50})

	for _, line := range m.helpBox() {
		if lipgloss.Width(line) > 80 {
			t.Errorf("%d columns: %s", lipgloss.Width(line), ansi.Strip(line))
		}
	}
}

func TestOShowsAHiddenListForItsPicker(t *testing.T) {
	m, _, _ := beforeEach(t)

	press(m, "enter", "b", "o")

	if m.listHidden || !strings.Contains(ansi.Strip(m.View()), "Add Waterloo to") {
		t.Errorf("hidden %v:\n%s", m.listHidden, ansi.Strip(m.View()))
	}
}

func TestWGoesToThePlayingSongFromAnyList(t *testing.T) {
	m, _, _ := beforeEach(t)
	mix, err := m.lib.CreatePlaylist("Mix")
	if err != nil {
		t.Fatal(err)
	}
	press(m, "w")
	silent := m.status
	press(m, "enter", "G", "w")
	inList := m.row().track.ID

	press(m, "/")
	typeText(m, "believe")
	press(m, "enter", "w")
	fromFilter := m.row().track.ID + m.filter
	if mix, _, err = m.lib.AddToPlaylist(mix, "b"); err != nil {
		t.Fatal(err)
	}
	m.show(&mix)
	press(m, "w")
	fromPlaylist := m.sourceName() + " " + m.row().track.ID
	press(m, "G", "b", "w")
	fromHidden := m.row().track.ID
	m.show(&mix)
	m.server.Do(protocol.Request{Cmd: protocol.Play, ID: "b"}, true)
	tickAndFrame(t, m)
	press(m, "w")

	if silent != "No song from the library is playing" || inList != "a" || fromFilter != "a" || fromPlaylist != "All songs a" {
		t.Errorf("silent %q, in list %q, from a filter %q, from a playlist %q", silent, inList, fromFilter, fromPlaylist)
	}
	if m.listHidden || fromHidden != "a" {
		t.Errorf("from a hidden list: hidden %v, cursor on %q", m.listHidden, fromHidden)
	}
	if m.sourceName() != "Mix" || m.row().track.ID != "b" {
		t.Errorf("with the song in the playlist: %s %q, want to stay in Mix on b", m.sourceName(), m.row().track.ID)
	}
}

func TestWNamesThePlayingSongWhetherOrNotTheCursorMoves(t *testing.T) {
	testCases := [][]string{
		{"enter", "w"},
		{"enter", "G", "w"},
		{"enter", "b", "w"},
	}

	for _, keys := range testCases {
		m, _, _ := beforeEach(t)
		press(m, keys...)
		if m.status != "On the playing song: Abba - Waterloo" {
			t.Errorf("after %v the status is %q", keys, m.status)
		}
	}
}

func TestTheListsKeysFitItsWidth(t *testing.T) {
	testCases := []struct {
		width int
		want  string
	}{
		{120, "enter play  e queue  f like  / filter"},
		{100, "enter play  e queue  / filter"},
		{72, "enter play  / filter"},
	}

	for _, tc := range testCases {
		m, _, _ := beforeEach(t)
		m.Update(tea.WindowSizeMsg{Width: tc.width, Height: 20})
		if got := ansi.Strip(m.listHints("play")); got != tc.want {
			t.Errorf("at %d columns: %q, want %q", tc.width, got, tc.want)
		}
	}
}

func TestReopeningPutsTheCursorOnThePlayingSong(t *testing.T) {
	m, p, f := beforeEach(t)
	srv := m.server
	srv.Do(protocol.Request{Cmd: protocol.Play, ID: "b"}, true)

	again := New(m.lib, m.leaf, srv, f, &fakeLyrics{})

	if again.selected().ID != "b" || len(p.played) != 1 {
		t.Errorf("selected %s played %v", again.selected().ID, p.played)
	}
}

func TestAServerThatStopsShowsAsGoneUntilAPlaybackKey(t *testing.T) {
	m, p, _ := beforeEach(t)
	gone := true
	m.server.(*fakeServer).GoneFunc = func() bool { return gone }

	tickAndFrame(t, m)
	stopped := ansi.Strip(m.View())
	m.Update(tickMsg{})
	framing := m.framing
	press(m, "enter")

	if !strings.Contains(stopped, "Server stopped") || framing {
		t.Errorf("frame sent while gone %v, view:\n%s", framing, stopped)
	}
	if m.serverGone || strings.Join(p.played, ",") != "a.m4a" {
		t.Errorf("after enter gone %v played %v", m.serverGone, p.played)
	}
}

func TestALibraryChangeElsewhereReloadsTheList(t *testing.T) {
	m, _, _ := beforeEach(t)
	writeTrack(t, m.lib.Dir, "d", "Donna Summer", "Hot Stuff")
	m.server.Do(protocol.Request{Cmd: protocol.Reload}, false)

	tickAndFrame(t, m)

	if len(m.tracks) != 4 {
		t.Errorf("tracks %d, want the new song after the server's reload count moved", len(m.tracks))
	}
}

func TestATickAsksTheServerOnlyThroughOneFrameCommandAtATime(t *testing.T) {
	m, _, _ := beforeEach(t)
	srv := m.server.(*fakeServer)
	before := len(srv.requests)

	_, first := m.Update(tickMsg{})
	during := len(srv.requests)
	_, second := m.Update(tickMsg{})
	_, onlyTheTick := second().(tickMsg)
	m.Update(first().(tea.BatchMsg)[0]())

	if during != before || !onlyTheTick {
		t.Errorf("requests during the tick %d, second tick only ticks %v", during-before, onlyTheTick)
	}
	if srv.last() != protocol.Frame || m.framing {
		t.Errorf("last request %s, still framing %v", srv.last(), m.framing)
	}
}

func TestAFrameReplyOlderThanAKeysRequestIsDropped(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, "enter")
	_, cmd := m.Update(tickMsg{})
	stale := cmd().(tea.BatchMsg)[0]()

	press(m, "+")
	m.Update(stale)

	if m.state.Volume < 0.55 || m.framing {
		t.Errorf("volume %v, still framing %v: the older frame rolled the volume back", m.state.Volume, m.framing)
	}
}

func TestAFrameTheServerRefusesShowsTheError(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.server.(*fakeServer).FailFunc = func(req protocol.Request) error {
		if req.Cmd == protocol.Frame {
			return errors.New("the encore server did not answer")
		}
		return nil
	}

	tickAndFrame(t, m)

	if m.status != "the encore server did not answer" || m.serverGone {
		t.Errorf("status %q gone %v", m.status, m.serverGone)
	}
}

func tagSong(t *testing.T, lib *library.Library, id string, tags ...string) {
	t.Helper()
	if _, err := lib.UpdateTrack(id, func(tr *library.Track) error { tr.Tags = tags; return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestTheStageDrawsFromWhatThePlayerReadNotTheDisk(t *testing.T) {
	m, _, _ := beforeEach(t)
	tagSong(t, m.lib, "a", "focus")
	press(m, "R", "enter", "N")

	if err := os.RemoveAll(m.lib.Dir); err != nil {
		t.Fatal(err)
	}
	stage := ansi.Strip(m.View())

	if !strings.Contains(stage, "focus") || strings.Contains(ansi.Strip(m.transport()), "level") {
		t.Errorf("transport %q, stage:\n%s", ansi.Strip(m.transport()), stage)
	}
}

func TestTheStageShowsTheTagsOfTheSongNowPlaying(t *testing.T) {
	m, _, _ := beforeEach(t)
	tagSong(t, m.lib, "a", "focus")
	tagSong(t, m.lib, "b", "party")
	press(m, "R", "enter", "j", "enter")

	stage := ansi.Strip(m.View())

	if !strings.Contains(stage, "party") || strings.Contains(stage, "focus") {
		t.Errorf("stage:\n%s", stage)
	}
}

func TestTagsAndSettingsChangedElsewhereShowOnceTheLibraryCountMoves(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, "enter")
	tagSong(t, m.lib, "a", "late-night")
	m.lib.UpdateSettings(func(s *library.Settings) { s.Level = protocol.Bool(false) })
	m.server.Do(protocol.Request{Cmd: protocol.Reload}, false)

	tickAndFrame(t, m)
	stage := ansi.Strip(m.View())

	if !strings.Contains(stage, "late-night") || strings.Contains(ansi.Strip(m.transport()), "level") {
		t.Errorf("transport %q, stage:\n%s", ansi.Strip(m.transport()), stage)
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
	lib := library.NewLibrary(t.TempDir())
	m := New(lib, library.NewLibrary(t.TempDir()), newFakeServer(lib, p), fakeFetcher{}, &fakeLyrics{})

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
	tickAndFrame(t, m)

	wave := m.View()
	press(m, "v")
	tickAndFrame(t, m)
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

	if !strings.Contains(open, "Playing song") || !strings.Contains(open, "Selected song") || !strings.Contains(open, "import from leaf") {
		t.Errorf("keys modal missing:\n%s", open)
	}
	if m.mode != normal || m.cursor != 0 || len(p.played) != 0 {
		t.Errorf("mode %v cursor %d: keys behind the modal took effect", m.mode, m.cursor)
	}
}

func TestTheProgressBarIsTheSongsOutlineOnceAnalyzed(t *testing.T) {
	m, _, _ := beforeEach(t)
	flat := strings.Repeat("━", 10)
	press(m, "enter")
	m.followSong()
	before := ansi.Strip(m.View())
	m.lib.SaveAnalysis("a", 0, []byte{0, 255, 128, 255}, nil)
	m.songFor = ""
	m.followSong()

	after := ansi.Strip(m.View())

	if !strings.Contains(before, flat) || strings.Contains(after, flat) || !strings.Contains(after, "▁▁▁") || !strings.Contains(after, "███") {
		t.Errorf("before:\n%s\nafter:\n%s", before, after)
	}
}

func TestCaptionsShowTheLineAtThePositionAndCHidesThem(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.lib.SaveLyrics("a", "[00:10.00]my my\n[00:29.00]at Waterloo Napoleon did surrender\n[00:40.00]oh yeah")
	press(m, "enter")
	m.followSong()

	shown := ansi.Strip(m.View())
	press(m, "c")
	hidden := ansi.Strip(m.View())

	if !strings.Contains(shown, "at Waterloo Napoleon did surrender") || strings.Contains(hidden, "Napoleon") {
		t.Errorf("shown:\n%s\nhidden:\n%s", shown, hidden)
	}
	if m.lib.Settings().CaptionsOn() {
		t.Error("captions off was not saved")
	}
}

func TestASongWithNoCachedLyricsIsLookedUpOnceAndTheAnswerKept(t *testing.T) {
	m, _, _ := beforeEach(t)
	lf := m.lyrics.(*fakeLyrics)
	lf.LookupFunc = func(artist, title string) (lyrics.Answer, error) {
		return lyrics.Answer{Synced: "[00:00.00]" + artist + " sings " + title}, nil
	}
	press(m, "enter")

	finding := ansi.Strip(m.View())
	cmd := m.followSong()
	again := m.followSong()
	run(m, cmd)

	lrc, known := m.lib.Lyrics("a")
	if again != nil || lf.asked != 1 || !known || lrc != "[00:00.00]Abba sings Waterloo" {
		t.Errorf("second lookup %v asked %d cached %q/%v", again != nil, lf.asked, lrc, known)
	}
	if strings.Contains(finding, "finding lyrics") {
		t.Errorf("finding shown before the lookup started:\n%s", finding)
	}
	if !strings.Contains(ansi.Strip(m.View()), "Abba sings Waterloo") {
		t.Errorf("view:\n%s", ansi.Strip(m.View()))
	}
}

func TestAFailedLyricsLookupIsNotCached(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.lyrics.(*fakeLyrics).LookupFunc = func(string, string) (lyrics.Answer, error) {
		return lyrics.Answer{}, errors.New("offline")
	}
	press(m, "enter")

	run(m, m.followSong())

	if _, known := m.lib.Lyrics("a"); known {
		t.Error("a failed lookup was cached")
	}
}

func TestEAddsTheSelectedSongToTheQueueAndShowsIt(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "enter", "G", "e")
	queued := ansi.Strip(m.View())
	status := m.status

	press(m, "n")
	end := m.state.State

	if !strings.Contains(queued, "up next  Believe") || status != "Added Cher - Believe to the queue (1 to come)" {
		t.Errorf("status %q view:\n%s", status, queued)
	}
	if strings.Join(p.played, ",") != "a.m4a,c.m4a" || end != protocol.Playing {
		t.Errorf("played %v state %s, want the queued song next", p.played, end)
	}
}

func TestCapitalNTogglesLevelingAndShowsIt(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, "enter")
	on := ansi.Strip(m.View())

	press(m, "N")

	if !strings.Contains(on, "level") || m.lib.Settings().LevelOn() || strings.Contains(ansi.Strip(m.transport()), "level") {
		t.Errorf("leveling still on after N; transport %q", ansi.Strip(m.transport()))
	}
}

func TestAddingAFolderImportsItsSongsWithoutPlaying(t *testing.T) {
	m, p, f := beforeEach(t)
	folder := t.TempDir()
	f.ImportFunc = func(path string, each func(fetch.Imported)) error {
		if path != folder {
			t.Errorf("imported %q", path)
		}
		writeTrack(t, m.lib.Dir, "d", "Donna Summer", "Hot Stuff")
		each(fetch.Imported{Added: true})
		each(fetch.Imported{})
		each(fetch.Imported{Err: errors.New("not audio")})
		return nil
	}

	press(m, "a")
	typeText(m, folder)
	cmd := press(m, "enter")
	importing := m.View()
	run(m, cmd)

	want := "Imported 1 songs from " + filepath.Base(folder) + ", 1 already here, 1 skipped"
	if !strings.Contains(importing, "finding 1…") || m.status != want || len(m.tracks) != 4 || len(p.played) != 0 {
		t.Errorf("status %q tracks %d played %v", m.status, len(m.tracks), p.played)
	}
}

func TestTheStatusLineFadesUnlessAPromptABoxOrAWarningHoldsIt(t *testing.T) {
	m, _, _ := beforeEach(t)
	start := time.Now()
	press(m, "c")
	m.ageStatus(start)
	m.ageStatus(start.Add(statusFadeIn / 2))
	fadingIn := m.statusFade
	m.ageStatus(start.Add(statusFadeIn + statusHold + statusFadeOut/2))
	fadingOut, held := m.statusFade, m.status
	m.ageStatus(start.Add(statusFadeIn + statusHold + statusFadeOut))
	gone := m.status

	press(m, "d")
	m.ageStatus(start)
	m.ageStatus(start.Add(time.Minute))
	prompt := m.status

	press(m, "n", ",")
	m.status = "Liked ABBA - Waterloo"
	m.ageStatus(start)
	m.ageStatus(start.Add(time.Minute))
	press(m, "esc")
	m.ageStatus(start.Add(time.Minute + tickInterval))
	afterBox := m.status

	m.Notify("The server is from another build of encore")
	m.ageStatus(start)
	m.ageStatus(start.Add(time.Minute))
	warning := m.status

	if fadingIn != 0.5 || fadingOut != 0.5 || held != "Captions off" || gone != "" {
		t.Errorf("fading in %v, fading out %v at %q, then %q", fadingIn, fadingOut, held, gone)
	}
	if !strings.Contains(prompt, "y/n") {
		t.Errorf("the delete prompt faded: %q", prompt)
	}
	if afterBox != "Liked ABBA - Waterloo" {
		t.Errorf("closing the box dropped its message at once: %q", afterBox)
	}
	if warning != "The server is from another build of encore" {
		t.Errorf("the warning faded: %q", warning)
	}
}
