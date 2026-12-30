package tui

import (
	"strings"
	"testing"

	"encore/internal/lyrics"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestCommaOpensSettingsAndEnterChangesTheRow(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	press(m, ",")
	open := ansi.Strip(m.View())
	press(m, "j", "j", "j", "j", "j", "enter")
	enrichOn := m.lib.Settings().EnrichOn()
	press(m, "j", "j", "j", "enter")
	idle := m.lib.Settings().Idle()
	press(m, "esc")

	for _, want := range []string{"Settings", "Loudness leveling", "Look up genres and moods", "Exit when idle after", "30 min"} {
		if !strings.Contains(open, want) {
			t.Errorf("settings modal lacks %q:\n%s", want, open)
		}
	}
	if !enrichOn || idle != 60 || m.mode != normal {
		t.Errorf("enrich %v idle %d mode %v", enrichOn, idle, m.mode)
	}
}

func TestATextSettingSavesCancelsAndMasksAKey(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, ",", "j", "j", "j", "j", "j", "j", "j", "enter")
	typeText(m, "abcdef9876")
	press(m, "enter")
	masked := ansi.Strip(m.View())
	press(m, "k", "enter")
	typeText(m, "me@example.com")
	press(m, "esc")

	if m.lib.Settings().LastfmKey != "abcdef9876" || !strings.Contains(masked, "••••9876") || strings.Contains(masked, "abcdef") {
		t.Errorf("key %q; view:\n%s", m.lib.Settings().LastfmKey, masked)
	}
	if m.lib.Settings().Contact != "" || m.mode != settingsOpen {
		t.Errorf("cancelled contact saved as %q, mode %v", m.lib.Settings().Contact, m.mode)
	}
}

func TestARowSetByTheEnvironmentIsNotEdited(t *testing.T) {
	t.Setenv("ENCORE_CONTACT", "env@example.com")
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	press(m, ",", "j", "j", "j", "j", "j", "j", "enter")

	if m.mode != settingsOpen || !strings.Contains(m.status, "ENCORE_CONTACT") || !strings.Contains(ansi.Strip(m.View()), "(from ENCORE_CONTACT)") {
		t.Errorf("mode %v status %q", m.mode, m.status)
	}
}

func TestLikeDislikeAndTagTheSelectedSong(t *testing.T) {
	m, _, _ := beforeEach(t)

	press(m, "f")
	liked := ansi.Strip(m.View())
	press(m, "f", "j", "F", "t")
	typeText(m, "focus +deep-work")
	press(m, "enter", "t")
	typeText(m, "-focus")
	press(m, "enter")

	a, _ := m.lib.Get("a")
	b, _ := m.lib.Get("b")
	if !strings.Contains(liked, "Waterloo") || !strings.Contains(liked, "♥") || a.Liked != nil {
		t.Errorf("liked view or toggle off: a.Liked %v", a.Liked)
	}
	if b.Liked == nil || *b.Liked || strings.Join(b.Tags, ",") != "deep-work" {
		t.Errorf("b %+v", b)
	}
}

func TestTheVisualizerChoiceIsRemembered(t *testing.T) {
	m, p, f := beforeEach(t)

	press(m, "v")
	again := New(m.lib, m.server, f, &fakeLyrics{})

	if again.viz != vizSpectrum || m.lib.Settings().Visualizer != "spectrum" || p == nil {
		t.Errorf("reopened on %s", vizNames[again.viz])
	}
}

func TestFoundLyricsMarkTheSongAsHavingWords(t *testing.T) {
	m, _, _ := beforeEach(t)
	no := false
	m.lyrics.(*fakeLyrics).LookupFunc = func(string, string) (lyrics.Answer, error) {
		return lyrics.Answer{Synced: "[00:01.00]hi", Instrumental: &no}, nil
	}
	press(m, "enter")

	run(m, m.followSong())

	a, _ := m.lib.Get("a")
	if v, ok := a.IsInstrumental(); !ok || v {
		t.Errorf("instrumental %v known %v, want known and false", v, ok)
	}
}

func TestBHidesTheSongListAndTabBringsItBack(t *testing.T) {
	m, _, f := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	press(m, "b")
	hidden := ansi.Strip(m.View())
	stage := m.stageWidth()
	reopened := New(m.lib, m.server, f, &fakeLyrics{})
	pressTab(m)

	if strings.Contains(hidden, "All songs") || strings.Contains(hidden, "│") || stage != 120 {
		t.Errorf("stage width %d; hidden view:\n%s", stage, hidden)
	}
	if !reopened.listHidden || m.listHidden || m.lib.Settings().HideList {
		t.Errorf("reopened hidden %v; after tab hidden %v saved %v", reopened.listHidden, m.listHidden, m.lib.Settings().HideList)
	}
}

func TestCapitalMMutesAndTheControlsSaySo(t *testing.T) {
	m, p, _ := beforeEach(t)
	press(m, "enter", "M")
	muted := ansi.Strip(m.transport())
	silent := p.volume
	press(m, "M")

	if !strings.Contains(muted, "muted") || silent != 0 || m.state.Muted || !strings.Contains(ansi.Strip(m.transport()), "vol 50%") {
		t.Errorf("muted controls %q, player %v; after M again %q", muted, silent, ansi.Strip(m.transport()))
	}
}

func TestSettingsBoxKeepsItsSizeAcrossRows(t *testing.T) {
	m, _, _ := beforeEach(t)
	press(m, ",")
	size := func() [2]int {
		box := m.settingsBox()
		return [2]int{lipgloss.Width(box[0]), len(box)}
	}
	want := size()

	for i := range settingRows {
		m.settingCursor = i
		if got := size(); got != want {
			t.Errorf("row %q: size %v, want %v", settingRows[i].label, got, want)
		}
	}
}
