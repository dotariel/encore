//go:build screenshots

package tui

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"encore/internal/library"
	"encore/internal/protocol"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// The README's screenshots: the real player, drawn in full color from a demo library of
// made-up artists, so no real lyrics or anyone's library appear. make screenshots runs this
// with ENCORE_SCREENSHOTS set to the folder for the SVG files.

type demoSong struct {
	id, artist, title string
	seconds           float64
	tags              []string
	genres, moods     []string
	year              int
	bpm               int
	energy, bright    float64
	key, mode         string
	liked             *bool
}

func yesPtr() *bool { v := true; return &v }

var demoSongs = []demoSong{
	{"neonharbor1", "The Midnight Static", "Neon Harbor", 247, []string{"deep-work"}, []string{"synthwave"}, []string{"dreamy"}, 2021, 104, 0.58, 0.62, "A", "minor", yesPtr()},
	{"glassbridge", "Juniper Vale", "Glass Bridge", 213, []string{"database-work", "deep-work"}, []string{"ambient", "electronic"}, []string{"calm"}, 2019, 92, 0.31, 0.44, "D", "major", nil},
	{"lowtideruns", "Ostrava Lights", "Low Tide Runs", 198, nil, []string{"indie rock"}, []string{"upbeat"}, 2016, 128, 0.74, 0.69, "E", "major", nil},
	{"copperfield", "Marlow & The Kites", "Copperfield", 236, []string{"deploy-celebration"}, []string{"funk"}, []string{"energetic"}, 1984, 118, 0.81, 0.73, "G", "major", yesPtr()},
	{"slowsignals", "Ana Teodoro", "Slow Signals", 302, []string{"code-review"}, []string{"jazz"}, []string{"mellow"}, 2008, 76, 0.22, 0.35, "F", "major", nil},
	{"paperplanet", "Harbor Lights Collective", "Paper Planet", 189, nil, []string{"pop"}, []string{"happy"}, 2023, 122, 0.66, 0.71, "C", "major", nil},
	{"northcurren", "Kestrel Bay", "North Current", 274, []string{"deep-work"}, []string{"post-rock"}, []string{"atmospheric"}, 2014, 88, 0.47, 0.52, "B", "minor", nil},
}

func writeDemoLibrary(t *testing.T) *library.Library {
	lib := library.NewLibrary(t.TempDir())
	for _, s := range demoSongs {
		gain := -3.2
		tr := library.Track{ID: s.id, Artist: s.artist, Title: s.title, Duration: s.seconds, Gain: &gain,
			Tags: s.tags, Genres: s.genres, Moods: s.moods, Year: s.year, Liked: s.liked,
			Analysis: &library.Features{V: 2, BPM: s.bpm, BPMConfidence: 0.8, Energy: s.energy, Brightness: s.bright,
				Key: s.key, Mode: s.mode, Intro: 6, LRA: 5.5}}
		meta, _ := json.Marshal(tr)
		os.WriteFile(filepath.Join(lib.Dir, s.id+".json"), meta, 0o644)
		os.WriteFile(filepath.Join(lib.Dir, s.id+".m4a"), make([]byte, 3_200_000), 0o644)
		outline := make([]byte, 512)
		for i := range outline {
			x := float64(i) / 512
			outline[i] = byte(120 + 110*math.Sin(x*9)*math.Sin(x*3.1) + 20*math.Sin(x*57))
		}
		lib.SaveAnalysis(s.id, gain, outline, tr.Analysis)
	}
	lib.SaveLyrics("neonharbor1", "[00:20.00]Lights on the water, nobody home\n[00:28.00]We ride the harbor line all night long\n[00:40.00]Neon on the harbor")
	return lib
}

// demoSignal is a rich chord with a moving top, so the spectrum has shape.
func demoSignal(phase *float64) func(int) []float64 {
	return func(count int) []float64 {
		out := make([]float64, count)
		for i := range out {
			t := float64(i) / sampleRate
			for f := 45.0; f < 9000; f *= 1.17 {
				amp := 0.07 * (0.55 + 0.45*math.Sin(f/40+*phase)) * 500 / (f + 500)
				out[i] += amp * math.Sin(2*math.Pi*f*t)
			}
		}
		*phase += 0.9
		return out
	}
}

