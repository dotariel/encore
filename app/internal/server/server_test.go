package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"encore/internal/analysis"
	"encore/internal/cover"
	"encore/internal/library"
	"encore/internal/player"
	"encore/internal/protocol"
)

type fakePlayer struct {
	mu       sync.Mutex
	PlayFunc func(path string) error
	played   []string
	gains    []float64
	state    player.State
	volume   float64
	position float64
	done     chan struct{}
}

func (f *fakePlayer) Play(path string, duration, gain float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PlayFunc != nil {
		if err := f.PlayFunc(path); err != nil {
			return err
		}
	}
	f.played = append(f.played, strings.TrimSuffix(filepath.Base(path), ".m4a"))
	f.gains = append(f.gains, gain)
	f.state, f.position = player.Playing, 0
	return nil
}

func (f *fakePlayer) TogglePause() {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch f.state {
	case player.Playing:
		f.state = player.Paused
	case player.Paused:
		f.state = player.Playing
	}
}

func (f *fakePlayer) Seek(delta float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.position += delta
	return nil
}

func (f *fakePlayer) ChangeVolume(delta float64) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.volume += delta
	return f.volume
}

func (f *fakePlayer) Volume() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.volume
}

func (f *fakePlayer) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = player.Stopped
}

func (f *fakePlayer) State() player.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *fakePlayer) Position() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.position
}

func (f *fakePlayer) Samples(count int) []float64 { return make([]float64, count) }

func (f *fakePlayer) Done() <-chan struct{} { return f.done }

func (f *fakePlayer) playedIDs() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.played, ",")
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

// beforeEach builds a server over four songs, sorted a to d, with a playlist "Mix" of c then a.
func beforeEach(t *testing.T) (*Server, *fakePlayer, *library.Library) {
	lib := library.NewLibrary(t.TempDir())
	writeTrack(t, lib.Dir, "a", "Abba", "Waterloo")
	writeTrack(t, lib.Dir, "b", "Blondie", "Call Me")
	writeTrack(t, lib.Dir, "c", "Cher", "Believe")
	writeTrack(t, lib.Dir, "d", "Daft Punk", "Da Funk")
	mix, err := lib.CreatePlaylist("Mix")
	if err != nil {
		t.Fatal(err)
	}
	mix.IDs = []string{"c", "a"}
	if err := lib.SavePlaylist(mix); err != nil {
		t.Fatal(err)
	}
	p := &fakePlayer{volume: 1, done: make(chan struct{}, 1)}
	s := New(lib, p, "test")
	s.Logf = func(string, ...any) {}
	s.Analyze = func(context.Context, string) (analysis.Result, error) {
		return analysis.Result{}, errors.New("tests analyze nothing unless they say so")
	}
	t.Cleanup(s.Close)
	return s, p, lib
}

func do(t *testing.T, s *Server, req protocol.Request) protocol.State {
	t.Helper()
	reply := s.Do(req)
	if !reply.OK {
		t.Fatalf("%s: %s", req.Cmd, reply.Error)
	}
	return *reply.State
}

func TestPlayBuildsTheQueueFromTheSourceAndFilter(t *testing.T) {
	s, p, _ := beforeEach(t)

	st := do(t, s, protocol.Request{Cmd: protocol.Play, ID: "b", Filter: "o"})
	do(t, s, protocol.Request{Cmd: protocol.Next})
	do(t, s, protocol.Request{Cmd: protocol.Next})

	if st.State != protocol.Playing || st.Song.Title != "Call Me" || st.Queue.Length != 2 || st.Queue.Index != 1 {
		t.Errorf("state %+v song %+v", st, st.Song)
	}
	if p.playedIDs() != "b,a,b" {
		t.Errorf("played %s, want b,a,b: the filter keeps Blondie and Abba", p.playedIDs())
	}
}

func TestPlayListPlaysAPlaylistInItsOwnOrder(t *testing.T) {
	s, p, _ := beforeEach(t)

	st := do(t, s, protocol.Request{Cmd: protocol.PlayList, Source: "Mix"})
	do(t, s, protocol.Request{Cmd: protocol.Next})

	if p.playedIDs() != "c,a" || st.Queue.Source != "Mix" {
		t.Errorf("played %s source %q", p.playedIDs(), st.Queue.Source)
	}
}

