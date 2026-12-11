package tui

import (
	"strings"
	"testing"
	"time"

	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestMShowsEverythingKnownAboutTheSelectedSong(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	words := true
	m.lib.UpdateTrack("a", func(tr *library.Track) error {
		tr.Album, tr.Year, tr.Genres, tr.Tags, tr.Description = "Waterloo", 1974, []string{"pop"}, []string{"deploy-celebration", "not:debugging"}, "big chorus"
		tr.Analysis = &library.Features{V: 2, BPM: 147, BPMConfidence: 0.8, Energy: 0.71, Brightness: 0.6, Key: "D", Mode: "major", Intro: 2, LRA: 6.1, Instrumental: &words}
		return nil
	})
	m.lib.RecordListen(library.Listen{ID: "a", At: time.Now().Add(-2 * time.Hour), Seconds: 200, Of: 200, By: library.ByAgent})
	m.reload()

	press(m, "m")
	view := ansi.Strip(m.View())
	press(m, "f")
	liked := ansi.Strip(m.View())
	press(m, "esc")

	for _, want := range []string{"Song info", "Abba · Waterloo (1974)", "147 bpm (sure) · energy 0.71", "D major", "instrumental · lyrics not looked up",
		"#deploy-celebration #not:debugging", "1 plays · 1 full · 0 skips · last 2h ago · 1 by an agent", "big chorus"} {
		if !strings.Contains(view, want) {
			t.Errorf("song info lacks %q:\n%s", want, view)
		}
	}
	if !strings.Contains(liked, "♥ liked") || m.mode != normal {
		t.Errorf("after f the box should say liked; mode %v", m.mode)
	}
}

func TestSongInfoSaysWhatIsNotKnownYet(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	press(m, "j", "m")
	view := ansi.Strip(m.View())

	for _, want := range []string{"Call Me", "not measured yet", "not known · lyrics not looked up", "never played"} {
		if !strings.Contains(view, want) {
			t.Errorf("song info lacks %q:\n%s", want, view)
		}
	}
}

func TestAgoUsesTheLargestWholeUnit(t *testing.T) {
	testCases := []struct {
		d    time.Duration
		want string
	}{
		{10 * time.Second, "just now"},
		{5 * time.Minute, "5m ago"},
		{3 * time.Hour, "3h ago"},
		{50 * time.Hour, "2d ago"},
	}

	for _, tc := range testCases {
		if got := ago(tc.d); got != tc.want {
			t.Errorf("ago(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestTInSongInfoEditsTagsAndComesBack(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	press(m, "m", "t")
	prompting := ansi.Strip(m.View())
	typeText(m, "database-work not:debugging")
	press(m, "enter")
	after := ansi.Strip(m.View())

	if !strings.Contains(prompting, "Song info") || !strings.Contains(prompting, "Tags for Waterloo") {
		t.Errorf("the tag prompt should show inside the box:\n%s", prompting)
	}
	if m.mode != songInfo || !strings.Contains(after, "#database-work #not:debugging") {
		t.Errorf("mode %v; box after tagging:\n%s", m.mode, after)
	}
}

func TestTheNameAndTaglineTopTheSongListAndMoveToTheStageWhenItIsHidden(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	shown := strings.Split(ansi.Strip(m.View()), "\n")
	press(m, "b")
	hidden := strings.Split(ansi.Strip(m.View()), "\n")

	if !strings.HasPrefix(shown[0], "  encore ") || !strings.HasPrefix(shown[1], "  Turn your agents into your DJ.") ||
		strings.TrimSpace(strings.Split(shown[2], "│")[0]) != "" || !strings.Contains(shown[3], "All songs") {
		t.Errorf("first rows with the list:\n%s", strings.Join(shown[:4], "\n"))
	}
	if !strings.HasPrefix(hidden[0], " encore") || !strings.HasPrefix(hidden[1], " Turn your agents into your DJ.") {
		t.Errorf("first rows with the list hidden:\n%s", strings.Join(hidden[:2], "\n"))
	}
}
