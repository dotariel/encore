# Playback server (design spec)

Status: design, not built. When it lands, this content moves into a durable spec of the same name and the
open questions and rejected options come out.

## Problem

Playback lives inside the TUI. Quitting it, closing the terminal or losing an SSH session stops the music,
and nothing else (a hotkey, a status bar, an agent through [MCP](mcp.md)) can see or control what is
playing. Moving playback into a background server, the way MOC does it, makes the TUI one client among
several, and the music keeps going when every client is gone.

## Shape

```
tapedeck (TUI) ──┐
tapedeck pause ──┼──Unix socket──► tapedeck server ──► player (ffmpeg → oto)
tapedeck mcp ────┘                       │
                                         └──► ~/Music/tapedeck (reads songs and playlists)
```

- **`tapedeck server`** runs the daemon in the foreground. Nobody types it; clients start it.
- **The server owns** the player, the queue (which songs, in what order, which one is current), shuffle,
  volume, and the advance to the next song when one ends. It does not own the library: clients still
  read and write the files directly through `internal/library`, and tell the server when they change
  them (`reload`).
- **Clients own** everything on screen: the list, the cursor, the filter, the theme, the modals. The TUI
  keeps its own copy of the library for the list, as it does today.
- **Quitting the TUI** with `q` detaches: the music keeps playing. `Q` stops the music and the server.

### What moves out of `internal/tui`

| Today, in the TUI | After |
|---|---|
| `m.player` (`player.Player`) | The server's. The TUI holds a client instead. |
| The advance on `doneMsg` through `m.visible`, shuffle without repeats, `m.playing` | `internal/server/queue.go`. |
| `m.player.Samples` for the visualizer | The `frame` reply's samples. The spectrum levels stay computed in the TUI. |
| Playback keys (`enter`, `space`, `←/→`, `H/L`, `n/p`, `+/-`, `s`) | Requests to the server. |

### New code

| Path | What it holds |
|---|---|
| `internal/server/server.go` | The listener, one goroutine per connection, the request dispatch, idle exit. |
| `internal/server/queue.go` | The queue: source, order, current, shuffle, advance. Pure, no I/O, unit-tested on its own. |
| `internal/client/client.go` | `Dial` (starting the server if none answers), typed calls for each command, the socket path. Used by the TUI, the CLI and `tapedeck mcp`. |
| `internal/protocol/protocol.go` | The request, reply and state types both sides marshal. |
| `internal/cli/cli.go` | `server`, `server stop`, `server status`, and the playback commands below. |
| `internal/library/settings.go` | `Settings` gains `Volume`; `UpdateSettings(func(*Settings))` replaces whole-file saves. |

## Lifecycle

- **Socket:** `$XDG_RUNTIME_DIR/tapedeck.sock`, else `os.TempDir()/tapedeck-<uid>.sock`, mode `0600`. On
  macOS `os.TempDir()` is the per-user `$TMPDIR`, so the path is private already.
- **Starting:** a client that cannot connect starts `tapedeck server` as a detached child
  (`SysProcAttr.Setsid`, stdin from `/dev/null`, stdout and stderr to the log) using `os.Executable()`,
  then retries the connection every 50ms for up to 3 seconds. Two clients starting it at once is safe:
  the second server finds the socket live and exits 0.
- **Stale socket:** a server that finds the socket file but cannot connect to it removes it and listens.
- **One server:** a live socket means a server is running; `tapedeck server` exits 0 with
  `already running`.
- **Stopping:** `quit` from `Q` in the TUI or `tapedeck server stop`. The server stops the player,
  closes every connection, removes the socket and exits 0. `SIGTERM` and `SIGINT` do the same.
- **Idle exit:** a server that has been stopped (nothing playing or paused) with no client connected
  for 30 minutes exits, so a forgotten server does not hold the audio device forever, while reopening
  the TUI soon after needs no new start. A paused song keeps it alive.
- **Log:** `~/Library/Logs/tapedeck/server.log` on macOS, `$XDG_STATE_HOME/tapedeck/server.log`
  elsewhere. One line per start, stop, error and failed song. Trimmed to its last 1 MB at start.
- **Volume:** the server starts at the `volume` saved in `settings.json` (100% when none is), and saves it
  on every change. The TUI writes `theme` to the same file, so each writer reads the file, changes only
  its own key and writes it back (`library.UpdateSettings`); neither drops the other's.
- **Version:** the `hello` reply carries the binary's build version. A client whose version differs
  says so (`server is from an older tapedeck; Q restarts it`) rather than guessing at a changed
  protocol. `make install` does not restart a running server.

## Protocol

Newline-delimited JSON over the socket. A connection stays open and carries any number of
request/reply pairs, in order. Every request has a `cmd`; every reply has `ok`, and `error` when `ok`
is false.

### State

Every reply that succeeds carries the state after the request was handled:

```json
{
  "state": "playing",
  "song": {"id": "dQw4w9WgXcQ", "artist": "Rick Astley", "title": "Never Gonna Give You Up", "duration": 213},
  "position": 12.4,
  "volume": 0.8,
  "shuffle": false,
  "queue": {"source": "Party", "filter": "", "index": 3, "length": 12},
  "library": 7
}
```

`state` is `stopped`, `playing` or `paused`; `song` is absent when stopped. `library` is a counter the
server bumps on every `reload`; a client that sees it change reloads its own list, so a song an agent
adds shows up in an open TUI.

### Commands

