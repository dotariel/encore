// Package server is the playback daemon: it owns the player and the queue, and answers
// clients over a Unix socket in the protocol package's format.
package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"sync"
	"time"

	"encore/internal/analysis"
	"encore/internal/cover"
	"encore/internal/enrich"
	"encore/internal/library"
	"encore/internal/player"
	"encore/internal/protocol"
)

const (
	// failLimit stops playback after this many songs in a row fail, so a broken library
	// does not spin.
	failLimit = 3
	// quickEnd is how soon after starting a song's end counts as a failure: ffmpeg that
	// cannot decode a file ends the stream at once rather than erroring.
	quickEnd = time.Second
)

var ErrRunning = errors.New("already running")

type Player interface {
	Play(path string, duration, gain float64) error
	TogglePause()
	Seek(delta float64) error
	ChangeVolume(delta float64) float64
	Volume() float64
	Stop()
	State() player.State
	Position() float64
	Samples(count int) []float64
	Done() <-chan struct{}
}

// Enricher looks a song up online and saves what it finds; enrich.Enricher does.
type Enricher interface {
	Save(ctx context.Context, lib *library.Library, t library.Track) (library.Track, error)
}

type Server struct {
	// IdleTimeout, when set, is how long the server waits, stopped and with no client,
	// before it exits; otherwise the idle_minutes setting says, read at each check.
	IdleTimeout time.Duration
	idleCheck   time.Duration
	// NewEnricher builds the enrich pass from the current settings; nil leaves it off.
	NewEnricher  func(library.Settings) Enricher
	enrichEvery  time.Duration
	unenrichable map[string]bool
	Logf         func(format string, args ...any)
	// Analyze measures a song; analyzeEvery is how often a stopped server looks for one
	// that has not been measured.
	Analyze      func(ctx context.Context, path string) (analysis.Result, error)
	analyzeEvery time.Duration
	unanalyzable map[string]bool
	// FetchCover downloads a song's cover; nil leaves covers alone. coverEvery is how
	// often the server looks for a song without one, and noCover the songs whose fetch
	// failed, not tried again until it restarts.
	FetchCover func(ctx context.Context, id string) ([]byte, error)
	coverEvery time.Duration
	noCover    map[string]bool

	mu        sync.Mutex
	lib       *library.Library
	player    Player
	queue     *queue
	song      library.Track
	startedAt time.Time
	// loop belongs to song: it ends when another song starts or the music stops.
	loop bool
	// muted holds the player at 0; unmuted is the volume it returns to.
	muted   bool
	unmuted float64
	// listening is true while the song playing has a listen not yet recorded; listenBy is
	// who started it, and startBy who is asking for the song about to start.
	listening bool
	listenBy  string
	startBy   string
	failures  int
	err       string
	reloads   int
	// songs holds the names of queued songs once read, so the state sent with every frame
	// reads no files; nil marks a song that could not be read. It is emptied whenever reloads
	// moves.
	songs     map[string]*protocol.Song
	version   string
	started   time.Time
	conns     map[net.Conn]bool
	idleSince time.Time

	ln       net.Listener
	path     string
	quit     chan struct{}
	closed   chan struct{}
	quitOnce sync.Once
}

// New starts the player at the saved volume.
func New(lib *library.Library, p Player, version string) *Server {
	s := &Server{
		idleCheck:    time.Minute,
		enrichEvery:  3 * time.Second,
		unenrichable: map[string]bool{},
		Logf:         log.Printf,
		Analyze:      analysis.Analyze,
		analyzeEvery: 2 * time.Second,
		unanalyzable: map[string]bool{},
		coverEvery:   2 * time.Second,
		noCover:      map[string]bool{},
		songs:        map[string]*protocol.Song{},
		lib:          lib,
		player:       p,
		queue:        loadQueue(lib),
		version:      version,
		started:      time.Now(),
		conns:        map[net.Conn]bool{},
		quit:         make(chan struct{}),
		closed:       make(chan struct{}),
	}
	if v := lib.Settings().Volume; v != nil {
		p.ChangeVolume(*v - p.Volume())
	}
	return s
}

