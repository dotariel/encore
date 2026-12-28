package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"encore/internal/analysis"
	"encore/internal/client"
	"encore/internal/cover"
	"encore/internal/fetch"
	"encore/internal/library"
	"encore/internal/mcp"
	"encore/internal/mediakeys"
	"encore/internal/player"
	"encore/internal/protocol"
	"encore/internal/server"
	"encore/internal/tui"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// logLimit is how much of the server log is kept at each start.
const logLimit = 1 << 20

// newClient is swapped in tests to point at a socket of their own.
var newClient = func(lib *library.Library) *client.Client {
	return client.New(protocol.SocketPath(), lib.Dir)
}

// version is set at link time for a release build (-X encore/internal/cli.version=v1.2.3).
var version string

// Version is the release a build was cut from, else this build's VCS revision, marked when built from uncommitted changes, so a
// client can tell a server from an older build.
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	var rev string
	dirty := false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	rev = rev[:min(len(rev), 12)]
	if dirty {
		rev += "+dirty"
	}
	return rev
}

func runServer(lib *library.Library, args []string, stdio IO) int {
	if len(args) == 0 {
		return fail(stdio, serve(lib, stdio))
	}
	switch args[0] {
	case "stop":
		_, err := newClient(lib).Do(protocol.Request{Cmd: protocol.Quit}, false)
		if errors.Is(err, client.ErrNoServer) {
			fmt.Fprintln(stdio.Out, "No server running.")
			return 0
		}
		return fail(stdio, err)
	case "status":
		reply, err := newClient(lib).Do(protocol.Request{Cmd: protocol.Hello, Library: lib.Dir}, false)
		if errors.Is(err, client.ErrNoServer) {
			fmt.Fprintln(stdio.Out, "No server running.")
			return 0
		}
		if err != nil {
			return fail(stdio, err)
		}
		fmt.Fprintf(stdio.Out, "pid %d, version %s, up since %s\nsocket %s\nlog %s\n",
			reply.PID, reply.Version, reply.Started, protocol.SocketPath(), client.LogPath())
		return 0
	}
	return usageError(stdio, "unknown server command "+args[0])
}

func serve(lib *library.Library, stdio IO) error {
	logFile, err := openLog(client.LogPath())
	if err != nil {
		return err
	}
	defer logFile.Close()
	log.SetOutput(logFile)
	ln, err := server.Listen(protocol.SocketPath())
	if errors.Is(err, server.ErrRunning) {
		fmt.Fprintln(stdio.Out, "already running")
		return nil
	}
	if err != nil {
		log.Printf("listening: %v", err)
		return err
	}
	p, err := player.New()
	if err != nil {
		ln.Close()
		os.Remove(protocol.SocketPath())
		log.Printf("%v", err)
		return err
	}
	s := server.New(lib, p, Version())
	s.NewEnricher = newEnricher
	client := &http.Client{Timeout: 20 * time.Second}
	s.FetchCover = func(ctx context.Context, id string) ([]byte, error) {
		return cover.Fetch(ctx, client, cover.URL(id))
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-signals
		s.Close()
	}()
	served := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		served <- s.Serve(ln)
		close(done)
	}()
	mediakeys.Run(s.Do, func() bool { return lib.Settings().MediaKeysOn() }, lib.CoverPath, done)
	return <-served
}

// openLog opens the server log for appending, first cutting it to its last logLimit bytes.
func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if data, err := os.ReadFile(path); err == nil && len(data) > logLimit {
		os.WriteFile(path, data[len(data)-logLimit:], 0o644)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(f, "%s started, version %s, pid %d\n", time.Now().Format(time.RFC3339), Version(), os.Getpid())
	return f, nil
}

// control sends one playback command. Only resume and toggle start a server; the rest
// have nothing to act on without one.
func control(lib *library.Library, req protocol.Request, stdio IO) int {
	start := req.Cmd == protocol.Resume || req.Cmd == protocol.Toggle
	reply, err := newClient(lib).Do(req, start)
	if errors.Is(err, client.ErrNoServer) {
		fmt.Fprintln(stdio.Out, "Nothing playing.")
		return 0
	}
	if err != nil {
		return fail(stdio, err)
	}
	printState(stdio.Out, *reply.State)
	return 0
}

// status never starts a server, so a status bar can poll it.
func status(lib *library.Library, asJSON bool, stdio IO) int {
	st := protocol.State{State: protocol.Stopped}
	reply, err := newClient(lib).Do(protocol.Request{Cmd: protocol.GetState}, false)
	switch {
	case err == nil:
		st = *reply.State
	case !errors.Is(err, client.ErrNoServer):
		return fail(stdio, err)
	}
	if asJSON {
		json.NewEncoder(stdio.Out).Encode(st)
		return 0
	}
	printState(stdio.Out, st)
	return 0
}