func TestPlayingAViewKeepsPlayWithinIt(t *testing.T) {
	s, p, lib := beforeEach(t)
	for _, id := range []string{"a", "c"} {
		lib.UpdateTrack(id, func(t *library.Track) error { t.Liked = protocol.Bool(true); return nil })
	}

	st := do(t, s, protocol.Request{Cmd: protocol.PlayList, Source: "@liked"})
	do(t, s, protocol.Request{Cmd: protocol.Next})

	if p.playedIDs() != "a,c" || st.Queue.Source != "@liked" || st.Queue.Length != 2 {
		t.Errorf("played %s source %q queue %+v", p.playedIDs(), st.Queue.Source, st.Queue)
	}
}

func TestRequestsTheServerCannotHonorAreErrors(t *testing.T) {
	s, _, _ := beforeEach(t)
	testCases := []struct {
		req  protocol.Request
		want string
	}{
		{protocol.Request{Cmd: "dance"}, `unknown command "dance"`},
		{protocol.Request{Cmd: protocol.Play, ID: "d", Source: "Mix"}, "d is not in Mix"},
		{protocol.Request{Cmd: protocol.PlayList, Source: "Nope"}, "no playlist"},
		{protocol.Request{Cmd: protocol.Seek}, "seek needs to or by"},
		{protocol.Request{Cmd: protocol.Hello, Library: "/elsewhere"}, "the server plays from"},
	}

	for _, tc := range testCases {
		reply := s.Do(tc.req)
		if reply.OK || !strings.Contains(reply.Error, tc.want) {
			t.Errorf("%s: ok %v error %q, want %q", tc.req.Cmd, reply.OK, reply.Error, tc.want)
		}
	}
}

func TestPauseResumeAndToggle(t *testing.T) {
	s, _, _ := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	paused := do(t, s, protocol.Request{Cmd: protocol.Pause}).State
	resumed := do(t, s, protocol.Request{Cmd: protocol.Resume}).State
	toggled := do(t, s, protocol.Request{Cmd: protocol.Toggle}).State
	do(t, s, protocol.Request{Cmd: protocol.Stop})
	restarted := do(t, s, protocol.Request{Cmd: protocol.Toggle})

	if paused != "paused" || resumed != "playing" || toggled != "paused" || restarted.State != "playing" || restarted.Song.ID != "a" {
		t.Errorf("paused %s resumed %s toggled %s restarted %s", paused, resumed, toggled, restarted.State)
	}
}

func TestSeekAndVolumeAndTheVolumeIsSaved(t *testing.T) {
	s, p, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	do(t, s, protocol.Request{Cmd: protocol.Seek, To: protocol.Float(90)})
	do(t, s, protocol.Request{Cmd: protocol.Seek, By: protocol.Float(-30)})
	do(t, s, protocol.Request{Cmd: protocol.Volume, By: protocol.Float(-0.7)})
	st := do(t, s, protocol.Request{Cmd: protocol.Volume, By: protocol.Float(-5)})
	do(t, s, protocol.Request{Cmd: protocol.Volume, To: protocol.Float(0.4)})
	again := New(lib, &fakePlayer{volume: 1}, "test")

	if p.Position() != 60 || st.Volume != 0 {
		t.Errorf("position %v volume %v, want 60 and 0", p.Position(), st.Volume)
	}
	if v := again.player.Volume(); v < 0.39 || v > 0.41 {
		t.Errorf("a new server starts at %v, want the saved 0.4", v)
	}
}

func TestASongEndingPlaysTheNextOne(t *testing.T) {
	s, p, _ := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "c"})
	s.mu.Lock()
	s.startedAt = time.Now().Add(-time.Minute)
	s.mu.Unlock()

	p.done <- struct{}{}

	waitFor(t, func() bool { return p.playedIDs() == "c,d" })
}

func TestSongsThatEndAtOnceAreSkippedThenPlaybackStops(t *testing.T) {
	s, p, _ := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	for range failLimit {
		p.done <- struct{}{}
		time.Sleep(20 * time.Millisecond)
	}

	waitFor(t, func() bool { return p.State() == player.Stopped })
	st := do(t, s, protocol.Request{Cmd: protocol.GetState})
	if !strings.Contains(st.Error, "stopped after 3 songs failed") {
		t.Errorf("error %q", st.Error)
	}
}

func TestPlayErrorsSkipToTheNextSong(t *testing.T) {
	s, p, _ := beforeEach(t)
	p.PlayFunc = func(path string) error {
		if strings.HasSuffix(path, "a.m4a") {
			return errors.New("ffmpeg missing")
		}
		return nil
	}

	st := do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	if st.Song.ID != "b" || !strings.Contains(st.Error, "ffmpeg missing") {
		t.Errorf("song %v error %q, want b and the skip reason", st.Song, st.Error)
	}
}