// Listen takes the socket at path. A server already answering there is ErrRunning; a
// socket file nobody answers on is left from a crash and is replaced.
func Listen(path string) (net.Listener, error) {
	if conn, err := net.Dial("unix", path); err == nil {
		conn.Close()
		return nil, ErrRunning
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("removing stale socket: %w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// Serve answers clients on ln until quit, a signal through Close, or the idle timeout.
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	s.ln, s.path, s.idleSince = ln, ln.Addr().String(), time.Now()
	s.mu.Unlock()
	if err := s.lib.TrimHistory(); err != nil {
		s.Logf("trimming the history: %v", err)
	}
	go s.followPlayer()
	go s.watchIdle()
	go s.analyzeWhileStopped()
	go s.fetchCovers()
	go s.enrichWhileStopped()
	s.Logf("serving %s on %s", s.lib.Dir, s.path)
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.quit:
				// Close may still be stopping the player and removing the socket.
				<-s.closed
				return nil
			default:
				return err
			}
		}
		go s.serveConn(conn)
	}
}

// Close stops the music, disconnects every client and removes the socket.
func (s *Server) Close() {
	s.quitOnce.Do(func() {
		close(s.quit)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.endListenLocked(s.player.Position())
		s.player.Stop()
		for conn := range s.conns {
			conn.Close()
		}
		if s.ln != nil {
			s.ln.Close()
			os.Remove(s.path)
		}
		s.Logf("stopped")
		close(s.closed)
	})
}

func (s *Server) serveConn(conn net.Conn) {
	s.mu.Lock()
	s.conns[conn] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.idleSince = time.Now()
		s.mu.Unlock()
		conn.Close()
	}()
	r := bufio.NewReader(conn)
	enc := json.NewEncoder(conn)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req protocol.Request
		reply := protocol.Reply{Error: "bad request: not JSON"}
		if json.Unmarshal(line, &req) == nil {
			reply = s.Do(req)
		}
		if enc.Encode(reply) != nil {
			return
		}
		if req.Cmd == protocol.Quit && reply.OK {
			go s.Close()
			return
		}
	}
}

// Do handles one request and returns the state after it.
func (s *Server) Do(req protocol.Request) protocol.Reply {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply, err := s.do(req)
	switch req.Cmd {
	case protocol.GetState, protocol.Frame, protocol.Hello:
	default:
		s.saveQueueLocked()
	}
	if err != nil {
		return protocol.Reply{Error: err.Error()}
	}
	reply.OK = true
	state := s.stateLocked()
	reply.State = &state
	return reply
}

