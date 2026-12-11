# Agent log

Your agents are your DJ, so you can see who has been at the decks and what they did. Every `encore mcp` process,
one per agent session, records its session and each tool call; the player and the CLI read the record back.

## What is recorded

`agents.jsonl` in the library, one event a line, mode `0600`, kept to its newest 5,000 events (trimmed when
`encore mcp` starts, so each write is an append under the library lock).

| `kind` | Fields | When |
|---|---|---|
| `connect` | `client`, `version` (from the MCP handshake's client info), `folder` (the working folder the agent started `encore mcp` in, with the home folder as `~`), `pid` | Once, after the handshake: on the initialized notification, or on the first request that follows the handshake when a client's notification doesn't reach the hook |
| `call` | `tool`, `args` (the arguments as sent, cut to 200 characters), `summary`, `changes`, `error` | After every tool call |
| `disconnect` | | When `encore mcp` exits |

Every event carries `at`, `session` (the `encore mcp` process's own ID, `<pid>-<start ns>`) and `client`.

- **`summary`** says what a call did in a few words, from its arguments and, for playback, the state it left:
  "playing Jump", "skipped to Da Funk", "volume 30%", "muted", "queued danger zone", "tagged 1 +database-work",
  "liked waterloo", "looked through the library (13 songs)". Unknown tools get their name and arguments.
- **`changes`** is false for the tools that only read (`list_songs`, `now_playing`, `list_tags`, `list_playlists`,
  `show_playlist`, `get_lyrics`).
- **`error`** holds a failed call's message instead of a summary.
- A session is **live** while its `encore mcp` process runs (`pid` answers signal 0) and it has not logged leaving,
  so a killed session doesn't stay live.

## Reading it

- **Player, live notes:** each tick the player checks the log's size; new `call` events that change something
  and didn't fail put "<client>: <summary>" in the status line ("claude-code: skipped to Da Funk"). The player
  starts reading at the log's end, so opening it never replays history.
- **Player, `A`:** the Agents box: the six most recently active sessions, newest first, each with `●` when live
  (`○` when gone), client and version, folder, "connected · active 3m ago", and its last three calls with how long
  ago, failures in the status color. With none, it says how to connect Claude Code.
- **`encore agents`:** each session in a line (client, connected or left, last active, number of calls, folder)
  with its last three calls; `--log` prints every event, oldest first, with its time.

## Code

| Path | What it holds |
|---|---|
| `internal/library/agentlog.go` | `AgentEvent`, `RecordAgent`, `AgentEvents(offset)`, `TrimAgentLog`, `AgentSessions` |
| `internal/mcp/agentlog.go` | The middleware and initialized hook, `summarize`, the working folder; `NewServer` returns the function that records leaving |
| `internal/tui/agents.go` | `watchAgents`, the `A` box, `AgentLine` |
| `internal/cli/meta.go` | `encore agents` |

## Testing

- `library`: sessions grouped newest first, live and gone, reading from an offset, trimming to the newest events
  and the file's mode.
- `mcp`: a session through the SDK client logs its connection with client name and folder, each call's summary
  and `changes`, and a failed call's error.
- `tui`: a new change appears in the status line, history and read-only calls don't; the `A` box lists sessions
  with their calls, and explains how to connect when empty.
- `cli`: the sessions view and the log, and the empty case.
