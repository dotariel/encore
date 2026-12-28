package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"encore/internal/analysis"
	"encore/internal/library"
	"encore/internal/player"
	"encore/internal/protocol"
	"encore/internal/server"
)

// stubPlayer plays nothing; it keeps the state a server asks for.
type stubPlayer struct {
	state    player.State
	volume   float64
	position float64
}

func (s *stubPlayer) Play(string, float64, float64) error {
	s.state, s.position = player.Playing, 0
	return nil
}

func (s *stubPlayer) TogglePause() {
	s.state = map[player.State]player.State{player.Playing: player.Paused, player.Paused: player.Playing}[s.state]
}

func (s *stubPlayer) Seek(delta float64) error {
	s.position += delta
	return nil
}

func (s *stubPlayer) ChangeVolume(delta float64) float64 {
	s.volume += delta
	return s.volume
}

func (s *stubPlayer) Volume() float64         { return s.volume }
func (s *stubPlayer) Stop()                   { s.state = player.Stopped }
func (s *stubPlayer) State() player.State     { return s.state }
func (s *stubPlayer) Position() float64       { return s.position }
func (s *stubPlayer) Samples(n int) []float64 { return make([]float64, n) }
func (s *stubPlayer) Done() <-chan struct{}   { return nil }

// sockPath is short enough for macOS, which caps socket paths at 104 bytes.
func sockPath(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "tl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "s.sock")
}

// serving runs a server over the test library on the test socket, playing the first song.
func serving(t *testing.T, lib string) *server.Server {
	s := server.New(library.NewLibrary(lib), &stubPlayer{volume: 1}, Version())
	s.Logf = func(string, ...any) {}
	ln, err := server.Listen(protocol.SocketPath())
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(ln)
	t.Cleanup(s.Close)
	s.Do(protocol.Request{Cmd: protocol.PlayList, ID: "aaaaaaaaaaa"})
	return s
}

func TestPlaybackCommandsWithNoServerSayNothingIsPlaying(t *testing.T) {
	beforeEach(t)
	testCases := []struct {
		args []string
		want string
	}{
		{[]string{"pause"}, "Nothing playing.\n"},
		{[]string{"next"}, "Nothing playing.\n"},
		{[]string{"volume", "+10"}, "Nothing playing.\n"},
		{[]string{"mute"}, "Nothing playing.\n"},
		{[]string{"status"}, "stopped\n"},
		{[]string{"status", "--json"}, `"state":"stopped"`},
		{[]string{"server", "stop"}, "No server running.\n"},
		{[]string{"server", "status"}, "No server running.\n"},
	}

	for _, tc := range testCases {
		r := runCLI("", tc.args...)
		if r.code != 0 || !strings.Contains(r.out, tc.want) {
			t.Errorf("%v: code %d out %q err %q, want %q", tc.args, r.code, r.out, r.err, tc.want)
		}
	}
}

func TestResumeWithNoServerTriesToStartOne(t *testing.T) {
	beforeEach(t)

	r := runCLI("", "resume")

	if r.code != 1 || !strings.Contains(r.err, "could not start the server: tests never start a real server") {
		t.Errorf("code %d err %q", r.code, r.err)
	}
}

func TestPlaybackCommandsDriveARunningServer(t *testing.T) {
	lib, _ := beforeEach(t)
	serving(t, lib)

	status := runCLI("", "status")
	next := runCLI("", "next")
	paused := runCLI("", "pause")
	runCLI("", "volume", "30")
	runCLI("", "seek", "1:30")
	var st protocol.State
	json.Unmarshal([]byte(runCLI("", "status", "--json").out), &st)

	if status.out != "▶ Kenny Loggins - Danger Zone  0:00 / 3:35\n" || !strings.Contains(next.out, "Shakira") || !strings.HasPrefix(paused.out, "⏸") {
		t.Errorf("status %q next %q paused %q", status.out, next.out, paused.out)
	}
	if !sameFloat(&st.Volume, protocol.Float(0.3)) || st.Position != 90 || st.Song.ID != "bbbbbbbbbbb" {
		t.Errorf("state %+v", st)
	}
	if info := runCLI("", "server", "status"); !strings.Contains(info.out, "pid ") {
		t.Errorf("server status %q", info.out)
	}
}