func (s *Server) do(req protocol.Request) (protocol.Reply, error) {
	var reply protocol.Reply
	switch req.Cmd {
	case protocol.Hello, protocol.GetState, protocol.Frame:
	default:
		// A person or agent asking for something starts the count of failed songs over.
		s.failures = 0
		s.startBy = library.ByPerson
		if req.From == library.ByAgent {
			s.startBy = library.ByAgent
		}
	}
	switch req.Cmd {
	case protocol.Hello:
		if req.Library != "" && req.Library != s.lib.Dir {
			return reply, fmt.Errorf("the server plays from %s, not %s; stop it with encore server stop", s.lib.Dir, req.Library)
		}
		reply.Version, reply.PID, reply.Started = s.version, os.Getpid(), s.started.Format(time.RFC3339)
	case protocol.GetState, protocol.Quit:
	case protocol.Frame:
		if s.player.State() != player.Stopped {
			reply.Samples = protocol.EncodeSamples(s.player.Samples(min(max(req.Samples, 0), protocol.MaxSamples)))
		}
	case protocol.Play:
		if _, err := s.lib.Get(req.ID); err != nil {
			return reply, err
		}
		s.queue.playNow(req.ID)
		return reply, s.startLocked(req.ID)
	case protocol.PlayList:
		ids, err := s.ids(req.Source, req.Filter)
		if err != nil {
			return reply, err
		}
		if len(ids) == 0 {
			return reply, fmt.Errorf("%s has no songs", sourceName(req.Source))
		}
		s.queue.replace(ids)
		if req.ID != "" && !s.queue.startAt(req.ID) {
			return reply, fmt.Errorf("%s is not in %s", req.ID, sourceName(req.Source))
		}
		return reply, s.startLocked(s.queue.current())
	case protocol.Pause:
		if s.player.State() == player.Playing {
			s.player.TogglePause()
		}
	case protocol.Resume:
		return reply, s.resumeLocked()
	case protocol.Toggle:
		if s.player.State() != player.Stopped {
			s.player.TogglePause()
			break
		}
		return reply, s.resumeLocked()
	case protocol.Next:
		// The next song can be the same one, queued twice; next still leaves the loop.
		s.loop = false
		if id := s.queue.next(); id != "" {
			return reply, s.startLocked(id)
		}
		s.stopLocked()
	case protocol.Previous:
		if id := s.queue.previous(); id != "" {
			return reply, s.startLocked(id)
		}
	case protocol.Seek:
		switch {
		case req.To != nil:
			return reply, s.player.Seek(*req.To - s.player.Position())
		case req.By != nil:
			return reply, s.player.Seek(*req.By)
		}
		return reply, errors.New("seek needs to or by")
	case protocol.Mute:
		on := !s.muted
		if req.On != nil {
			on = *req.On
		}
		s.setMutedLocked(on)
	case protocol.Volume:
		// A change of volume is a wish to hear it, so it unmutes first.
		s.setMutedLocked(false)
		target := s.player.Volume()
		switch {
		case req.To != nil:
			target = *req.To
		case req.By != nil:
			target += *req.By
		default:
			return reply, errors.New("volume needs to or by")
		}
		v := s.player.ChangeVolume(min(max(target, 0), 1) - s.player.Volume())
		if err := s.lib.UpdateSettings(func(st *library.Settings) { st.Volume = &v }); err != nil {
			s.Logf("saving volume: %v", err)
		}
	case protocol.Shuffle:
		on := !s.queue.shuffle
		if req.On != nil {
			on = *req.On
		}
		s.queue.setShuffle(on)
	case protocol.Loop:
		on := !s.loop
		if req.On != nil {
			on = *req.On
		}
		if on && s.player.State() == player.Stopped {
			return reply, errors.New("nothing is playing to loop")
		}
		s.loop = on
	case protocol.Stop:
		s.stopLocked()
	case protocol.Enqueue:
		if _, err := s.lib.Get(req.ID); err != nil {
			return reply, err
		}
		s.queue.add(req.ID)
	case protocol.Dequeue:
		s.queue.remove(req.ID)
	case protocol.Move:
		if req.By == nil {
			return reply, errors.New("move needs by")
		}
		s.queue.move(req.ID, int(*req.By))
	case protocol.Reload:
		s.reloadLocked()
	default:
		return reply, fmt.Errorf("unknown command %q", req.Cmd)
	}
	return reply, nil
}

// ids lists the songs of source (a view, a playlist, or All songs when empty) narrowed by
// filter.
func (s *Server) ids(source, filter string) ([]string, error) {
	tracks, err := s.lib.Load()
	if err != nil {
		return nil, err
	}
	if v, ok := library.ParseView(source); ok {
		tracks = v.Songs(tracks, s.lib.Stats(), time.Now())
	} else if source != "" {
		p, err := s.lib.Playlist(source)
		if err != nil {
			return nil, err
		}
		tracks = p.Songs(tracks)
	} else {
		tracks = library.ByShelf(tracks)
	}
	if filter != "" {
		tracks = library.Match(tracks, filter)
	}
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.ID
	}
	return ids, nil
}