func shot(t *testing.T, m *Model, name string) {
	dir := os.Getenv("ENCORE_SCREENSHOTS")
	if dir == "" {
		t.Skip("set ENCORE_SCREENSHOTS to a folder")
	}
	svg := svgFrame(m.View(), m.width, m.height, "#0F0C09", "#F4EEE6")
	if err := os.WriteFile(filepath.Join(dir, name+".svg"), []byte(svg), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScreenshots(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	lib := writeDemoLibrary(t)
	lib.UpdateSettings(func(s *library.Settings) { s.Theme = "encore"; s.Visualizer = "spectrum" })
	phase := 0.0
	p := &fakePlayer{volume: 0.8, done: make(chan struct{}), SamplesFunc: demoSignal(&phase)}
	m := New(lib, library.NewLibrary(t.TempDir()), newFakeServer(lib, p), &fakeFetcher{}, &fakeLyrics{})
	m.Update(tea.WindowSizeMsg{Width: 132, Height: 34})
	for i, s := range demoSongs {
		if s.id == "neonharbor1" {
			m.cursor = i
		}
	}
	m.selectID("neonharbor1")
	press(m, "enter")
	m.server.Do(protocol.Request{Cmd: protocol.Enqueue, ID: "copperfield"}, false)
	m.server.Do(protocol.Request{Cmd: protocol.Enqueue, ID: "slowsignals"}, false)
	for range 6 {
		m.Update(tickMsg{})
	}
	m.followSong()
	m.status = ""
	shot(t, m, "player")

	m.selectID("glassbridge")
	press(m, "m")
	shot(t, m, "song-info")
	press(m, "esc")

	now := time.Now()
	lib.RecordAgent(library.AgentEvent{At: now.Add(-25 * time.Minute), Session: "a", Kind: library.AgentConnect, Client: "claude-code", Version: "2.1", Folder: "~/git/payments-api", PID: os.Getpid(), AgentID: "5436f97d-1c2a"})
	lib.RecordAgent(library.AgentEvent{At: now.Add(-24 * time.Minute), Session: "a", Kind: library.AgentCall, Summary: "playing Neon Harbor", Changes: true})
	lib.RecordAgent(library.AgentEvent{At: now.Add(-9 * time.Minute), Session: "a", Kind: library.AgentCall, Summary: "tagged Glass Bridge +database-work", Changes: true})
	lib.RecordAgent(library.AgentEvent{At: now.Add(-2 * time.Minute), Session: "a", Kind: library.AgentCall, Summary: "queued Copperfield", Changes: true})
	lib.RecordAgent(library.AgentEvent{At: now.Add(-3 * time.Hour), Session: "b", Kind: library.AgentConnect, Client: "claude-code", Version: "2.1", Folder: "~/git/web-dashboard", AgentID: "b81e02c4-77d0"})
	lib.RecordAgent(library.AgentEvent{At: now.Add(-170 * time.Minute), Session: "b", Kind: library.AgentCall, Summary: "volume 30%", Changes: true})
	lib.RecordAgent(library.AgentEvent{At: now.Add(-160 * time.Minute), Session: "b", Kind: library.AgentCall, Summary: "liked Copperfield", Changes: true})
	lib.RecordAgent(library.AgentEvent{At: now.Add(-150 * time.Minute), Session: "b", Kind: library.AgentDisconnect})
	press(m, "A")
	shot(t, m, "agents")
	press(m, "esc")

	press(m, "u")
	shot(t, m, "queue")
	press(m, "esc")

	pressTab(m)
	for i := 0; i < 10 && m.browseRows()[m.picker.cursor].kind != library.Artist; i++ {
		press(m, "j")
	}
	shot(t, m, "browse")
}
