# MCP server (design spec)

Status: design, not built. Depends on the [playback server](server.md), which is built first. When it lands, this content moves into a durable spec of the same name and the
open questions and rejected options come out.

## Problem

tapedeck's library and player are only reachable by a person at the keyboard. An agent such as Claude Code
can run `tapedeck list` and `tapedeck add` as shell commands, but it gets text to parse, and it cannot
see what is playing, start a song or a playlist, or skip one. An MCP server gives an
agent the same reach as the keyboard: "play something like Daft Punk", "make a playlist of everything I
added this week", "what is this song".

## Shape

```
Claude Code ──stdio (MCP)──► tapedeck mcp ──files──► ~/Music/tapedeck (library, playlists, found.json)
                                   │
                                   └──Unix socket──► tapedeck server ──► player
```

- `tapedeck mcp` is a new subcommand that speaks MCP over stdio, registered with
  `claude mcp add tapedeck -- tapedeck mcp`. It is one process per agent session and holds no state of
  its own.
- **Library tools** work on the files directly through `internal/library` and `internal/fetch`, the same
  code the CLI uses. After a change it sends `reload` to the server when one is running, so the queue
  and any open TUI pick it up. With no server running there is nothing to tell.
- **Playback tools** are calls to the [playback server](server.md) through `internal/client`, which starts
  the server if none is running. They work whether or not the TUI is open, and music an agent starts
  keeps playing after the agent session ends.

### New code

| Path | What it holds |
|---|---|
| `internal/mcp/server.go` | Tool registration and handlers, on `github.com/modelcontextprotocol/go-sdk`. |
| `internal/cli/cli.go` | The `mcp` subcommand. |

It builds on `internal/client` and `internal/protocol` from the server spec.

## Tools

Songs are named the way the CLI names them: a list number, a YouTube ID, or text matched against
"Artist - Title" (`library.One`). Text that matches more than one song is an error that lists the
matches, so the agent can ask or narrow it. Every result is JSON in the tool's text content.

### Library (no TUI needed)

| Tool | Input | Result | Notes |
|---|---|---|---|
| `list_songs` | `query?` | `[{n, id, artist, title, duration}]` | `query` filters like `tapedeck list text`. |
| `add_song` | `request` (words or a link) | the saved song | Runs yt-dlp; can take a minute. Sends MCP progress notifications while it runs, and honors cancellation through the request context. |
| `rename_song` | `song`, `artist`, `title` | the renamed song | |
| `delete_song` | `song` | `{deleted}` | Annotated `destructiveHint`. Also removes it from every playlist, as `library.Delete` does. |
| `list_playlists` | | `[{name, songs}]` | |
| `show_playlist` | `name` | `{name, songs: [...]}` in play order | Songs whose files are gone are skipped, as on screen. |
| `create_playlist` | `name`, `songs?` | the playlist | Names are unique ignoring case. |
| `add_to_playlist` | `name`, `song` | the playlist | A song already in it is not added twice. |
| `remove_from_playlist` | `name`, `song` | the playlist | |
| `rename_playlist` | `name`, `new_name` | the playlist | |
| `delete_playlist` | `name` | `{deleted}` | Annotated `destructiveHint`. Deletes the list, not the songs. |
| `import_from_leaf` | | `{copied, skipped}` | Same as `tapedeck import`. |

### Playback (through the server)

| Tool | Input | Result |
|---|---|---|
| `now_playing` | | The server's state: `{state, song, position, duration, volume, shuffle, queue}`. Does not start a server; with none, `{state: "stopped"}`. |
| `play` | `song?`, `playlist?` | The state after it starts. A playlist plays from its first song in its own order (server `play_list`); a song plays in All songs, or in `playlist` when both are given (server `play` with that source). Neither argument resumes. |
| `pause` / `resume` | | The state |
| `next` / `previous` | | The state |
| `seek` | `to` (`1:30` or seconds) or `by` (signed seconds) | The state |
| `set_volume` | `percent` (0 to 100) | The state |
| `set_shuffle` | `on` | The state |
| `stop` | | The state. Stops the music; the server stays up. |

`tapedeck mcp` resolves song text to an ID before it calls the server, which only takes IDs and
playlist names.

## Errors

| Case | What the agent gets |
|---|---|
| Text matches several songs | Tool error listing up to 10 matches as `n. Artist - Title`. |
| No match | Tool error `no song matches "<text>"`. |
| yt-dlp or ffmpeg missing | Tool error with the `brew install yt-dlp ffmpeg` hint from `fetch.CheckTools`. |
| Server could not start (playback tools) | Tool error `could not start the server: see <log path>`. |
| Server error (for example, no such playlist) | Tool error with the server's `error` text. |
| Server reply takes over 2 seconds | Tool error `the tapedeck server did not answer`. |

## Concurrency

The TUI, the CLI and `tapedeck mcp` all write the library. Every write already goes through
`writeAtomic`, so a reader never sees half a file. The last writer wins on the same playlist; each writer
sends `reload`, and the server's `library` counter makes an open TUI re-read before its next change.
Two agents adding the same request at once can both run yt-dlp; the second `Add` overwrites the first
with the same file, which is harmless.

## Testing

- `internal/mcp`: library handlers against a temp library and a fake fetcher (the `Fetcher` interface the
  TUI already uses); playback handlers against the fake client the TUI tests use, checking each tool
  sends the right request and resolves song text to an ID first.
- One end-to-end test runs `tapedeck mcp` over stdio with the SDK's client, lists the tools and calls
  `list_songs`.

## Out of scope

- Anything the [server](server.md) does not offer. Playback tools are a thin layer over its commands.
- MCP over HTTP or anything reachable off this machine.
- Resources and prompts. Tools cover the use cases; `list_songs` is cheap enough that a resource adds
  nothing yet.
- Lyrics, recommendations or search outside YouTube Music.

## Options rejected

- **`tapedeck mcp` plays audio itself.** It would need its own player and queue, and with the TUI also
  open the two would play over each other. One process, the server, owns the audio device.
- **A control socket in the TUI, with no server.** The first draft. Playback tools only worked while the
  TUI was open, and music stopped when it closed. The server replaces it.
- **Agents drive the CLI through a shell tool.** Works today for library changes, but gives no playback
  control, and every call pays for parsing text output instead of getting JSON.
- **Control through a command file in the library directory.** Slower, needs cleanup on crash, and has
  no reply channel for `now_playing`.

## Open questions

1. Should `add_song` return as soon as the song is found and keep downloading in the background, or block
   until the file is saved (as written)? Blocking is simpler and the agent can't play a half-saved song.
2. Should `play` start a server when none is running (as written), or should an agent only control music
   a person started?