// resumeLocked unpauses, restarts the queue's song, or with no queue yet plays All songs
// from the top, so a hotkey bound to toggle starts music from nothing.
func (s *Server) resumeLocked() error {
	switch {
	case s.player.State() == player.Paused:
		s.player.TogglePause()
	case s.player.State() == player.Playing:
	case s.queue.startable() != "":
		return s.startLocked(s.queue.current())
	default:
		return errors.New("the queue is empty: play a song, or add one with e")
	}
	return nil
}

// startLocked plays id, moving on through the queue past songs that fail, up to failLimit.
func (s *Server) startLocked(id string) error {
	s.err = ""
	for {
		err := s.playLocked(id)
		if err == nil {
			return nil
		}
		s.failures++
		s.Logf("skipping %s: %v", id, err)
		s.err = err.Error()
		if s.failures >= failLimit {
			return s.giveUpLocked()
		}
		if id = s.queue.next(); id == "" {
			return s.giveUpLocked()
		}
	}
}

func (s *Server) playLocked(id string) error {
	t, err := s.lib.Get(id)
	if err != nil {
		return err
	}
	gain := 0.0
	if t.Gain != nil && s.lib.Settings().LevelOn() {
		gain = *t.Gain
	}
	if s.player.State() != player.Stopped {
		s.endListenLocked(s.player.Position())
	}
	if err := s.player.Play(s.lib.AudioPath(id), t.Duration, gain); err != nil {
		return fmt.Errorf("playing %s: %w", t.Name(), err)
	}
	if t.ID != s.song.ID {
		s.loop = false
	}
	s.song, s.startedAt = t, time.Now()
	s.listening, s.listenBy = true, s.startBy
	return nil
}

// endListenLocked records how much of the playing song was heard. A song that ends by
// itself at once is a broken file, and followPlayer drops its listen before this runs.
func (s *Server) endListenLocked(seconds float64) {
	if !s.listening || s.song.ID == "" {
		return
	}
	s.listening = false
	err := s.lib.RecordListen(library.Listen{ID: s.song.ID, At: s.startedAt, Seconds: seconds, Of: s.song.Duration, By: s.listenBy})
	if err != nil {
		s.Logf("recording a listen: %v", err)
	}
}

func (s *Server) stopLocked() {
	s.endListenLocked(s.player.Position())
	s.player.Stop()
	s.loop = false
}

func (s *Server) giveUpLocked() error {
	s.stopLocked()
	s.err = fmt.Sprintf("stopped after %d songs failed in a row; last: %s", s.failures, s.err)
	s.failures = 0
	return errors.New(s.err)
}

// followPlayer plays the next song in the queue each time one ends, or the same one again
// while it loops.
func (s *Server) followPlayer() {
	for {
		select {
		case <-s.quit:
			return
		case <-s.player.Done():
		}
		s.mu.Lock()
		if time.Since(s.startedAt) >= quickEnd {
			s.endListenLocked(s.song.Duration)
		} else {
			s.listening = false
		}
		s.startBy = library.ByQueue
		if time.Since(s.startedAt) < quickEnd {
			s.failures++
			s.err = "skipped " + s.song.Name() + ": it ended as soon as it started"
			s.Logf("%s", s.err)
		} else {
			s.failures = 0
		}
		id := s.song.ID
		// A song that ended as soon as it started would fail again, so it isn't repeated.
		if !s.loop || s.failures > 0 {
			id = s.queue.next()
		}
		switch {
		case s.failures >= failLimit:
			s.giveUpLocked()
		case id != "":
			if err := s.startLocked(id); err != nil {
				s.Logf("%v", err)
			}
		default:
			s.stopLocked()
		}
		s.saveQueueLocked()
		s.mu.Unlock()
	}
}

// reloadLocked takes deleted songs out of the queue: a deleted current song gives way to
// the next.
func (s *Server) reloadLocked() {
	s.libraryChangedLocked()
	if !s.lib.Has(s.song.ID) {
		// The song playing was deleted: nothing about it is left to record.
		s.listening = false
	}
	if !s.queue.keep(s.lib.Has) {
		if t, err := s.lib.Get(s.queue.current()); err == nil {
			s.song = t
		}
		return
	}
	if s.player.State() == player.Stopped {
		return
	}
	if id := s.queue.current(); id != "" {
		if err := s.startLocked(id); err != nil {
			s.Logf("%v", err)
		}
		return
	}
	s.stopLocked()
}

