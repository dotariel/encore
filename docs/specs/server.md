# Playback server

Playback runs in a background server, the way MOC does it. The TUI, the command line and the
[MCP server](mcp.md) are its clients, and the music keeps going when every client is gone: quitting the
TUI, closing the terminal or losing an SSH session does not stop it.

## Shape

```
encore (TUI) ──┐
encore pause ──┼──Unix socket──► encore server ──► player (ffmpeg → oto)
encore mcp ────┘                       │
                                         └──► ~/.encore/library (reads songs and playlists)
```

- **`encore server`** runs the daemon in the foreground. Nobody types it; clients start it.
- **The server owns** the player, the queue (which songs, in what order, which one is current, and up
  next), shuffle, volume, leveling, the advance to the next song when one ends, and the
  [background analysis](analysis.md) of songs. It does not own the library: clients still
  read and write the files directly through `app/internal/library`, and tell the server when they change
  them (`reload`).
- **Clients own** everything on screen: the list, the cursor, the filter, the theme, the modals. The TUI
  keeps its own copy of the library for the list, as it does today.
- **Quitting the TUI** with `q` detaches: the music keeps playing. `Q` stops the music and the server.

### Code

| Path | What it holds |
|---|---|
| `app/internal/server/server.go` | The listener, one goroutine per connection, the request dispatch, following the player to the next song, failure counting, idle exit. |
| `app/internal/server/queue.go` | The queue: source, order, current, shuffle, advance. Pure, no I/O, unit-tested on its own. |
| `app/internal/client/client.go` | `Dial` (starting the server if none answers), typed calls for each command, the socket path. Used by the TUI, the CLI and `encore mcp`. |
| `app/internal/protocol/protocol.go` | The request, reply and state types both sides marshal, the socket path, sample encoding, and `ParseTime` (`90` or `1:30`). |
| `app/internal/cli/server.go` | `server`, `server stop`, `server status`, `mcp`, the playback commands below, the build `Version`, and the log file. |
| `app/internal/tui/model.go` | The TUI's `Server` interface (the client), `request`, `frame`, and following the state. |
| `app/internal/library/settings.go` | `Settings` gains `Volume`; `UpdateSettings(func(*Settings))` replaces whole-file saves. |

## Lifecycle

- **Socket:** `ENCORE_SOCKET` when set, else `$XDG_RUNTIME_DIR/encore.sock`, else
  `os.TempDir()/encore-<uid>.sock`, mode `0600`. On macOS `os.TempDir()` is the per-user `$TMPDIR`, so the
  path is private already. macOS caps socket paths at 104 bytes, which is why tests put theirs under `/tmp`.
- **Starting:** a client that cannot connect starts `encore server` as a detached child
  (`SysProcAttr.Setsid`, stdin from `/dev/null`, stdout and stderr to the log) using `os.Executable()`,
  then retries the connection every 50ms for up to 3 seconds. Two clients starting it at once is safe:
  the second server finds the socket live and exits 0.
- **Stale socket:** a server that finds the socket file but cannot connect to it removes it and listens.
- **One server:** a live socket means a server is running; `encore server` exits 0 with
  `already running`.
- **Stopping:** `quit` from `Q` in the TUI or `encore server stop`. The server stops the player,
  closes every connection, removes the socket and exits 0. `SIGTERM`, `SIGINT` and `SIGHUP` do the same.
  `Serve` returns only after that cleanup, so the process never exits with the socket left behind.
- **Idle exit:** a server that has been stopped (nothing playing or paused) with no client connected
  for `idle_minutes` from [settings](settings.md) (30 by default, never when 0, read at each check) exits, so a forgotten server does not hold the audio device forever, while reopening
  the TUI soon after needs no new start. A paused song keeps it alive.
- **Log:** `~/Library/Logs/encore/server.log` on macOS, `$XDG_STATE_HOME/encore/server.log`
  elsewhere. One line per start, stop, error and failed song. Trimmed to its last 1 MB at start.
- **Volume:** the server starts at the `volume` saved in `settings.json` (100% when none is), and saves it
  on every change. The TUI writes `theme` to the same file, so each writer reads the file, changes only
  its own key and writes it back (`library.UpdateSettings`); neither drops the other's.
