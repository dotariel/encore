package library

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"
)

const (
	agentLogFile = "agents.jsonl"

	AgentConnect    = "connect"
	AgentCall       = "call"
	AgentDisconnect = "disconnect"
)

// agentLogLimit is how many events the log keeps, cut back to when encore mcp starts; tests
// lower it.
var agentLogLimit = 5000

// AgentEvent is one thing an agent did through encore mcp: connecting, calling a tool, or
// leaving. Session is the encore mcp process's own ID, one per agent session.
type AgentEvent struct {
	At      time.Time `json:"at"`
	Session string    `json:"session"`
	Kind    string    `json:"kind"`
	Client  string    `json:"client,omitempty"`
	Version string    `json:"version,omitempty"`
	Folder  string    `json:"folder,omitempty"`
	PID     int       `json:"pid,omitempty"`
	// AgentID is the agent's own session ID when its client gives one (Claude Code's
	// CLAUDE_CODE_SESSION_ID); ParentPID is the agent's process, which started encore mcp.
	AgentID   string `json:"agent_id,omitempty"`
	ParentPID int    `json:"parent_pid,omitempty"`
	Tool      string `json:"tool,omitempty"`
	Args      string `json:"args,omitempty"`
	// Summary says what a call did in a few words, such as "playing Da Funk".
	Summary string `json:"summary,omitempty"`
	// Changes is true for a call that changed the music or the library, not only read it.
	Changes bool   `json:"changes,omitempty"`
	Error   string `json:"error,omitempty"`
}

// AgentLogPath is where the events are kept, so the player can watch it for growth.
func (l *Library) AgentLogPath() string { return filepath.Join(l.Dir, agentLogFile) }

// RecordAgent appends an event to the agent log.
func (l *Library) RecordAgent(e AgentEvent) error {
	return l.locked(func() error {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(l.AgentLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	})
}

// TrimAgentLog keeps the newest agentLogLimit events. Trimming once a session, when encore
// mcp starts, keeps each write an append.
func (l *Library) TrimAgentLog() error {
	return l.locked(func() error {
		events, _ := l.readAgentLog(0)
		if len(events) <= agentLogLimit {
			return nil
		}
		var b bytes.Buffer
		for _, e := range events[len(events)-agentLogLimit:] {
			line, _ := json.Marshal(e)
			b.Write(append(line, '\n'))
		}
		if err := writeAtomic(l.AgentLogPath(), b.Bytes()); err != nil {
			return err
		}
		return os.Chmod(l.AgentLogPath(), 0o600)
	})
}

// AgentEvents returns the events from byte offset on, oldest first, and the offset to read
// from next time, so a watcher reads only what is new.
func (l *Library) AgentEvents(offset int64) ([]AgentEvent, int64) {
	return l.readAgentLog(offset)
}

func (l *Library) readAgentLog(offset int64) ([]AgentEvent, int64) {
	data, err := os.ReadFile(l.AgentLogPath())
	if err != nil {
		return nil, 0
	}
	if offset > int64(len(data)) {
		// The log was trimmed since: read it from the start.
		offset = 0
	}
	var out []AgentEvent
	sc := bufio.NewScanner(bytes.NewReader(data[offset:]))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e AgentEvent
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Session != "" {
			out = append(out, e)
		}
	}
	return out, int64(len(data))
}

// AgentSession is one agent's connection and what it did.
type AgentSession struct {
	ID, Client, Version, Folder string
	AgentID                     string
	ParentPID                   int
	Started, Last               time.Time
	// Live is true while the encore mcp process is still running.
	Live  bool
	Calls []AgentEvent
}

// Tag is how to tell this agent from others with the same client: the first 8 characters of
// its own session ID, or its process ID when its client gives none.
func (s AgentSession) Tag() string { return AgentTag(s.AgentID, s.ParentPID) }

// Tag is the event's agent, as AgentSession.Tag gives it.
func (e AgentEvent) Tag() string { return AgentTag(e.AgentID, e.ParentPID) }

func AgentTag(agentID string, parentPID int) string {
	switch {
	case agentID != "":
		return agentID[:min(len(agentID), 8)]
	case parentPID > 0:
		return fmt.Sprintf("pid %d", parentPID)
	}
	return ""
}

// AgentSessions groups events by session, the most recently active first.
func AgentSessions(events []AgentEvent) []AgentSession {
	byID := map[string]*AgentSession{}
	var order []string
	for _, e := range events {
		s, ok := byID[e.Session]
		if !ok {
			s = &AgentSession{ID: e.Session, Started: e.At}
			byID[e.Session] = s
			order = append(order, e.Session)
		}
		s.Last = e.At
		switch e.Kind {
		case AgentConnect:
			s.Client, s.Version, s.Folder, s.Live = e.Client, e.Version, e.Folder, alive(e.PID)
			s.AgentID, s.ParentPID = e.AgentID, e.ParentPID
		case AgentDisconnect:
			s.Live = false
		case AgentCall:
			s.Calls = append(s.Calls, e)
			if s.Client == "" {
				s.Client = e.Client
			}
		}
	}
	out := make([]AgentSession, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out
}

// alive reports whether a process is still running, for a session whose encore mcp was
// killed before it could log leaving.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}
