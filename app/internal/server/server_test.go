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

func TestPlayPlaysTheSongNowAndKeepsWhatWasComing(t *testing.T) {
	s, p, _ := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.PlayList})

	st := do(t, s, protocol.Request{Cmd: protocol.Play, ID: "c"})
	do(t, s, protocol.Request{Cmd: protocol.Next})

	if st.Song.ID != "c" || st.Queue.Length != 5 || st.Queue.Index != 1 || len(st.Queue.UpNext) != 3 {
		t.Errorf("song %v queue %+v", st.Song, st.Queue)
	}
	if p.playedIDs() != "a,c,b" {
		t.Errorf("played %s, want a, then c, then b where the queue was", p.playedIDs())
	}
}

func TestPlayListReplacesTheQueueAndStopsAfterItsLastSong(t *testing.T) {
	s, p, _ := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "d"})

	st := do(t, s, protocol.Request{Cmd: protocol.PlayList, Source: "Mix"})
	do(t, s, protocol.Request{Cmd: protocol.Next})
	end := do(t, s, protocol.Request{Cmd: protocol.Next})

	if p.playedIDs() != "d,c,a" || st.Queue.Length != 2 || end.State != protocol.Stopped {
		t.Errorf("played %s queue %+v, then %s", p.playedIDs(), st.Queue, end.State)
	}
}

func TestAllSongsQueueShelfByShelf(t *testing.T) {
	s, p, lib := beforeEach(t)
	for id, name := range map[string]string{"a": "Pop", "b": "Rock", "c": "Pop", "d": "House"} {
		if _, err := lib.UpdateTrack(id, func(t *library.Track) error { return library.SetShelf(t, name) }); err != nil {
			t.Fatal(err)
		}
	}

	do(t, s, protocol.Request{Cmd: protocol.PlayList})
	for range 3 {
		do(t, s, protocol.Request{Cmd: protocol.Next})
	}

	if p.playedIDs() != "d,a,c,b" {
		t.Errorf("played %s, want House, Pop, then Rock", p.playedIDs())
	}
}

func TestPlayingAViewQueuesItsSongs(t *testing.T) {
	s, p, lib := beforeEach(t)
	for _, id := range []string{"a", "c"} {
		lib.UpdateTrack(id, func(t *library.Track) error { t.Liked = protocol.Bool(true); return nil })
	}

	st := do(t, s, protocol.Request{Cmd: protocol.PlayList, Source: "@liked"})
	do(t, s, protocol.Request{Cmd: protocol.Next})

	if p.playedIDs() != "a,c" || st.Queue.Length != 2 {
		t.Errorf("played %s queue %+v", p.playedIDs(), st.Queue)
	}
}

func TestRequestsTheServerCannotHonorAreErrors(t *testing.T) {
	s, _, _ := beforeEach(t)
	testCases := []struct {
		req  protocol.Request
		want string
	}{
		{protocol.Request{Cmd: "dance"}, `unknown command "dance"`},
		{protocol.Request{Cmd: protocol.Resume}, "the queue is empty"},
		{protocol.Request{Cmd: protocol.PlayList, Source: "Nope"}, "no playlist"},
		{protocol.Request{Cmd: protocol.Seek}, "seek needs to or by"},
		{protocol.Request{Cmd: protocol.Loop}, "nothing is playing to loop"},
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

// endSong ends the playing song as if all of it was heard.
func endSong(s *Server, p *fakePlayer) {
	s.mu.Lock()
	s.startedAt = time.Now().Add(-time.Minute)
	s.mu.Unlock()
	p.done <- struct{}{}
}

func TestASongEndingPlaysTheNextOneAndTheLastStopsTheMusic(t *testing.T) {
	s, p, _ := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "c"})
	do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "d"})

	endSong(s, p)
	waitFor(t, func() bool { return p.playedIDs() == "c,d" })
	endSong(s, p)

	waitFor(t, func() bool { return p.State() == player.Stopped })
	if p.playedIDs() != "c,d" {
		t.Errorf("played %s, want c then d and nothing after", p.playedIDs())
	}
}

func TestALoopedSongRepeatsUntilLoopIsTurnedOff(t *testing.T) {
	s, p, _ := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "c"})
	do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "d"})

	do(t, s, protocol.Request{Cmd: protocol.Loop})
	endSong(s, p)
	waitFor(t, func() bool { return p.playedIDs() == "c,c" })
	endSong(s, p)
	waitFor(t, func() bool { return p.playedIDs() == "c,c,c" })
	looping := do(t, s, protocol.Request{Cmd: protocol.GetState})
	off := do(t, s, protocol.Request{Cmd: protocol.Loop})
	endSong(s, p)

	waitFor(t, func() bool { return p.playedIDs() == "c,c,c,d" })
	if !looping.Loop || looping.Queue.Index != 0 || len(looping.Queue.UpNext) != 1 || off.Loop {
		t.Errorf("looping %+v, then loop %v; want the queue to keep its place", looping, off.Loop)
	}
}