- **Version:** the `hello` reply carries the binary's build version (the VCS revision, `+dirty` when built
  from uncommitted changes). The TUI, finding a server from another build, says so in its status line
  (`Q stops it, and it restarts on the next key`). `make install` does not restart a running server.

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
| `play` | `id`, `source?`, `filter?` | Builds the queue from `source` (a [view](browse.md) such as `@liked` or `@artist:Abba`, a playlist name, or All songs when absent) narrowed by `filter` (the TUI's `/` text, matched as `library.Find` does), and plays `id` from it. `id` must be in that queue. |
| `play_list` | `source` | Plays a playlist or a view from its first song (a random one when shuffle is on). |
| `pause`, `resume`, `toggle` | | `resume` (and `toggle` when stopped) restarts the queue's song, or with no queue yet plays All songs from the top, so a hotkey bound to `toggle` starts music from nothing. |
| `next`, `previous` | | Moves through the queue, wrapping at both ends, as `n`/`p` do now. |
| `seek` | `to` or `by` (seconds) | Clamped to the song, as `Player.Seek` does now. |
| `volume` | `to` or `by` (0 to 1) | Clamped. Kept across songs, and saved to `settings.json` so the next server starts at it. |
| `shuffle` | `on` | |
| `mute` | `on?` | Silences the player and keeps the volume to return to; no `on` toggles. The state's `muted` says so while `volume` stays the level it returns to. A `volume` request unmutes first. Not saved: a new server starts unmuted. The TUI keeps its visualizer moving while muted but draws it, its peak caps and the lyrics line in the theme's muted grey, so the music is visibly carrying on without sound. |
| `stop` | | Stops playing; the queue stays. |
| `enqueue` | `id` | Adds the song to up next: it plays after the current one, before the queue goes on. Several play in the order queued. The song must be in the library; it need not be in the queue. |
| `dequeue` | `id?` | Takes the song's first place out of up next, or empties up next without `id`. |
| `reload` | `source?` | Re-reads the queue's source from disk: deleted songs leave the queue (the current one stops and the next plays), renamed ones update, new ones join a filtered or playlist queue that now includes them. A deleted playlist leaves the queue in All songs, still playing. `source` renames the queue's playlist first, sent by a client that just renamed it. Bumps `library`. |
| `quit` | | Stops and exits. Replies before it goes. |

### The queue

- The queue is the list of song IDs the TUI showed when `play` was sent: the source, narrowed by the
  filter, in the source's order. It is kept by source and filter, not as the client's copy, so `reload`
  can rebuild it.
- **Up next** is a short list ahead of the queue. `next`, and a song ending, play its first song; once
  it is empty the queue goes on from the place it was at, as if up next had not been there. A new
  `play` keeps it. `reload` drops songs no longer in the library from it, and when the playing song was
  deleted, up next plays before the queue does. The state lists it as `queue.up_next`.
- `previous` goes back through the songs actually played (up to 100, including up next's), and only
  when there are none moves one place back in the queue.
- Shuffle picks the next song at random from the queue without repeating the current one.
- A song ending plays the next one in the queue; the last one wraps to the first.
- A song that fails to start, or ends within a second of starting (what ffmpeg does with a file it
  cannot decode), is logged and skipped, with the reason in the state's `error`. Three failures in a
  row stop playback with `stopped after 3 songs failed in a row` in `error`, so a broken library does
  not spin. A song that plays past its first second, or any client command other than `hello`,
  `state` and `frame`, starts the count over.

### Errors

| Case | Reply |
|---|---|
| Unknown `cmd`, bad JSON | `{"ok": false, "error": "unknown command \"x\""}`; the connection stays open. |
| `play` with an ID not in the queue it would build | `{"ok": false, "error": "<id> is not in Party"}` |
| No such playlist | `{"ok": false, "error": "\"x\": no playlist by that name"}` |
| `hello` from a client with another library | `{"ok": false, "error": "the server plays from <dir>, not <dir>; stop it with encore server stop"}` |
| Audio device fails to open at start | The server logs it and exits 1; the client reports `could not start the server: see <log path>`. |

## History and background passes

- Every song started is a listen; when it ends, is left for another song, or the music stops, the server
  appends it to `history.jsonl` and counts it in `stats.json` (see [song-metadata.md](song-metadata.md)). Requests
  carry `from` (`person` or `agent`); a song started by the one before it ending is `queue`. A song that ends
  by itself within a second is a broken file and is not recorded.
- While stopped, the server runs two passes, one song at a time: [analysis](analysis.md) for songs with no gain or
  an older analysis, and, only when the person has turned it on, the enrich lookup. Each bumps `library`.

## Clients

### TUI

- Connects at start (starting the server if needed), and on each 50ms tick sends `frame` with as many
  samples as the visualizer needs. The reply's state replaces `m.player.State()`, `Position()` and
  `Volume()` in the view.
- Opening the TUI while music plays shows the queue's source and filter on the left, with the cursor
  on the playing song, so the list is what plays next. The song is on the stage.
- `frame` never starts a server. When the server goes away (it was stopped elsewhere, or crashed), the
  stage says `Server stopped` and the next playback key starts a new one.
- After changing the library (add, rename, delete, import, any playlist edit) it sends `reload`, and it
  re-reads its own list whenever the state's `library` count moves, so changes made elsewhere show up.
- `q` detaches. `Q` sends `quit`, then exits.
- `e` adds the selected song to up next and `E` empties it; the stage shows `up next` and the queued
  titles under the transport, as many as fit, then `+N`. `u` opens the queue: the song playing, every song in
  up next (`j`/`k` pick one, `x` removes it with `dequeue`, `E` clears them), and the next 8 songs of the list
  the music plays from, wrapping as the server does, or "shuffling from" it when shuffle is on.

### Command line

| Command | Does |
|---|---|
| `encore pause`, `resume`, `toggle`, `next`, `prev`, `stop` | The command, printing the state after it, then exits 0. Starts the server only for `resume` and `toggle`; the rest print `Nothing playing.` when no server answers. |
| `encore status [--json]` | `▶ Artist - Title  1:12 / 3:32`, or the state JSON. Never starts the server: with none, it prints `stopped` and exits 0, which suits a status bar polling it. |
| `encore volume <+n\|-n\|n>` | Percent. |
| `encore seek <+s\|-s\|m:ss\|s>` | Signed moves by seconds; unsigned is a place in the song. |
| `encore enqueue <n\|id\|text>` | Adds the song to up next. |
| `encore server stop`, `encore server status` | Stop it; or print its PID, version, start time, socket and log path. Both print `No server running.` when none answers. |

`add`, `delete`, `rename`, `import` and the playlist edits send `reload` to a running server once they
succeed.

`encore play <song>` and `encore playlist play <name>` keep opening the TUI, now by asking the
server to play first and then attaching.

### MCP

`encore mcp` is a client like the others. See [mcp.md](mcp.md).

## Testing

- `app/internal/server/queue_test.go`: next and previous with wrap, shuffle never repeats, history for
  `previous`, up next playing first and the queue resuming after it, `replace` keeping or moving past
  the current song and dropping deleted songs from up next.
- `app/internal/server/server_test.go`: every command against a fake player and a temp library; songs
  following each other; skipping and the failure limit; reload after delete, rename and playlist
  changes; two connections over a real socket; stale and running sockets; quit; idle exit and a paused
  server staying up.
- `app/internal/client`: against a scripted fake server on a socket, with `Start` swapped so no test forks a
  process: hello once per connection, starting and waiting, refused requests, a timeout and the redial
  after it.
- `app/internal/tui`: the model against a real `server.Server` with a fake player, called in process, so the
  key tests check what actually plays.
- `app/internal/cli`: the playback commands against a real server on a socket under `/tmp`, with no server,
  and with `newClient` swapped so nothing starts one.

## Out of scope

- Remote control from another machine; the socket is local only.
- Gapless playback and crossfade.
- Persisting the queue and position across server restarts. A restarted server starts stopped.
- More than one user or more than one library per server. `ENCORE_LIBRARY` is read by the server at
  start; a client with a different value is told so in `hello` and refused.
