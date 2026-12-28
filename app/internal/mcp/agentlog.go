package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"encore/internal/library"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// argsLimit caps how much of a call's arguments the log keeps.
const argsLimit = 200

// readOnly are the tools that only look; the player doesn't announce them.
var readOnly = map[string]bool{
	"list_songs": true, "now_playing": true, "list_tags": true, "list_playlists": true,
	"show_playlist": true, "get_lyrics": true,
}

// agentLog records this encore mcp process's session: who connected, from which folder,
// and each tool call. One process serves one agent session over stdio.
type agentLog struct {
	lib     *library.Library
	session string
	now     func() time.Time
	mu      sync.Mutex
	client  string
	version string
	// once records the connection on the handshake's initialized notification, or on the
	// first request when a client's notification doesn't reach the hook.
	once sync.Once
}

func newAgentLog(lib *library.Library) *agentLog {
	return &agentLog{lib: lib, session: fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()), now: time.Now}
}

func (a *agentLog) connected(_ context.Context, req *sdk.InitializedRequest) { a.connect(req.Session) }

// connect records, once, the client the handshake named and the folder the agent runs in.
func (a *agentLog) connect(ss *sdk.ServerSession) {
	a.once.Do(func() {
		a.mu.Lock()
		if ss != nil {
			if p := ss.InitializeParams(); p != nil && p.ClientInfo != nil {
				a.client, a.version = p.ClientInfo.Name, p.ClientInfo.Version
			}
		}
		client, version := a.client, a.version
		a.mu.Unlock()
		a.lib.RecordAgent(library.AgentEvent{At: a.now(), Session: a.session, Kind: library.AgentConnect,
			Client: client, Version: version, Folder: projectFolder(), PID: os.Getpid(),
			AgentID: os.Getenv("CLAUDE_CODE_SESSION_ID"), ParentPID: os.Getppid()})
	})
}

// Disconnected records that the agent left; encore mcp calls it as it exits.
func (a *agentLog) Disconnected() {
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	a.lib.RecordAgent(library.AgentEvent{At: a.now(), Session: a.session, Kind: library.AgentDisconnect, Client: client})
}

// middleware records every tool call after it runs, with what it did in a few words.
func (a *agentLog) middleware(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		res, err := next(ctx, method, req)
		// After the initialize request runs, the session holds the client's name.
		if ss, ok := req.GetSession().(*sdk.ServerSession); ok && err == nil {
			a.connect(ss)
		}
		call, ok := req.(*sdk.CallToolRequest)
		if method != "tools/call" || !ok || call.Params == nil {
			return res, err
		}
		args := map[string]any{}
		json.Unmarshal(call.Params.Arguments, &args)
		e := library.AgentEvent{At: a.now(), Session: a.session, Kind: library.AgentCall, Tool: call.Params.Name,
			Args: clip(string(call.Params.Arguments)), Changes: !readOnly[call.Params.Name],
			AgentID: os.Getenv("CLAUDE_CODE_SESSION_ID"), ParentPID: os.Getppid()}
		a.mu.Lock()
		e.Client = a.client
		a.mu.Unlock()
		result, _ := res.(*sdk.CallToolResult)
		switch {
		case err != nil:
			e.Error = err.Error()
		case result != nil && result.IsError:
			e.Error = clip(text(result))
		default:
			e.Summary = summarize(call.Params.Name, args, text(result))
		}
		a.lib.RecordAgent(e)
		return res, err
	}
}

func text(r *sdk.CallToolResult) string {
	if r == nil {
		return ""
	}
	var parts []string
	for _, c := range r.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			parts = append(parts, t.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// summarize says what a call did, from its arguments and, for playback, the state it left.
func summarize(tool string, args map[string]any, result string) string {
	var out struct {
		State    string  `json:"state"`
		Position float64 `json:"position"`
		Volume   float64 `json:"volume"`
		Muted    bool    `json:"muted"`
		Shuffle  bool    `json:"shuffle"`
		Loop     bool    `json:"loop"`
		Song     *struct {
			Title string `json:"title"`
		} `json:"song"`
		Songs []json.RawMessage `json:"songs"`
	}
	json.Unmarshal([]byte(result), &out)
	title := ""
	if out.Song != nil {
		title = out.Song.Title
	}
	arg := func(k string) string { return fmt.Sprint(args[k]) }
	switch tool {
	case "play", "resume":
		return "playing " + title
	case "next":
		return "skipped to " + title
	case "previous":
		return "went back to " + title
	case "pause":
		return "paused"
	case "stop":
		return "stopped the music"
	case "seek":
		return fmt.Sprintf("moved to %d:%02d", int(out.Position)/60, int(out.Position)%60)
	case "set_volume":
		return fmt.Sprintf("volume %d%%", int(out.Volume*100+0.5))
	case "mute":
		return map[bool]string{true: "muted", false: "unmuted"}[out.Muted]
	case "set_shuffle":
		return "shuffle " + map[bool]string{true: "on", false: "off"}[out.Shuffle]
	case "set_loop":
		if out.Loop {
			return "looping " + title
		}
		return "loop off"
	case "enqueue":
		return "queued " + arg("song")
	case "clear_up_next":
		return "cleared up next"
	case "like_song":
		switch args["liked"] {
		case true:
			return "liked " + arg("song")
		case false:
			return "disliked " + arg("song")
		}
		return "cleared the like on " + arg("song")
	case "tag_songs":
		return "tagged " + list(args["songs"]) + tags(args["add"], "+") + tags(args["remove"], "-")
	case "shelve_songs":
		if arg("shelf") == "" {
			return "took " + list(args["songs"]) + " off its shelf"
		}
		return "shelved " + list(args["songs"]) + " on " + arg("shelf")
	case "describe_song":
		return "described " + arg("song")
	case "add_song":
		return "added " + arg("request")
	case "import_files":
		return "imported " + arg("path")
	case "now_playing":
		return "checked what's playing"
	case "list_songs":
		return fmt.Sprintf("looked through the library (%d songs)", len(out.Songs))
	case "get_lyrics":
		return "read the lyrics of " + arg("song")
	}
	return strings.ReplaceAll(tool, "_", " ") + " " + clip(fmt.Sprint(args))
}

func list(v any) string {
	items, _ := v.([]any)
	var out []string
	for _, i := range items {
		out = append(out, fmt.Sprint(i))
	}
	return strings.Join(out, ", ")
}

func tags(v any, sign string) string {
	items, _ := v.([]any)
	out := ""
	for _, i := range items {
		out += " " + sign + fmt.Sprint(i)
	}
	return out
}

func clip(s string) string {
	if len(s) <= argsLimit {
		return s
	}
	return s[:argsLimit] + "…"
}

// projectFolder is the project the agent works in: CLAUDE_PROJECT_DIR when its client sets it,
// else the folder encore mcp was started in, with the home folder written as ~. Only these
// named variables are read from the agent's environment, which also holds its tokens.
func projectFolder() string {
	dir := os.Getenv("CLAUDE_PROJECT_DIR")
	if dir == "" {
		var err error
		if dir, err = os.Getwd(); err != nil {
			return ""
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(home, dir); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.Join("~", rel)
		}
	}
	return dir
}
