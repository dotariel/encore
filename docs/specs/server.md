# Playback server

Playback runs in a background server, the way MOC does it, so the music keeps going when every client is
gone: quitting the TUI, closing the terminal or losing an SSH session does not stop it. The TUI, the command
line and the [MCP server](mcp.md) are all clients.

The server owns whatever has to outlive a client (the player, the queue, volume, the background passes). It
does not own the library: clients read and write the files directly and tell the server with `reload`.
Clients own everything on screen.

## Lifecycle

- **Socket:** macOS caps socket paths at 104 bytes, which is why tests put theirs under `/tmp`. Its mode and
  the per-user temp folder keep it private.
- **Starting:** clients start the server, so nobody has to. Two starting it at once is safe: the second finds
  the socket live and exits cleanly.
- **Idle exit:** a stopped server with no client exits after a while, so a forgotten one does not hold the
  audio device forever, while reopening the TUI soon after needs no new start. A paused song keeps it alive.
- **Settings:** more than one process writes `settings.json`, so each writer reads it, changes only its own
  key and writes it back. Neither drops the other's.
- **Version:** an installed update does not restart a running server, so the TUI says when the server is from
  another build.

## Protocol

Newline-delimited JSON over the socket. Every successful reply carries the whole state, so a client never
needs a second request to redraw. The state's `library` counter moves on every change to the library, which
is how a song an agent adds shows up in an open TUI.

### The queue

- It holds only what was asked for, and the music stops when it runs out. Nothing plays on its own.
- It doesn't follow its source: songs added to a playlist that is playing join only when it is played again.
- It survives a restart, but a restarted server starts stopped.
- Answering a `frame` reads no song files: names come from memory, because the TUI asks every tick.
- Loop belongs to the playing song and is not saved.
- ffmpeg ends the stream at once, without an error, on a file it cannot decode. So a song that ends within a
  second counts as a failure. Several failures in a row stop playback, so a broken library does not spin.

## History and background passes

- A song that ends by itself within a second is a broken file and is not recorded as a listen.
- [Analysis](analysis.md) and enrich run only while stopped, one song at a time, and read the library without
  holding the lock requests take, so a client is answered while they scan.

## Clients

### TUI

- The list never waits: `frame` runs off the UI loop, one at a time, and drawing reads no file. A reply that
  left the server before one of the TUI's own requests is dropped, so it never undoes a volume, pause or seek.
- A key acts on either the playing song (transport keys) or the selected one (keys about a song). While the
  list is hidden the cursor is out of sight, so song keys act on the playing song.
- The cursor follows a change of song only when it was on the song that played before. A cursor the person
  moved elsewhere stays.
- A progress message stays while it waits and errors stay until the next key, so neither is missed.

### Command line

Only `resume` and `toggle` start the server. `status` never does, so a status bar can poll it.

## Out of scope

- Remote control from another machine; the socket is local only.
- Gapless playback and crossfade.
- Persisting the position across server restarts.
- More than one user or library per server. A client with a different `ENCORE_LIBRARY` is refused.