func TestReloadMovesPastADeletedSongAndCountsReloads(t *testing.T) {
	s, p, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "b"})
	b, _ := lib.Get("b")
	if err := lib.Delete(b); err != nil {
		t.Fatal(err)
	}

	st := do(t, s, protocol.Request{Cmd: protocol.Reload})

	if st.Song.ID != "c" || p.playedIDs() != "b,c" || st.Library != 1 || st.Queue.Length != 3 {
		t.Errorf("song %v played %s library %d length %d", st.Song, p.playedIDs(), st.Library, st.Queue.Length)
	}
}

func TestReloadPicksUpARename(t *testing.T) {
	s, _, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	a, _ := lib.Get("a")
	lib.Rename(a, "ABBA", "Waterloo")

	st := do(t, s, protocol.Request{Cmd: protocol.Reload})

	if st.Song.Artist != "ABBA" {
		t.Errorf("artist %q, want ABBA", st.Song.Artist)
	}
}

func TestFrameCarriesSamplesWhilePlaying(t *testing.T) {
	s, _, _ := beforeEach(t)
	stopped := s.Do(protocol.Request{Cmd: protocol.Frame, Samples: 8})
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	playing := s.Do(protocol.Request{Cmd: protocol.Frame, Samples: 99999})

	if stopped.Samples != "" || len(protocol.DecodeSamples(playing.Samples)) != protocol.MaxSamples {
		t.Errorf("stopped samples %q, playing %d", stopped.Samples, len(protocol.DecodeSamples(playing.Samples)))
	}
}

func TestClientsShareOneServerOverTheSocket(t *testing.T) {
	s, _, _ := beforeEach(t)
	path := sockPath(t)
	ln, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(ln)
	one, two := dial(t, path), dial(t, path)

	one.send(t, `{"cmd":"play","id":"c"}`)
	got := two.send(t, `{"cmd":"state"}`)
	bad := two.send(t, `nope`)
	after := two.send(t, `{"cmd":"state"}`)

	if got.State.Song.ID != "c" || bad.OK || !after.OK {
		t.Errorf("second client saw %+v; bad %+v; after %+v", got.State.Song, bad, after)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v, want 0600", info.Mode().Perm())
	}
}

func TestListenRefusesARunningServerAndReplacesAStaleSocket(t *testing.T) {
	path := sockPath(t)
	os.WriteFile(path, nil, 0o600)

	ln, err := Listen(path)
	if err != nil {
		t.Fatalf("stale socket not replaced: %v", err)
	}
	defer ln.Close()
	_, second := Listen(path)

	if !errors.Is(second, ErrRunning) {
		t.Errorf("second Listen = %v, want ErrRunning", second)
	}
}

func TestQuitStopsTheMusicAndRemovesTheSocket(t *testing.T) {
	s, p, _ := beforeEach(t)
	path := sockPath(t)
	ln, _ := Listen(path)
	served := make(chan error)
	go func() { served <- s.Serve(ln) }()
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	reply := dial(t, path).send(t, `{"cmd":"quit"}`)

	if err := <-served; err != nil || !reply.OK || p.State() != player.Stopped {
		t.Errorf("serve %v reply %+v state %v", err, reply, p.State())
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket still there: %v", err)
	}
}

func TestAStoppedServerWithNoClientsExitsWhenIdle(t *testing.T) {
	s, _, _ := beforeEach(t)
	s.IdleTimeout, s.idleCheck = 30*time.Millisecond, 5*time.Millisecond
	ln, _ := Listen(sockPath(t))
	served := make(chan error)
	go func() { served <- s.Serve(ln) }()

	select {
	case err := <-served:
		if err != nil {
			t.Errorf("serve = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("idle server never exited")
	}
}

func TestAPausedServerStaysUp(t *testing.T) {
	s, _, _ := beforeEach(t)
	s.IdleTimeout, s.idleCheck = 30*time.Millisecond, 5*time.Millisecond
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	do(t, s, protocol.Request{Cmd: protocol.Pause})
	ln, _ := Listen(sockPath(t))
	served := make(chan error)
	go func() { served <- s.Serve(ln) }()

	select {
	case <-served:
		t.Fatal("paused server exited")
	case <-time.After(150 * time.Millisecond):
	}
}

type conn struct {
	net.Conn
	r *bufio.Reader
}

func dial(t *testing.T, path string) conn {
	t.Helper()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return conn{c, bufio.NewReader(c)}
}

func (c conn) send(t *testing.T, line string) protocol.Reply {
	t.Helper()
	if _, err := c.Write([]byte(line + "\n")); err != nil {
		t.Fatal(err)
	}
	raw, err := c.r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var reply protocol.Reply
	if err := json.Unmarshal(raw, &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition never held")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// sockPath is a socket path short enough for macOS, which caps them at 104 bytes; the
// test's own temp dir is longer than that.
func sockPath(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "td")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "s.sock")
}

func TestReloadFollowsARenamedPlaylistAndLeavesADeletedOne(t *testing.T) {
	s, _, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.PlayList, Source: "Mix"})
	mix, _ := lib.Playlist("Mix")
	party, _ := lib.RenamePlaylist(mix, "Party")

	renamed := do(t, s, protocol.Request{Cmd: protocol.Reload, Source: "Party"})
	lib.DeletePlaylist(party)
	deleted := do(t, s, protocol.Request{Cmd: protocol.Reload})

	if renamed.Queue.Source != "Party" || renamed.Queue.Length != 2 {
		t.Errorf("after rename: %+v", renamed.Queue)
	}
	if deleted.Queue.Source != "" || deleted.Queue.Length != 4 || deleted.Song.ID != "c" {
		t.Errorf("after delete: %+v song %v, want All songs still on c", deleted.Queue, deleted.Song)
	}
}