func TestLibraryCommandsTellARunningServer(t *testing.T) {
	lib, _ := beforeEach(t)
	s := serving(t, lib)

	r := runCLI("", "rename", "1", "Kenny Loggins - Footloose")

	st := s.Do(protocol.Request{Cmd: protocol.GetState}).State
	if r.code != 0 || st.Library != 1 || st.Song.Title != "Footloose" {
		t.Errorf("code %d library %d song %+v", r.code, st.Library, st.Song)
	}
}

func TestServerStopEndsARunningServer(t *testing.T) {
	lib, _ := beforeEach(t)
	serving(t, lib)

	r := runCLI("", "server", "stop")
	after := runCLI("", "status")

	if r.code != 0 || after.out != "stopped\n" {
		t.Errorf("stop code %d err %q; status after %q", r.code, r.err, after.out)
	}
}

func TestVolumeAndSeekArguments(t *testing.T) {
	testCases := []struct {
		volume, seek string
		to, by       *float64
		bad          bool
	}{
		{volume: "30", to: protocol.Float(0.3)},
		{volume: "+10", by: protocol.Float(0.1)},
		{volume: "-10", by: protocol.Float(-0.1)},
		{volume: "loud", bad: true},
		{seek: "1:30", to: protocol.Float(90)},
		{seek: "45", to: protocol.Float(45)},
		{seek: "+15", by: protocol.Float(15)},
		{seek: "-15", by: protocol.Float(-15)},
		{seek: "1:xx", bad: true},
	}

	for _, tc := range testCases {
		req, err := volumeRequest(tc.volume)
		if tc.seek != "" {
			req, err = seekRequest(tc.seek)
		}
		if (err != nil) != tc.bad || !sameFloat(req.To, tc.to) || !sameFloat(req.By, tc.by) {
			t.Errorf("volume %q seek %q: req %+v err %v", tc.volume, tc.seek, req, err)
		}
	}
}

func sameFloat(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	d := *a - *b
	return d < 1e-9 && d > -1e-9
}

func TestAnalyzeMeasuresSongsWithoutAGainAndTellsTheServer(t *testing.T) {
	lib, _ := beforeEach(t)
	s := serving(t, lib)
	original := analyzeSong
	defer func() { analyzeSong = original }()
	analyzeSong = func(_ context.Context, path string) (analysis.Result, error) {
		if strings.Contains(path, "bbbb") {
			return analysis.Result{}, errors.New("broken file")
		}
		return analysis.Result{Gain: -2, Outline: []byte{1}}, nil
	}

	r := runCLI("", "analyze")

	l := library.NewLibrary(lib)
	a, _ := l.Get("aaaaaaaaaaa")
	if r.code != 0 || a.Gain == nil || *a.Gain != -2 || !strings.Contains(r.out, "2. Shakira - Dai Dai: broken file") || !strings.Contains(r.out, "Analyzed 1 songs.") {
		t.Errorf("code %d out %q gain %v", r.code, r.out, a.Gain)
	}
	if st := s.Do(protocol.Request{Cmd: protocol.GetState}).State; st.Library != 1 {
		t.Errorf("library count %d, want the server told", st.Library)
	}
}

func TestEnqueueAddsASongToTheEndOfTheQueue(t *testing.T) {
	lib, _ := beforeEach(t)
	s := serving(t, lib)
	before := len(s.Do(protocol.Request{Cmd: protocol.GetState}).State.Queue.UpNext)

	r := runCLI("", "enqueue", "shakira")

	up := s.Do(protocol.Request{Cmd: protocol.GetState}).State.Queue.UpNext
	if r.code != 0 || len(up) != before+1 || up[len(up)-1].Title != "Dai Dai" {
		t.Errorf("code %d err %q up next %+v", r.code, r.err, up)
	}
}

func TestMuteAndLoopFromTheCommandLine(t *testing.T) {
	lib, _ := beforeEach(t)
	serving(t, lib)
	testCases := []struct {
		cmd  string
		mark string
	}{
		{"mute", "(muted)"},
		{"loop", "(loop)"},
	}

	for _, tc := range testCases {
		on := runCLI("", tc.cmd, "on")
		toggled := runCLI("", tc.cmd)
		bad := runCLI("", tc.cmd, "loud")
		if !strings.Contains(on.out, tc.mark) || strings.Contains(toggled.out, tc.mark) || bad.code != 2 || !strings.Contains(bad.err, tc.cmd+" takes on, off") {
			t.Errorf("%s: on %q toggled %q bad %d %q", tc.cmd, on.out, toggled.out, bad.code, bad.err)
		}
	}
}
