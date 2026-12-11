package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestUShowsWhatPlaysWhatIsQueuedAndWhatFollows(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, "enter", "G", "e", "k", "e")

	press(m, "u")
	open := ansi.Strip(m.View())
	press(m, "x")
	afterRemove := m.state.Queue.UpNext
	press(m, "E")
	cleared := ansi.Strip(m.View())
	press(m, "esc")

	for _, want := range []string{"Queue", "Playing", "♪ Abba - Waterloo", "Up next (2)", "1. Cher - Believe", "2. Blondie - Call Me", "Then from All songs", "Blondie - Call Me"} {
		if !strings.Contains(open, want) {
			t.Errorf("queue lacks %q:\n%s", want, open)
		}
	}
	if len(afterRemove) != 1 || afterRemove[0].Title != "Call Me" {
		t.Errorf("after x up next is %+v, want only Call Me", afterRemove)
	}
	if !strings.Contains(cleared, "Up next (0)") || !strings.Contains(cleared, "nothing queued") || m.mode != normal {
		t.Errorf("after E:\n%s", cleared)
	}
}

func TestTheQueueSaysShuffleRatherThanGuessing(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, "enter", "s", "u")

	view := ansi.Strip(m.View())

	if !strings.Contains(view, "Then shuffling from All songs") || strings.Contains(view, "Then from") {
		t.Errorf("shuffled queue:\n%s", view)
	}
}
