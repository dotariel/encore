package library

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestAgentEventsGroupIntoSessionsNewestFirst(t *testing.T) {
	l := NewLibrary(t.TempDir())
	at := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	l.RecordAgent(AgentEvent{At: at, Session: "one", Kind: AgentConnect, Client: "claude-code", Version: "2.1", Folder: "~/git/pay", PID: os.Getpid()})
	l.RecordAgent(AgentEvent{At: at.Add(time.Minute), Session: "one", Kind: AgentCall, Tool: "play", Summary: "playing Da Funk", Changes: true})
	l.RecordAgent(AgentEvent{At: at.Add(2 * time.Minute), Session: "two", Kind: AgentConnect, Client: "cursor", PID: 999999})
	l.RecordAgent(AgentEvent{At: at.Add(3 * time.Minute), Session: "two", Kind: AgentDisconnect})
	l.RecordAgent(AgentEvent{At: at.Add(4 * time.Minute), Session: "one", Kind: AgentCall, Tool: "now_playing"})

	events, offset := l.AgentEvents(0)
	none, _ := l.AgentEvents(offset)
	sessions := AgentSessions(events)

	if len(events) != 5 || len(none) != 0 || len(sessions) != 2 {
		t.Fatalf("events %d, new after offset %d, sessions %d", len(events), len(none), len(sessions))
	}
	one, two := sessions[0], sessions[1]
	if one.ID != "one" || !one.Live || one.Folder != "~/git/pay" || len(one.Calls) != 2 || one.Calls[0].Summary != "playing Da Funk" {
		t.Errorf("first session %+v", one)
	}
	if two.Client != "cursor" || two.Live {
		t.Errorf("second session %+v, want cursor and not live", two)
	}
}

func TestTheAgentLogKeepsItsNewestEvents(t *testing.T) {
	l := NewLibrary(t.TempDir())
	original := agentLogLimit
	defer func() { agentLogLimit = original }()
	agentLogLimit = 10
	for i := range agentLogLimit + 10 {
		l.RecordAgent(AgentEvent{At: time.Unix(int64(i), 0), Session: "s", Kind: AgentCall, Tool: "t"})
	}

	l.TrimAgentLog()
	events, _ := l.AgentEvents(0)
	info, _ := os.Stat(l.AgentLogPath())

	if len(events) != agentLogLimit || events[len(events)-1].At.Unix() != int64(agentLogLimit+9) || info.Mode().Perm() != 0o600 {
		t.Errorf("kept %d events, last at %d, mode %v", len(events), events[len(events)-1].At.Unix(), info.Mode().Perm())
	}
	if !strings.HasSuffix(l.AgentLogPath(), "agents.jsonl") {
		t.Error(l.AgentLogPath())
	}
}