func TestLoopEndsWhenAnotherSongPlaysOrTheMusicStops(t *testing.T) {
	s, _, _ := beforeEach(t)
	testCases := []struct {
		req  protocol.Request
		want bool
	}{
		{protocol.Request{Cmd: protocol.Pause}, true},
		{protocol.Request{Cmd: protocol.Previous}, true},
		{protocol.Request{Cmd: protocol.Next}, false},
		{protocol.Request{Cmd: protocol.Play, ID: "d"}, false},
		{protocol.Request{Cmd: protocol.Stop}, false},
	}

	for _, tc := range testCases {
		do(t, s, protocol.Request{Cmd: protocol.PlayList})
		do(t, s, protocol.Request{Cmd: protocol.Loop, On: protocol.Bool(true)})
		if st := do(t, s, tc.req); st.Loop != tc.want {
			t.Errorf("loop after %s = %v, want %v", tc.req.Cmd, st.Loop, tc.want)
		}
	}
}

func TestNextLeavesTheLoopEvenForTheSameSongQueuedTwice(t *testing.T) {
	s, p, _ := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "a"})
	do(t, s, protocol.Request{Cmd: protocol.Loop})

	st := do(t, s, protocol.Request{Cmd: protocol.Next})

	if st.Loop || p.playedIDs() != "a,a" {
		t.Errorf("loop %v after next, played %s", st.Loop, p.playedIDs())
	}
}

func TestALoopedSongThatEndsAtOnceIsSkipped(t *testing.T) {
	s, p, _ := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)
	do(t, s, protocol.Request{Cmd: protocol.PlayList})
	do(t, s, protocol.Request{Cmd: protocol.Loop})

	p.done <- struct{}{}

	waitFor(t, func() bool { return p.playedIDs() == "a,b" })
	if st := do(t, s, protocol.Request{Cmd: protocol.GetState}); st.Loop {
		t.Error("loop carried over to the song after the broken one")
	}
}

func TestSongsThatEndAtOnceAreSkippedThenPlaybackStops(t *testing.T) {
	s, p, _ := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)
	do(t, s, protocol.Request{Cmd: protocol.PlayList})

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

	st := do(t, s, protocol.Request{Cmd: protocol.PlayList})

	if st.Song.ID != "b" || !strings.Contains(st.Error, "ffmpeg missing") {
		t.Errorf("song %v error %q, want b and the skip reason", st.Song, st.Error)
	}
}

func TestReloadMovesPastADeletedSongAndCountsReloads(t *testing.T) {
	s, p, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.PlayList})
	do(t, s, protocol.Request{Cmd: protocol.Next})
	b, _ := lib.Get("b")
	if err := lib.Delete(b); err != nil {
		t.Fatal(err)
	}

	st := do(t, s, protocol.Request{Cmd: protocol.Reload})

	if st.Song.ID != "c" || p.playedIDs() != "a,b,c" || st.Library != 1 || st.Queue.Length != 3 {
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

func upNext(st protocol.State) string {
	var titles []string
	for _, s := range st.Queue.UpNext {
		titles = append(titles, s.Title)
	}
	return strings.Join(titles, ",")
}

func TestUpNextNamesComeFromMemoryUntilAReload(t *testing.T) {
	s, _, lib := beforeEach(t)
	empty := do(t, s, protocol.Request{Cmd: protocol.GetState})
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "b"})
	writeTrack(t, lib.Dir, "b", "Blondie", "Heart of Glass")

	before := do(t, s, protocol.Request{Cmd: protocol.Frame})
	after := do(t, s, protocol.Request{Cmd: protocol.Reload})

	if empty.Queue.UpNext != nil || upNext(before) != "Call Me" || upNext(after) != "Heart of Glass" {
		t.Errorf("up next empty %v, before the reload %q, after %q", empty.Queue.UpNext, upNext(before), upNext(after))
	}
}

func TestAFinishedAnalysisRefreshesUpNextNames(t *testing.T) {
	s, _, lib := beforeEach(t)
	s.analyzeEvery = 5 * time.Millisecond
	s.Analyze = func(context.Context, string) (analysis.Result, error) {
		return analysis.Result{Gain: -1, Outline: []byte{1}, Features: &library.Features{V: analysis.Version}}, nil
	}
	do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "b"})
	writeTrack(t, lib.Dir, "b", "Blondie", "Heart of Glass")
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)

	waitFor(t, func() bool {
		b, _ := lib.Get("b")
		return b.Gain != nil
	})
	st := do(t, s, protocol.Request{Cmd: protocol.GetState})

	if upNext(st) != "Heart of Glass" {
		t.Errorf("up next %q, want the name read again after the analysis", upNext(st))
	}
}

