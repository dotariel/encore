// Package protocol is the wire format between the playback server and its clients:
// newline-delimited JSON, one Request answered by one Reply, any number per connection.
package protocol

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	Hello    = "hello"
	GetState = "state"
	Frame    = "frame"
	Play     = "play"
	PlayList = "play_list"
	Pause    = "pause"
	Resume   = "resume"
	Toggle   = "toggle"
	Next     = "next"
	Previous = "previous"
	Seek     = "seek"
	Volume   = "volume"
	Shuffle  = "shuffle"
	Stop     = "stop"
	Reload   = "reload"
	Quit     = "quit"
	Enqueue  = "enqueue"
	// Mute silences the music without losing the volume: On sets it, none toggles it.
	Mute = "mute"
	// Loop repeats the playing song until another plays or the music stops: On sets it,
	// none toggles it.
	Loop = "loop"
	// Dequeue removes a coming song from the queue, or every coming song when ID is empty.
	Dequeue = "dequeue"
	// Move shifts a coming song By places in the queue.
	Move = "move"
)

const (
	Stopped = "stopped"
	Playing = "playing"
	Paused  = "paused"
)

// MaxSamples caps a frame's samples, about 90ms of audio.
const MaxSamples = 4096

type Request struct {
	Cmd     string   `json:"cmd"`
	ID      string   `json:"id,omitempty"`
	Source  string   `json:"source,omitempty"`
	Filter  string   `json:"filter,omitempty"`
	To      *float64 `json:"to,omitempty"`
	By      *float64 `json:"by,omitempty"`
	On      *bool    `json:"on,omitempty"`
	Samples int      `json:"samples,omitempty"`
	// Library is the client's library directory, checked by hello against the server's.
	Library string `json:"library,omitempty"`
	// From says who is asking: "person" (the default) or "agent", so the history knows
	// who started each song.
	From string `json:"from,omitempty"`
}

type Reply struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	State   *State `json:"state,omitempty"`
	Version string `json:"version,omitempty"`
	PID     int    `json:"pid,omitempty"`
	Started string `json:"started,omitempty"`
	// Samples are the frame's mono samples as base64 little-endian int16.
	Samples string `json:"samples,omitempty"`
}

type State struct {
	State    string  `json:"state"`
	Song     *Song   `json:"song,omitempty"`
	Position float64 `json:"position"`
	Volume   float64 `json:"volume"`
	Shuffle  bool    `json:"shuffle"`
	Loop     bool    `json:"loop"`
	// Muted is true while the music is silenced; Volume is still the level it returns to.
	Muted bool  `json:"muted"`
	Queue Queue `json:"queue"`
	// Library counts reloads, so a client that sees it change re-reads its own list.
	Library int    `json:"library"`
	Error   string `json:"error,omitempty"`
}

type Song struct {
	ID       string  `json:"id"`
	Artist   string  `json:"artist"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
}

// Queue says where the playing song came from: a playlist, or All songs when Source is
// empty, narrowed by Filter.
// Queue is where the music is in the songs asked for: Index is the current song's place
// (-1 before the first, Length once the last ended), UpNext the songs after it, at most
// UpNextShown of them.
type Queue struct {
	Index  int    `json:"index"`
	Length int    `json:"length"`
	UpNext []Song `json:"up_next,omitempty"`
}

// UpNextShown caps the songs a state lists after the current one.
const UpNextShown = 200

func Float(v float64) *float64 { return &v }

func Bool(v bool) *bool { return &v }

// SocketPath is ENCORE_SOCKET when set, else encore.sock in XDG_RUNTIME_DIR, else a
// per-user name in the temp directory.
func SocketPath() string {
	if p := os.Getenv("ENCORE_SOCKET"); p != "" {
		return p
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "encore.sock")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("encore-%d.sock", os.Getuid()))
}

func EncodeSamples(samples []float64) string {
	buf := make([]byte, 2*len(samples))
	for i, s := range samples {
		v := int16(math.Round(min(max(s, -1), 1) * 32767))
		binary.LittleEndian.PutUint16(buf[2*i:], uint16(v))
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// DecodeSamples returns nil for anything that is not whole int16 samples.
func DecodeSamples(encoded string) []float64 {
	buf, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(buf)%2 != 0 {
		return nil
	}
	out := make([]float64, len(buf)/2)
	for i := range out {
		out[i] = float64(int16(binary.LittleEndian.Uint16(buf[2*i:]))) / 32767
	}
	return out
}

// ParseTime reads a place in a song: seconds ("90") or minutes and seconds ("1:30").
func ParseTime(text string) (float64, error) {
	minutes, seconds, found := strings.Cut(strings.TrimSpace(text), ":")
	if !found {
		minutes, seconds = "0", minutes
	}
	m, errM := strconv.Atoi(minutes)
	s, errS := strconv.ParseFloat(seconds, 64)
	if errM != nil || errS != nil || m < 0 || s < 0 {
		return 0, fmt.Errorf("%q is not a time like 90 or 1:30", text)
	}
	return float64(m*60) + s, nil
}