func TestResumeWithNoQueuePlaysAllSongsFromTheTop(t *testing.T) {
	s, p, _ := beforeEach(t)

	st := do(t, s, protocol.Request{Cmd: protocol.Toggle})

	if st.State != protocol.Playing || p.playedIDs() != "a" || st.Queue.Length != 4 {
		t.Errorf("state %s played %s queue %+v", st.State, p.playedIDs(), st.Queue)
	}
}

func TestAStoppedServerAnalyzesSongsWithoutAGainAndPlaysThemLeveled(t *testing.T) {
	s, p, lib := beforeEach(t)
	s.analyzeEvery = 5 * time.Millisecond
	var analyzed []string
	var mu sync.Mutex
	s.Analyze = func(_ context.Context, path string) (analysis.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		analyzed = append(analyzed, filepath.Base(path))
		return analysis.Result{Gain: -2.5, Outline: []byte{1}, Features: &library.Features{V: analysis.Version}}, nil
	}
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)

	waitFor(t, func() bool {
		d, _ := lib.Get("d")
		return d.Gain != nil
	})
	st := do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	if p.gains[0] != -2.5 || st.Library < 4 || string(lib.Outline("a")) != "\x01" {
		t.Errorf("gain %v library %d outline %v", p.gains, st.Library, lib.Outline("a"))
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(analyzed, ",") != "a.m4a,b.m4a,c.m4a,d.m4a" {
		t.Errorf("analyzed %v, want each song once", analyzed)
	}
}

func TestLevelingOffPlaysAtTheSongsOwnLoudness(t *testing.T) {
	s, p, lib := beforeEach(t)
	lib.SaveAnalysis("a", 4, nil, nil)
	lib.UpdateSettings(func(st *library.Settings) { st.Level = protocol.Bool(false) })

	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	if p.gains[0] != 0 {
		t.Errorf("gain %v, want 0 with leveling off", p.gains[0])
	}
}

func TestUpNextIsInTheStateAndPlaysBeforeTheQueue(t *testing.T) {
	s, p, _ := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	queued := do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "d"})
	bad := s.Do(protocol.Request{Cmd: protocol.Enqueue, ID: "zz"})
	do(t, s, protocol.Request{Cmd: protocol.Next})
	do(t, s, protocol.Request{Cmd: protocol.Next})

	if len(queued.Queue.UpNext) != 1 || queued.Queue.UpNext[0].Title != "Da Funk" || bad.OK {
		t.Errorf("up next %+v, unknown id ok %v", queued.Queue.UpNext, bad.OK)
	}
	if p.playedIDs() != "a,d,b" {
		t.Errorf("played %s, want a, then d from up next, then b", p.playedIDs())
	}
}

func TestListensAreRecordedWithWhoStartedThem(t *testing.T) {
	s, p, lib := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)

	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a", From: library.ByAgent})
	p.Seek(5)
	do(t, s, protocol.Request{Cmd: protocol.Next})
	s.mu.Lock()
	s.startedAt = time.Now().Add(-time.Minute)
	s.mu.Unlock()
	p.done <- struct{}{}
	waitFor(t, func() bool { return len(lib.History()) == 2 })
	do(t, s, protocol.Request{Cmd: protocol.Stop})

	h := lib.History()
	if len(h) != 3 {
		t.Fatalf("history %+v", h)
	}
	if h[0].ID != "a" || h[0].Outcome != library.OutcomeSkip || h[0].By != library.ByAgent {
		t.Errorf("first %+v, want a skipped, started by the agent", h[0])
	}
	if h[1].ID != "b" || h[1].Outcome != library.OutcomeFull || h[1].By != library.ByPerson {
		t.Errorf("second %+v, want b heard in full, started by the person", h[1])
	}
	if h[2].ID != "c" || h[2].By != library.ByQueue {
		t.Errorf("third %+v, want c started by the queue", h[2])
	}
	if st := lib.Stats()["a"]; st.Skips != 1 || st.ByAgent != 1 {
		t.Errorf("stats for a %+v", st)
	}
}