// analyzeWhileStopped measures, one at a time, songs with no gain or measured by an older
// analysis, only while
// nothing is playing or paused. Each one bumps the library count, so an open TUI picks up
// the outline.
func (s *Server) analyzeWhileStopped() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-s.quit
		cancel()
	}()
	t := time.NewTicker(s.analyzeEvery)
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-t.C:
		}
		id := s.nextToAnalyze()
		if id == "" {
			continue
		}
		res, err := s.Analyze(ctx, s.lib.AudioPath(id))
		s.mu.Lock()
		switch {
		case ctx.Err() != nil:
		case err != nil:
			s.unanalyzable[id] = true
			s.Logf("%v", err)
		default:
			if err := s.lib.SaveAnalysis(id, res.Gain, res.Outline, res.Features); err != nil {
				s.Logf("saving the analysis of %s: %v", id, err)
				s.unanalyzable[id] = true
			}
			s.libraryChangedLocked()
		}
		s.mu.Unlock()
	}
}

// nextToAnalyze reads the library without holding s.mu, so requests are answered while it
// scans; it checks the player again once the scan is done.
func (s *Server) nextToAnalyze() string {
	if !s.stopped() {
		return ""
	}
	tracks, err := s.lib.Load()
	if err != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.player.State() != player.Stopped {
		return ""
	}
	for _, t := range tracks {
		stale := t.Gain == nil || t.Analysis == nil || t.Analysis.V < analysis.Version
		if stale && !s.unanalyzable[t.ID] {
			return t.ID
		}
	}
	return ""
}

// fetchCovers gets each song's cover art, one at a time, the playing song first. Covers
// are small and come from YouTube, where the song came from, so this runs while music plays.
func (s *Server) fetchCovers() {
	if s.FetchCover == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-s.quit
		cancel()
	}()
	t := time.NewTicker(s.coverEvery)
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-t.C:
		}
		id := s.nextCover()
		if id == "" {
			continue
		}
		jpg, err := s.FetchCover(ctx, id)
		switch {
		case ctx.Err() != nil:
		case errors.Is(err, cover.ErrNone):
			err = s.lib.SaveCover(id, nil)
		case err == nil:
			err = s.lib.SaveCover(id, jpg)
		}
		if err != nil && ctx.Err() == nil {
			s.mu.Lock()
			s.noCover[id] = true
			s.mu.Unlock()
			s.Logf("cover for %s: %v", id, err)
		}
	}
}

// nextCover copies what it needs from the server's state and then reads the library
// without holding s.mu.
func (s *Server) nextCover() string {
	s.mu.Lock()
	current, failed := s.queue.current(), maps.Clone(s.noCover)
	s.mu.Unlock()
	wants := func(id string) bool {
		return cover.HasOne(id) && !failed[id] && !s.lib.CoverLookedUp(id)
	}
	if current != "" && wants(current) {
		return current
	}
	tracks, err := s.lib.Load()
	if err != nil {
		return ""
	}
	for _, t := range tracks {
		if wants(t.ID) {
			return t.ID
		}
	}
	return ""
}

// enrichWhileStopped looks songs up online, one at a time, while nothing plays, when the
// person has turned enrich on. A song whose lookup fails is not tried again until the
// server restarts.
func (s *Server) enrichWhileStopped() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-s.quit
		cancel()
	}()
	t := time.NewTicker(s.enrichEvery)
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-t.C:
		}
		settings := s.lib.Settings()
		if s.NewEnricher == nil || !settings.EnrichOn() {
			continue
		}
		track, ok := s.nextToEnrich()
		if !ok {
			continue
		}
		_, err := s.NewEnricher(settings).Save(ctx, s.lib, track)
		s.mu.Lock()
		switch {
		case ctx.Err() != nil:
		case err != nil:
			s.unenrichable[track.ID] = true
			s.Logf("enriching %s: %v", track.Name(), err)
		default:
			s.libraryChangedLocked()
		}
		s.mu.Unlock()
	}
}

