package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"encore/internal/library"
)

func TestEverySessionAndCallIsLoggedWithWhatItDid(t *testing.T) {
	home, _ := os.UserHomeDir()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "5436f97d-aaaa")
	t.Setenv("CLAUDE_PROJECT_DIR", filepath.Join(home, "git", "pay"))
	s, _, _, lib := beforeEach(t)

	call(t, s, "enqueue", map[string]any{"song": "waterloo"})
	call(t, s, "tag_songs", map[string]any{"songs": []string{"1"}, "add": []string{"database-work"}, "remove": []string{"party"}})
	call(t, s, "list_songs", nil)
	call(t, s, "delete_song", map[string]any{"song": "nobody"})

	var events []library.AgentEvent
	deadline := time.Now().Add(2 * time.Second)
	for len(events) < 5 && time.Now().Before(deadline) {
		events, _ = lib.AgentEvents(0)
		time.Sleep(10 * time.Millisecond)
	}
	if len(events) != 5 {
		t.Fatalf("events %+v", events)
	}
	connect := events[0]
	if connect.Kind != library.AgentConnect || connect.Client != "test" || connect.Folder != "~/git/pay" || connect.PID == 0 ||
		connect.AgentID != "5436f97d-aaaa" || connect.ParentPID == 0 {
		t.Errorf("connect %+v", connect)
	}
	want := []struct {
		summary string
		changes bool
	}{
		{"queued waterloo", true},
		{"tagged 1 +database-work -party", true},
		{"looked through the library (3 songs)", false},
	}
	for i, w := range want {
		e := events[i+1]
		if e.Summary != w.summary || e.Changes != w.changes || e.Client != "test" || e.Session != connect.Session {
			t.Errorf("call %d %+v, want %q changes %v", i, e, w.summary, w.changes)
		}
	}
	if failed := events[4]; failed.Tool != "delete_song" || !strings.Contains(failed.Error, "no song matches") {
		t.Errorf("failed call %+v", failed)
	}
}

func TestTheLogNamesTheSongAnAgentLoops(t *testing.T) {
	on := summarize("set_loop", nil, `{"loop":true,"song":{"title":"Jump"}}`)
	off := summarize("set_loop", nil, `{"loop":false,"song":{"title":"Jump"}}`)

	if on != "looping Jump" || off != "loop off" {
		t.Errorf("on %q off %q", on, off)
	}
}

func TestProjectFolderFallsBackToTheWorkingFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_PROJECT_DIR", "")

	if got := projectFolder(); got == "" || strings.HasPrefix(got, "~") {
		t.Errorf("folder outside home %q, want it as is", got)
	}
}