| `cmd` | Fields | Does |
|---|---|---|
| `hello` | | Returns `version` with the state. The first call on a connection. |
| `state` | | Nothing. |
| `frame` | `samples` | The state, plus the last `samples` mono samples heard (at most 4096), as base64 little-endian int16. The TUI calls it every tick for the visualizer. |
| `play` | `id`, `source?`, `filter?` | Builds the queue from `source` (a playlist name, or All songs when absent) narrowed by `filter` (the TUI's `/` text, matched as `library.Find` does), and plays `id` from it. `id` must be in that queue. |
| `play_list` | `source` | Plays a playlist from its first song (its first song in shuffle order when shuffle is on). |
| `pause`, `resume`, `toggle` | | |
| `next`, `previous` | | Moves through the queue, wrapping at both ends, as `n`/`p` do now. |
| `seek` | `to` or `by` (seconds) | Clamped to the song, as `Player.Seek` does now. |
| `volume` | `to` or `by` (0 to 1) | Clamped. Kept across songs, and saved to `settings.json` so the next server starts at it. |
| `shuffle` | `on` | |
| `stop` | | Stops playing; the queue stays. |
| `reload` | | Re-reads the queue's source from disk: deleted songs leave the queue (the current one stops and the next plays), renamed ones update, new ones join a filtered or playlist queue that now includes them. Bumps `library`. |
| `quit` | | Stops and exits. Replies before it goes. |

### The queue

- The queue is the list of song IDs the TUI showed when `play` was sent: the source, narrowed by the
  filter, in the source's order. It is kept by source and filter, not as the client's copy, so `reload`
  can rebuild it.
- Shuffle picks the next song at random from the queue without repeating the current one, as now.
  `previous` with shuffle on goes back through the songs actually played (a history of up to 100).
- A song ending plays the next one in the queue; the last one wraps to the first.
- A song whose file cannot be decoded is logged and skipped. Three failures in a row stop playback
  with the error in the state (`"error"` on the state object) so it does not spin through a broken
  library.

### Errors

| Case | Reply |
|---|---|
| Unknown `cmd`, bad JSON | `{"ok": false, "error": "unknown command \"x\""}`; the connection stays open. |
| `play` with an ID not in the queue it would build | `{"ok": false, "error": "<id> is not in Party"}` |
| No such playlist | `{"ok": false, "error": "no playlist named \"x\""}` |
| Audio device fails to open at start | The server logs it and exits 1; the client reports `could not start the server: see <log path>`. |

## Clients

### TUI

- Connects at start (starting the server if needed), and on each 50ms tick sends `frame` with as many
  samples as the visualizer needs. The reply's state replaces `m.player.State()`, `Position()` and
  `Volume()` in the view.
- Opening the TUI while music plays shows the queue's source and filter on the left, with the cursor
  on the playing song, so the list is what plays next. The song is on the stage.
- When the server goes away (it was stopped elsewhere, or crashed), the stage says `server stopped` and
  the next playback key starts a new one.
- `q` detaches. `Q` sends `quit`, then exits. The keys modal gains `Q  stop music and quit`.

### Command line

| Command | Does |
|---|---|
| `tapedeck pause`, `resume`, `toggle`, `next`, `prev`, `stop` | The command, then exits 0. Starts the server only for `resume` and `toggle`; the rest print `nothing playing` when no server answers. |
| `tapedeck status [--json]` | `▶ Artist - Title  1:12 / 3:32`, or the state JSON. Never starts the server: with none, it prints `stopped` and exits 0, which suits a status bar polling it. |
| `tapedeck volume <+n\|-n\|n>` | Percent. |
| `tapedeck seek <+s\|-s\|m:ss>` | |
| `tapedeck server stop`, `tapedeck server status` | Stop it; or print its PID, version, uptime and socket path. |

`tapedeck play <song>` and `tapedeck playlist play <name>` keep opening the TUI, now by asking the
server to play first and then attaching.

### MCP

`tapedeck mcp` is a client like the others. See [mcp.md](mcp.md).

## Testing

- `internal/server/queue.go`: build from a source and filter, next and previous with wrap, shuffle
  never repeats, history for `previous`, `reload` dropping the current song.
- `internal/server`: a real server on a socket in `t.TempDir()` with the fake sink and decoder the
  player tests already use; each command round-trips; two connections see the same state; idle exit
  with a short timeout; a stale socket file is replaced; a second server exits with `already running`.
- `internal/client`: starting the server is covered by swapping the start function, as `runTUI` is
  swapped in the CLI tests, so no test forks a real process.
- `internal/tui`: the model against a fake client that records requests and returns scripted states,
  replacing `fakePlayer`. The existing key tests become "this key sends that request".
- One end-to-end test builds the binary, runs `tapedeck server` with `TAPEDECK_LIBRARY` and the socket
  in a temp dir and a fake decoder (`TAPEDECK_FAKE_AUDIO=1`, test builds only), and drives it with
  `tapedeck next` and `tapedeck status --json`.

## Out of scope

- Remote control from another machine; the socket is local only.
- Gapless playback and crossfade.
- Persisting the queue and position across server restarts. A restarted server starts stopped.
- More than one user or more than one library per server. `TAPEDECK_LIBRARY` is read by the server at
  start; a client with a different value is told so in `hello` and refused.

## Options rejected

- **Keep playback in the TUI and add a control socket to it.** The first draft of the MCP spec did
  this. Agents and hotkeys could only reach an open TUI, and music still stopped when it closed.
- **The server owns the library too, and clients ask it for songs.** Every client would need a
  protocol call for what is a file read today, and the CLI's `list`, `add` and `rename` would stop
  working without a server. Files plus `reload` keep the library usable on its own.
- **Push updates over a subscription instead of polling `frame`.** The TUI already redraws every 50ms
  and needs fresh samples each time, so a request per tick is the same traffic with no extra state.
  A status bar polls `status` once a second.
- **A launchd agent.** Starting on demand from the first client needs no install step and works the
  same on Linux.