// nextToEnrich reads the library without holding s.mu, as nextToAnalyze does.
func (s *Server) nextToEnrich() (library.Track, bool) {
	if !s.stopped() {
		return library.Track{}, false
	}
	tracks, err := s.lib.Load()
	if err != nil {
		return library.Track{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.player.State() != player.Stopped {
		return library.Track{}, false
	}
	now := time.Now()
	for _, t := range tracks {
		if enrich.Due(t, now) && !s.unenrichable[t.ID] {
			return t, true
		}
	}
	return library.Track{}, false
}

func (s *Server) stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.player.State() == player.Stopped
}

func (s *Server) watchIdle() {
	t := time.NewTicker(s.idleCheck)
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case <-t.C:
		}
		s.mu.Lock()
		busy := len(s.conns) > 0 || s.player.State() != player.Stopped
		if busy {
			s.idleSince = time.Now()
		}
		timeout := s.IdleTimeout
		if timeout == 0 {
			timeout = time.Duration(s.lib.Settings().Idle()) * time.Minute
		}
		idle := !busy && timeout > 0 && time.Since(s.idleSince) >= timeout
		s.mu.Unlock()
		if idle {
			s.Logf("idle for %v; exiting", timeout)
			s.Close()
			return
		}
	}
}

// setMutedLocked silences the player or brings it back to the volume it had.
func (s *Server) setMutedLocked(on bool) {
	switch {
	case on && !s.muted:
		s.unmuted = s.player.Volume()
		s.player.ChangeVolume(-s.unmuted)
	case !on && s.muted:
		s.player.ChangeVolume(s.unmuted - s.player.Volume())
	}
	s.muted = on
}

func (s *Server) volumeLocked() float64 {
	if s.muted {
		return s.unmuted
	}
	return s.player.Volume()
}

func (s *Server) stateLocked() protocol.State {
	st := protocol.State{
		State:   s.player.State().String(),
		Volume:  s.volumeLocked(),
		Muted:   s.muted,
		Shuffle: s.queue.shuffle,
		Loop:    s.loop,
		Queue:   protocol.Queue{Index: s.queue.index, Length: len(s.queue.ids)},
		Library: s.reloads,
		Error:   s.err,
	}
	coming := s.queue.coming()
	for _, id := range coming[:min(len(coming), protocol.UpNextShown)] {
		song, read := s.songs[id]
		if !read {
			if t, err := s.lib.Get(id); err == nil {
				song = &protocol.Song{ID: t.ID, Artist: t.Artist, Title: t.Title, Duration: t.Duration}
			}
			s.songs[id] = song
		}
		if song != nil {
			st.Queue.UpNext = append(st.Queue.UpNext, *song)
		}
	}
	if st.State != protocol.Stopped {
		st.Position = s.player.Position()
		st.Song = &protocol.Song{ID: s.song.ID, Artist: s.song.Artist, Title: s.song.Title, Duration: s.song.Duration}
	}
	return st
}

// libraryChangedLocked tells clients, through the state's library count, that the library
// changed, and forgets the song names read before it.
func (s *Server) libraryChangedLocked() {
	s.reloads++
	clear(s.songs)
}

func sourceName(source string) string {
	if v, ok := library.ParseView(source); ok {
		return v.Name()
	}
	if source == "" {
		return "All songs"
	}
	return source
}

// saveQueueLocked keeps the queue in the library, so a restarted server has it.
func (s *Server) saveQueueLocked() {
	if err := s.lib.SaveQueue(library.SavedQueue{IDs: s.queue.ids, Index: s.queue.index}); err != nil {
		s.Logf("saving the queue: %v", err)
	}
}
