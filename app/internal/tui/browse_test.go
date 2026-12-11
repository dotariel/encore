package tui

import (
	"strings"
	"testing"

	"encore/internal/library"

	"github.com/charmbracelet/x/ansi"
)

func TestTabBrowsesByArtistAndPQueuesItsSongs(t *testing.T) {
	m, _, _ := beforeEach(t)

	pressTab(m)
	top := ansi.Strip(m.View())
	for i := 0; i < 10 && m.browseRows()[m.picker.cursor].kind != library.Artist; i++ {
		press(m, "j")
	}
	press(m, "enter")
	artists := ansi.Strip(m.View())
	press(m, "j", "enter")
	shown, heading := visibleIDs(m), m.sourceName()
	press(m, "P")
	queued := m.state.Queue
	pressTab(m)
	reopened := m.browseRows()[m.picker.cursor]
	press(m, "esc")
	back := m.browseRows()[m.picker.cursor]

	for _, want := range []string{"Library", "All songs", "Recently added", "Browse", "Artists ▸"} {
		if !strings.Contains(top, want) {
			t.Errorf("browser lacks %q:\n%s", want, top)
		}
	}
	if !strings.Contains(artists, "Abba") || strings.Index(artists, "Blondie") > strings.Index(artists, "Cher") {
		t.Errorf("artists A to Z:\n%s", artists)
	}
	if shown != "b" || heading != "Artist · Blondie" || queued.Length != 1 || m.playingID() != "b" {
		t.Errorf("shown %s heading %q queue %+v playing %q", shown, heading, queued, m.playingID())
	}
	if reopened.view == nil || reopened.view.Value != "Blondie" || back.kind != library.Artist {
		t.Errorf("tab reopens on %+v, esc goes back to %+v", reopened, back)
	}
}

func TestLikedAppearsOnlyOnceASongIsLiked(t *testing.T) {
	m, _, _ := beforeEach(t)
	labels := func() string {
		var out []string
		for _, r := range m.browseRows() {
			out = append(out, r.label)
		}
		return strings.Join(out, "|")
	}

	before := labels()
	yes := true
	m.lib.UpdateTrack("b", func(t *library.Track) error { t.Liked = &yes; return nil })
	m.reload()
	after := labels()

	if strings.Contains(before, "Liked") || !strings.Contains(after, "Liked") {
		t.Errorf("before %q, after %q", before, after)
	}
}