func TestAQueuedSongThatCannotBeReadIsLeftOutOfUpNext(t *testing.T) {
	_, _, lib := beforeEach(t)
	if err := os.WriteFile(filepath.Join(lib.Dir, "c.json"), []byte(`{"title":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	lib.SaveQueue(library.SavedQueue{IDs: []string{"a", "c", "b"}, Index: 0})
	s := New(lib, &fakePlayer{volume: 1, done: make(chan struct{}, 1)}, "test")
	s.Logf = func(string, ...any) {}

	first := do(t, s, protocol.Request{Cmd: protocol.GetState})
	again := do(t, s, protocol.Request{Cmd: protocol.Frame})

	if first.Queue.Length != 3 || upNext(first) != "Call Me" || upNext(again) != "Call Me" {
		t.Errorf("queue %d, up next %q then %q, want only the readable song", first.Queue.Length, upNext(first), upNext(again))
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

func TestAPlayingQueueOutlivesItsPlaylist(t *testing.T) {
	s, _, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.PlayList, Source: "Mix"})
	mix, _ := lib.Playlist("Mix")
	lib.DeletePlaylist(mix)

	st := do(t, s, protocol.Request{Cmd: protocol.Reload})

	if st.Queue.Length != 2 || st.Song.ID != "c" || st.State != protocol.Playing {
		t.Errorf("queue %+v song %v state %s", st.Queue, st.Song, st.State)
	}
}

func TestTheQueueSurvivesARestart(t *testing.T) {
	s, _, lib := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.PlayList, Source: "Mix"})
	do(t, s, protocol.Request{Cmd: protocol.Next})

	again := New(lib, &fakePlayer{volume: 1, done: make(chan struct{}, 1)}, "test")
	again.Logf = func(string, ...any) {}
	before := do(t, again, protocol.Request{Cmd: protocol.GetState})
	st := do(t, again, protocol.Request{Cmd: protocol.Toggle})

	if before.Queue.Length != 2 || before.Queue.Index != 1 || st.Song.ID != "a" {
		t.Errorf("restarted queue %+v, then played %v", before.Queue, st.Song)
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

func TestAddedSongsPlayInOrderAndCanBeMovedOrRemoved(t *testing.T) {
	s, p, _ := beforeEach(t)
	do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})

	do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "d"})
	do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "b"})
	queued := do(t, s, protocol.Request{Cmd: protocol.Enqueue, ID: "c"})
	bad := s.Do(protocol.Request{Cmd: protocol.Enqueue, ID: "zz"})
	do(t, s, protocol.Request{Cmd: protocol.Move, ID: "c", By: protocol.Float(-2)})
	do(t, s, protocol.Request{Cmd: protocol.Dequeue, ID: "b"})
	do(t, s, protocol.Request{Cmd: protocol.Next})
	do(t, s, protocol.Request{Cmd: protocol.Next})
	end := do(t, s, protocol.Request{Cmd: protocol.Next})

	if len(queued.Queue.UpNext) != 3 || queued.Queue.UpNext[0].Title != "Da Funk" || bad.OK {
		t.Errorf("up next %+v, unknown id ok %v", queued.Queue.UpNext, bad.OK)
	}
	if p.playedIDs() != "a,c,d" || end.State != protocol.Stopped {
		t.Errorf("played %s then %s, want a, c moved first, d, b removed, then stop", p.playedIDs(), end.State)
	}
}

func TestListensAreRecordedWithWhoStartedThem(t *testing.T) {
	s, p, lib := beforeEach(t)
	ln, _ := Listen(sockPath(t))
	go s.Serve(ln)

	do(t, s, protocol.Request{Cmd: protocol.PlayList, From: library.ByAgent})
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

func TestBackgroundPassesFindNothingInALibraryTheyCannotRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(library.NewLibrary(file), &fakePlayer{volume: 1, done: make(chan struct{}, 1)}, "test")
	s.Logf = func(string, ...any) {}

	analyze, cover := s.nextToAnalyze(), s.nextCover()
	_, enrich := s.nextToEnrich()

	if analyze != "" || cover != "" || enrich {
		t.Errorf("analyze %q cover %q enrich %v, want nothing to do", analyze, cover, enrich)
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

	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(asked) >= 3
	})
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
