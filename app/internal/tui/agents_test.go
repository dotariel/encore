package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestAnAgentsChangeShowsInTheStatusLineButHistoryDoesNot(t *testing.T) {
	m, _, f := beforeEach(t)
	m.lib.RecordAgent(library.AgentEvent{At: time.Now(), Session: "s", Kind: library.AgentCall, Client: "claude-code", Summary: "played before you looked", Changes: true})
	fresh := New(m.lib, m.leaf, m.server, f, &fakeLyrics{})

	fresh.Update(tickMsg{})
	quiet := fresh.status
	fresh.lib.RecordAgent(library.AgentEvent{At: time.Now(), Session: "s", Kind: library.AgentCall, Client: "claude-code", Summary: "checked what's playing"})
	fresh.lib.RecordAgent(library.AgentEvent{At: time.Now(), Session: "s", Kind: library.AgentCall, Client: "claude-code", AgentID: "5436f97d-aaaa", Summary: "skipped to Da Funk", Changes: true})
	fresh.Update(tickMsg{})

	if quiet != "" || fresh.status != "claude-code 5436f97d: skipped to Da Funk" {
		t.Errorf("before %q, after %q", quiet, fresh.status)
	}
}

func TestCapitalAShowsAgentSessionsAndWhatTheyDid(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	now := time.Now()
	m.lib.RecordAgent(library.AgentEvent{At: now.Add(-time.Hour), Session: "old", Kind: library.AgentConnect, Client: "cursor", PID: 999999, ParentPID: 4242})
	m.lib.RecordAgent(library.AgentEvent{At: now.Add(-50 * time.Minute), Session: "old", Kind: library.AgentDisconnect})
	m.lib.RecordAgent(library.AgentEvent{At: now.Add(-2 * time.Minute), Session: "new", Kind: library.AgentConnect, Client: "claude-code", Version: "2.1", Folder: "~/git/pay", PID: os.Getpid(), AgentID: "5436f97d-aaaa-bbbb"})
	m.lib.RecordAgent(library.AgentEvent{At: now.Add(-time.Minute), Session: "new", Kind: library.AgentCall, Summary: "playing Jump", Changes: true})
	m.lib.RecordAgent(library.AgentEvent{At: now, Session: "new", Kind: library.AgentCall, Tool: "delete_song", Error: "no song matches"})

	press(m, "A")
	view := ansi.Strip(m.View())
	press(m, "esc")

	for _, want := range []string{"Agents", "● claude-code 2.1 5436f97d  ~/git/pay", "○ cursor pid 4242", "connected · active just now", "· playing Jump", "delete_song failed: no song matches", "○ cursor", "active 50m ago"} {
		if !strings.Contains(view, want) {
			t.Errorf("agents box lacks %q:\n%s", want, view)
		}
	}
	if strings.Index(view, "claude-code") > strings.Index(view, "cursor") || m.mode != normal {
		t.Errorf("newest session should come first; mode %v", m.mode)
	}
}

func TestTheAgentsBoxExplainsHowToConnectWhenEmpty(t *testing.T) {
	m, _, _ := beforeEach(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	press(m, "A")

	if view := ansi.Strip(m.View()); !strings.Contains(view, "claude mcp add --scope user encore -- encore mcp") {
		t.Errorf("empty agents box:\n%s", view)
	}
}