type fakeEnricher struct {
	SaveFunc func(t library.Track) (library.Track, error)
}

func (f fakeEnricher) Save(_ context.Context, _ *library.Library, t library.Track) (library.Track, error) {
	return f.SaveFunc(t)
}

func TestEnrichRunsOnlyWhenTurnedOnAndNothingPlays(t *testing.T) {
	s, _, lib := beforeEach(t)
	s.enrichEvery = 5 * time.Millisecond
	var mu sync.Mutex
	var looked []string
	s.NewEnricher = func(library.Settings) Enricher {
		return fakeEnricher{SaveFunc: func(tr library.Track) (library.Track, error) {
			mu.Lock()
			looked = append(looked, tr.ID)
			mu.Unlock()
			return lib.UpdateTrack(tr.ID, func(t *library.Track) error { t.Enriched = time.Now().Format("2006-01-02"); return nil })
		}}
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(looked) }
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)

	time.Sleep(60 * time.Millisecond)
	off := count()
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	lib.UpdateSettings(func(st *library.Settings) { st.Enrich = protocol.Bool(true) })
	time.Sleep(60 * time.Millisecond)
	playing := count()
	do(t, s, protocol.Request{Cmd: protocol.Stop})
	waitFor(t, func() bool { return count() == 4 })

	if off != 0 || playing != 0 {
		t.Errorf("looked up %d songs while off and %d while playing", off, playing)
	}
}

func TestMuteKeepsTheVolumeAndAVolumeChangeUnmutes(t *testing.T) {
	s, p, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	do(t, s, protocol.Request{Cmd: protocol.Volume, To: protocol.Float(0.6)})

	muted := do(t, s, protocol.Request{Cmd: protocol.Mute})
	silent := p.Volume()
	unmuted := do(t, s, protocol.Request{Cmd: protocol.Mute})
	do(t, s, protocol.Request{Cmd: protocol.Mute, On: protocol.Bool(true)})
	louder := do(t, s, protocol.Request{Cmd: protocol.Volume, By: protocol.Float(0.1)})

	if !muted.Muted || silent != 0 || muted.Volume < 0.59 || muted.Volume > 0.61 {
		t.Errorf("muted %+v, player at %v", muted, silent)
	}
	if unmuted.Muted || p.Volume() < 0.59 {
		t.Errorf("unmuted %+v", unmuted)
	}
	if louder.Muted || louder.Volume < 0.69 || louder.Volume > 0.71 {
		t.Errorf("volume key while muted: %+v", louder)
	}
	if v := lib.Settings().Volume; v == nil || *v < 0.69 {
		t.Errorf("saved volume %v, want the unmuted level kept", v)
	}
}

func TestTheServerFetchesCoversForYouTubeSongsThePlayingOneFirst(t *testing.T) {
	s, _, lib := beforeEach(t)
	for _, id := range []string{"hgQInx5xH5E", "bX9RMdcFQAw", "CG2Kyq8llOw", "L1c56d657c2"} {
		writeTrack(t, lib.Dir, id, "Artist", id)
	}
	s.coverEvery = 5 * time.Millisecond
	var asked []string
	var mu sync.Mutex
	s.FetchCover = func(_ context.Context, id string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, id)
		switch id {
		case "bX9RMdcFQAw":
			return nil, cover.ErrNone
		case "CG2Kyq8llOw":
			return nil, errors.New("network down")
		}
		return []byte("jpeg"), nil
	}
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "hgQInx5xH5E"})
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)

	waitFor(t, func() bool { return lib.CoverLookedUp("bX9RMdcFQAw") && lib.CoverPath("hgQInx5xH5E") != "" })
	time.Sleep(30 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 3 || asked[0] != "hgQInx5xH5E" || slices.Contains(asked, "L1c56d657c2") {
		t.Errorf("asked %v, want the playing song first, each YouTube song once, no local file", asked)
	}
	if lib.CoverPath("bX9RMdcFQAw") != "" || lib.CoverLookedUp("CG2Kyq8llOw") {
		t.Errorf("a song without a cover got one, or a failed fetch was recorded as none")
	}
}