func printState(w io.Writer, st protocol.State) {
	if st.Song == nil || st.State == protocol.Stopped {
		fmt.Fprintln(w, "stopped")
		return
	}
	icon := "▶"
	if st.State == protocol.Paused {
		icon = "⏸"
	}
	name := st.Song.Title
	if st.Song.Artist != "" {
		name = st.Song.Artist + " - " + name
	}
	modes := ""
	if st.Muted {
		modes += "  (muted)"
	}
	if st.Loop {
		modes += "  (loop)"
	}
	fmt.Fprintf(w, "%s %s  %s / %s%s\n", icon, name, tui.FormatDuration(st.Position), tui.FormatDuration(st.Song.Duration), modes)
}

// volumeRequest reads "+10", "-10" or "30" as percent.
func volumeRequest(arg string) (protocol.Request, error) {
	n, err := strconv.ParseFloat(arg, 64)
	if err != nil {
		return protocol.Request{}, fmt.Errorf("volume takes a percent like 30, +10 or -10, not %q", arg)
	}
	req := protocol.Request{Cmd: protocol.Volume}
	if strings.HasPrefix(arg, "+") || strings.HasPrefix(arg, "-") {
		req.By = protocol.Float(n / 100)
	} else {
		req.To = protocol.Float(n / 100)
	}
	return req, nil
}

// seekRequest reads "+15" or "-15" as seconds from here, "90" or "1:30" as a place in the song.
func seekRequest(arg string) (protocol.Request, error) {
	req := protocol.Request{Cmd: protocol.Seek}
	bad := fmt.Errorf("seek takes seconds like +15 or -15, or a time like 1:30, not %q", arg)
	if strings.HasPrefix(arg, "+") || strings.HasPrefix(arg, "-") {
		n, err := strconv.ParseFloat(arg, 64)
		if err != nil {
			return req, bad
		}
		req.By = protocol.Float(n)
		return req, nil
	}
	to, err := protocol.ParseTime(arg)
	if err != nil {
		return req, bad
	}
	req.To = protocol.Float(to)
	return req, nil
}

// serveMCP speaks MCP on stdin and stdout until the agent disconnects.
func serveMCP(lib, leaf *library.Library) error {
	c := newClient(lib)
	defer c.Close()
	if err := lib.TrimAgentLog(); err != nil {
		fmt.Fprintln(os.Stderr, "trimming the agent log:", err)
	}
	s, disconnected := mcp.NewServer(lib, leaf, fetch.NewFetcher(lib), c, lyricsLooker, newSimilar(lib), Version())
	defer disconnected()
	return s.Run(context.Background(), &sdk.StdioTransport{})
}

// analyzeSong is swapped in tests, which never run ffmpeg.
var analyzeSong = analysis.Analyze

// analyzeLibrary measures every song not yet analyzed, or every song with all, printing
// one line each.
func analyzeLibrary(lib *library.Library, all bool, stdio IO) error {
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	done := 0
	for _, t := range tracks {
		if t.Gain != nil && t.Analysis != nil && t.Analysis.V >= analysis.Version && !all {
			continue
		}
		res, err := analyzeSong(ctx, lib.AudioPath(t.ID))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			err = lib.SaveAnalysis(t.ID, res.Gain, res.Outline, res.Features)
		}
		if err != nil {
			fmt.Fprintf(stdio.Out, "%3d. %s: %v\n", t.N, t.Name(), err)
			continue
		}
		done++
		fmt.Fprintf(stdio.Out, "%3d. %s  %+.1f dB\n", t.N, t.Name(), res.Gain)
	}
	fmt.Fprintf(stdio.Out, "Analyzed %d songs.\n", done)
	return nil
}

// enqueue puts a song after the playing one, ahead of the queue.
func enqueue(lib *library.Library, query string, stdio IO) int {
	tracks, err := lib.Load()
	if err != nil {
		return fail(stdio, err)
	}
	t, err := library.One(tracks, query)
	if err != nil {
		return fail(stdio, err)
	}
	return control(lib, protocol.Request{Cmd: protocol.Enqueue, ID: t.ID}, stdio)
}

// changed tells a running server the library changed; with none running there is nobody to tell.
func changed(lib *library.Library) {
	newClient(lib).Do(protocol.Request{Cmd: protocol.Reload}, false)
}
