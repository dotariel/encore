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
  "loop": false,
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
| `play` | `id` | Plays the song now: it goes into the queue right after the current song (or at the end once the queue ended) and becomes current, so what was coming still follows it. |
| `play_list` | `source?`, `filter?`, `id?` | Replaces the whole queue with a [view](browse.md) (`@liked`, `@artist:Abba`), a playlist, or All songs [shelf by shelf](shelves.md) when absent, narrowed by `filter` (the TUI's `/` text), in its order (mixed when shuffle is on), and plays from its first song, or from `id`, which must be in it. A source with no songs is an error. |
| `pause`, `resume`, `toggle` | | `resume` (and `toggle` when stopped) plays the queue's current song, or its first when nothing has played yet. With nothing left to play it is an error: `the queue is empty: play a song, or add one with e`. |
| `next`, `previous` | | Moves through the queue. `next` past the last song stops the music; `previous` on the first replays it. |
| `seek` | `to` or `by` (seconds) | Clamped to the song, as `Player.Seek` does now. |
| `volume` | `to` or `by` (0 to 1) | Clamped. Kept across songs, and saved to `settings.json` so the next server starts at it. |
| `shuffle` | `on` | |
| `loop` | `on?` | Repeats the playing song, as [the queue](#the-queue) says; no `on` toggles. The state's `loop` says whether it is on. Turning it on while stopped is an error: `nothing is playing to loop`. |
| `mute` | `on?` | Silences the player and keeps the volume to return to; no `on` toggles. The state's `muted` says so while `volume` stays the level it returns to. A `volume` request unmutes first. Not saved: a new server starts unmuted. The TUI keeps its visualizer moving while muted but draws it, its peak caps and the lyrics line in the theme's muted grey, so the music is visibly carrying on without sound. |
| `stop` | | Stops playing; the queue stays. |
| `enqueue` | `id` | Adds the song to the end of the queue. The song must be in the library. |
| `dequeue` | `id?` | Takes the song's first coming place out of the queue, or every coming song without `id`; the current song keeps playing. |
| `move` | `id`, `by` | Moves the song's first coming place `by` places later (negative: earlier), staying among the coming songs. |
| `reload` | | Takes songs no longer in the library out of the queue (a deleted current song gives way to the next) and picks up renames. The queue doesn't follow its source: songs added to the library or to a playlist that is playing join only when it is played again. Bumps `library`. |
| `quit` | | Stops and exits. Replies before it goes. |

### The queue

- The queue is the songs asked for, in play order: those played, the current one, then those to come.
  It starts empty and holds only what was put in it: `play` puts a song in after the current one,
  `enqueue` at the end, `play_list` replaces it all. When its last song ends, the music stops; nothing
  plays on its own.
- It is kept in `queue.json` in the library (the songs and the current place) after every change, so
  a restarted server has it, stopped, ready for `resume`. Songs deleted meanwhile are dropped on load.
- The state's `queue` holds `index` (the current song's place: -1 before the first, `length` once the
  last ended), `length`, and `up_next`: the songs to come, at most 200.
- The names in `up_next` come from the server's memory, so answering a `frame` reads no song files. It
  reads a song's file the first time the song is in `up_next`, and forgets every name whenever `library`
  moves (a `reload`, or a finished analysis or enrich), so a song renamed elsewhere shows its new name
  once the renaming client sends `reload`. A queued song whose file cannot be read is left out.
- Shuffle mixes the songs to come when it is turned on, and the songs of each `play_list` after; the
  queue then plays straight through in that order.
- Loop belongs to the playing song. Each time the song ends by itself the server starts it again, a new
  listen, and the queue keeps its place. Loop ends on `next`, when another song starts (`play`, or the
  looped song skipped or deleted) or when the music stops; pausing, seeking and replaying the same song keep
  it. It is not saved.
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
- The passes, and the lookup of songs still missing cover art, read the library without holding the
  lock that requests take, so a client is answered while they scan. A pass whose scan ends after a song
  started picks nothing.

## Clients

### TUI

- Connects at start (starting the server if needed), and on each 50ms tick sends `frame` with as many
  samples as the visualizer needs. The reply's state replaces `m.player.State()`, `Position()` and
  `Volume()` in the view.
- `frame` runs off the UI loop, one at a time: a tick while one is on its way sends none, and moving
  through the list never waits on the server. A key that is a server command (`space`, `+`, `n`) waits
  for its own reply. A `frame` reply that left the server before one of the TUI's own requests is
  dropped, so it never undoes a volume, pause or seek.
- Opening the TUI while music plays puts the cursor on the playing song, or on its [shelf](shelves.md) when that is folded. The song is on the stage.
- A key acts on one of two songs. `space`, the seek keys, `n`, `p`, `.` and `c` act on the **playing** song.
  `enter`, `e`, `f`, `F`, `t`, `m`, `S`, `o`, `O`, `r` and `d` act on the **selected** song, the cursor's. While the
  list is hidden (`b`) the cursor is out of sight, so all of these but `enter` act on the playing
  song. `enter` and the list's own keys (`z`, `x`, `J`, `K`) go by the cursor. `?` groups the keys the same way.
- When the song changes, the cursor follows it only from the song that played before it, or from the heading of
  that song's folded shelf. A cursor the person moved elsewhere stays. The music stopping in between changes nothing.
- `w` puts the cursor on the playing song: it shows a hidden list, opens a folded shelf, and goes to All songs
  with no filter when the list shown lacks the song. The status line names the song, also when the cursor was on it, or says that
  no library song is playing.
- `frame` never starts a server. When the server goes away (it was stopped elsewhere, or crashed), the
  stage says `Server stopped` and the next playback key starts a new one.
- After changing the library (add, rename, delete, import, any playlist edit) it sends `reload`, and it
  re-reads its own list, its settings and the playing song's details whenever the state's `library` count
  moves, so changes made elsewhere show up. The song list and the stage are drawn from what it read:
  drawing them reads no file.
- The status line fades a new message in, and in the song list fades it out after three seconds,
  leaving the key hints. A prompt, a message shown while a box is open, or progress ending in "…" stays
  while it waits, and gets its three seconds once the song list is back. An error, or the warning that
  the server is from another build, stays until the next key or the next message. The `terminal` theme, which keeps the terminal's colors, shows the message without fading.
- `q` detaches. `Q` sends `quit`, then exits.
- `enter` plays the selected song now (`play`); `P` plays the whole list as shown, the view or playlist
  narrowed by the filter, as the queue (`play_list`); `e` adds the selected song to the end (`enqueue`) and
  `E` clears what's coming. `a` adds a song to the library and puts it at the end of the queue (`enqueue`),
  leaving what plays alone. The stage shows `up next` and the coming titles under the transport, as many
  as fit, then `+N`. `u` opens the queue: the song playing and every song to come (`j`/`k` pick one, `k` above the
  first reaches the song playing, `J`/`K` move it with `move`, `x` removes it with `dequeue`, `E` clears them,
  `S` finds songs like the one picked as [similar.md](similar.md) says), noting when it's shuffled, when the
  playing song is on loop, and otherwise that the music stops after the last. `.` toggles `loop`; the transport
  line shows `loop` while it is on.

### Command line

| Command | Does |
|---|---|
| `encore pause`, `resume`, `toggle`, `next`, `prev`, `stop` | The command, printing the state after it, then exits 0. Starts the server only for `resume` and `toggle`; the rest print `Nothing playing.` when no server answers. |
| `encore status [--json]` | `▶ Artist - Title  1:12 / 3:32`, or the state JSON. Never starts the server: with none, it prints `stopped` and exits 0, which suits a status bar polling it. |
| `encore volume <+n\|-n\|n>` | Percent. |
| `encore loop [on\|off]` | Repeats the playing song; no argument toggles. The state it prints ends in `(loop)` while it is on. |
| `encore seek <+s\|-s\|m:ss\|s>` | Signed moves by seconds; unsigned is a place in the song. |
| `encore enqueue <n\|id\|text>` | Adds the song to the end of the queue. |
| `encore server stop`, `encore server status` | Stop it; or print its PID, version, start time, socket and log path. Both print `No server running.` when none answers. |

`add`, `delete`, `rename`, `import` and the playlist edits send `reload` to a running server once they
succeed.

`encore play <song>` and `encore playlist play <name>` keep opening the TUI, now by asking the
server to play first and then attaching.

### MCP

`encore mcp` is a client like the others. See [mcp.md](mcp.md).

## Testing

- `app/internal/server/queue_test.go`: playing now keeps what was coming; the queue ends instead of
  wrapping; adding appends and a stopped queue starts at its first song; previous stays on the first;
  replacing; removing, moving and clearing only coming songs; shuffle mixes only what's coming; dropping
  deleted songs keeps the place or moves past a deleted current one.
- `app/internal/server/server_test.go`: every command against a fake player and a temp library; songs
  following each other and the last stopping the music; a looped song repeating and what ends the loop; skipping and the failure limit; reload after
  delete and rename, and a queue outliving its playlist; the queue surviving a restart; two connections over a real socket; stale and running sockets; quit; idle exit and a paused
  server staying up; `up_next` names kept until `library` moves, and unreadable songs left out.
  `server_unix_test.go` holds a song file open with a FIFO to show that requests are answered while a
  background pass reads the library, and that a pass whose scan ends after a song started picks nothing.
- `app/internal/client`: against a scripted fake server on a socket, with `Start` swapped so no test forks a
  process: hello once per connection, starting and waiting, refused requests, a timeout and the redial
  after it.
- `app/internal/tui`: when the cursor follows a change of song and when it stays, a stop in between included; each
  song key with the list hidden; `w` from a filter, a playlist, a folded shelf and a hidden list.
- `app/internal/tui`: the model against a real `server.Server` with a fake player, called in process, so the
  key tests check what actually plays. A tick's `frame` is a command the tests run themselves, to deliver
  its reply in order or late.
- `app/internal/cli`: the playback commands against a real server on a socket under `/tmp`, with no server,
  and with `newClient` swapped so nothing starts one.

## Out of scope

- Remote control from another machine; the socket is local only.
- Gapless playback and crossfade.
- Persisting the queue and position across server restarts. A restarted server starts stopped.
- More than one user or more than one library per server. `ENCORE_LIBRARY` is read by the server at
  start; a client with a different value is told so in `hello` and refused.
