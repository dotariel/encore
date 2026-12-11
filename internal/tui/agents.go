package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const (
	// agentsShown and callsShown keep the Agents box to a screen.
	agentsShown = 6
	callsShown  = 3
)

// watchAgents reads what agents did since the last tick and announces the latest change in
// the status line. Reading starts at the log's end, so history is not replayed.
func (m *Model) watchAgents() {
	info, err := os.Stat(m.lib.AgentLogPath())
	if err != nil || info.Size() == m.agentOffset {
		return
	}
	events, offset := m.lib.AgentEvents(m.agentOffset)
	m.agentOffset = offset
	for _, e := range events {
		if e.Kind == library.AgentCall && e.Changes && e.Error == "" {
			who := agentName(e.Client)
			if tag := e.Tag(); tag != "" {
				who += " " + tag
			}
			m.status = who + ": " + e.Summary
		}
	}
}

func agentName(client string) string {
	if client == "" {
		return "an agent"
	}
	return client
}

func (m *Model) agentsKey(msg tea.KeyMsg) tea.Cmd {
	if s := msg.String(); s == "esc" || s == "A" || s == "q" {
		m.mode = normal
	}
	return nil
}

// agentsBox lists recent agent sessions, newest first, with what each did last.
func (m *Model) agentsBox(now time.Time) []string {
	const width = 64
	events, _ := m.lib.AgentEvents(0)
	sessions := library.AgentSessions(events)
	var body []string
	if len(sessions) == 0 {
		body = append(body, m.st.dim.Render("No agent has connected yet. Connect Claude Code with:"),
			"", m.st.text.Render("claude mcp add --scope user encore -- encore mcp"))
	}
	for i, s := range sessions[:min(len(sessions), agentsShown)] {
		if i > 0 {
			body = append(body, "")
		}
		dot := m.st.faint.Render("○")
		if s.Live {
			dot = m.st.key.Render("●")
		}
		who := agentName(s.Client)
		if s.Version != "" {
			who += " " + s.Version
		}
		head := dot + " " + m.st.bright.Render(who)
		if tag := s.Tag(); tag != "" {
			head += " " + m.st.key.Render(tag)
		}
		if s.Folder != "" {
			head += m.st.dim.Render("  " + s.Folder)
		}
		state := "active " + ago(now.Sub(s.Last))
		if s.Live {
			state = "connected · " + state
		}
		body = append(body, ansi.Truncate(head, width, "…"), "  "+m.st.faint.Render(state))
		calls := s.Calls
		if len(calls) == 0 {
			body = append(body, "  "+m.st.faint.Render("no tool calls yet"))
		}
		for _, c := range calls[max(len(calls)-callsShown, 0):] {
			what := c.Summary
			style := m.st.text
			if c.Error != "" {
				what, style = c.Tool+" failed: "+c.Error, m.st.status
			}
			line := "  · " + style.Render(ansi.Truncate(what, width-16, "…")) + m.st.faint.Render("  "+ago(now.Sub(c.At)))
			body = append(body, line)
		}
	}
	if len(sessions) > agentsShown {
		body = append(body, "", m.st.faint.Render(fmt.Sprintf("and %d older sessions: encore agents lists them all", len(sessions)-agentsShown)))
	}
	return m.box("Agents", body, m.keyHints([][2]string{{"esc", "close"}}))
}

// AgentLine is one agent session in a line, for encore agents.
func AgentLine(s library.AgentSession, now time.Time) string {
	who := agentName(s.Client)
	if s.Version != "" {
		who += " " + s.Version
	}
	if tag := s.Tag(); tag != "" {
		who += " " + tag
	}
	state := "left"
	if s.Live {
		state = "connected"
	}
	parts := []string{who, state, "active " + ago(now.Sub(s.Last)), fmt.Sprintf("%d calls", len(s.Calls))}
	if s.Folder != "" {
		parts = append(parts, s.Folder)
	}
	return strings.Join(parts, " · ")
}
