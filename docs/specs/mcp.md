# MCP server

`encore mcp` gives an agent such as Claude Code the same reach as the keyboard: list and change the
library, and see and control what plays ("play something like Daft Punk", "make a playlist of everything
I added this week", "what is this song"). It answers in JSON, not text to parse.

## Shape

```
Claude Code ──stdio (MCP)──► encore mcp ──files──► ~/.encore/library (library, playlists, found.json)
                                   │
                                   └──Unix socket──► encore server ──► player
```

- `encore mcp` is a new subcommand that speaks MCP over stdio, registered with
  `claude mcp add encore -- encore mcp`. It is one process per agent session and holds no state of
  its own.
- **Library tools** work on the files directly through `app/internal/library` and `app/internal/fetch`, the same
  code the CLI uses. After a change it sends `reload` to the server when one is running, so the queue
  and any open TUI pick it up. With no server running there is nothing to tell.
- **Playback tools** are calls to the [playback server](server.md) through `app/internal/client`, which starts
  the server if none is running. They work whether or not the TUI is open, and music an agent starts
  keeps playing after the agent session ends.

### New code

| Path | What it holds |
|---|---|
| `app/internal/mcp/server.go` | `NewServer`: tool registration and handlers, on `github.com/modelcontextprotocol/go-sdk`. |
| `app/internal/cli/server.go` | The `mcp` subcommand, serving on stdio. |

It builds on `app/internal/client` and `app/internal/protocol` from the server spec.

## Instructions

The server sends `mcp.Instructions` with its initialize result: how to play music for a person while working
on something else. It opens by naming the agent the person's DJ, so "dj, something upbeat" or "hey DJ, skip
this" is a request to act through encore's tools, not a question about what they mean. Check `now_playing` first, prefer the library over `add_song`, keep changes small and name
them, use `enqueue` for "after this one", never stop the music unasked, and pick or ask when a name matches
several songs. Then starting filters for common tasks (focus, debugging, celebrating, winding down), to prefer
songs tagged for the task, and to record the person's reactions with `like_song` and `tag_songs`. Then
activities: turn "I like this when I'm working on X" into a tag, reusing one from `list_tags`; turn "not this one
when I'm doing X" into the avoid tag `not:X`; and ask for an activity's tag first when the person starts it. Last, [shelves](shelves.md): correct a wrong or missing
guess with `shelve_songs`, using a shelf already in use unless the person asks for a new one. Every request
the MCP server sends the playback server carries `from: agent`, so the history knows the agent picked it. No
tool changes [settings](settings.md): they are the person's.

## Tools

Songs are named the way the CLI names them: a list number, a YouTube ID, or text matched against
"Artist - Title" (`library.One`). Text that matches more than one song is a tool error that lists up to
10 of them as `n. Artist - Title`, so the agent can ask or narrow it. Every result is JSON, in the
tool's structured content and as text. Tools that only read are annotated `readOnlyHint`; `add_song` and
`similar_songs` are `openWorldHint`.

### Library (no TUI needed)

| Tool | Input | Result | Notes |
|---|---|---|---|
| `list_songs` | `query?` and the filters in [song-metadata.md](song-metadata.md) | `{songs: [...]}`, each with `album`, `year`, `genres`, `moods`, `tags`, `description`, `shelf`, `liked`, `sound` (its features) and `listens` (its counters) | Disliked songs are left out unless `liked: false`; an unknown sort is an error. |
| `like_song` | `song`, `liked` (true, false or null) | the song | |
| `tag_songs` | `songs`, `add?`, `remove?` | the songs | Every song is resolved before any change, so a bad name changes nothing. |
| `shelve_songs` | `songs`, `shelf` | the songs | Puts them on one [shelf](shelves.md); an empty `shelf` goes back to the guess. Resolves every song first, as `tag_songs` does. |
| `list_tags` | | `{tags: [{tag, songs}]}` | Most used first. |
| `describe_song` | `song`, `description` | the song | One line, at most 200 characters; empty clears it. |
| `get_lyrics` | `song`, `synced?`, `refresh?` | `{song, lyrics, timed}` | The words, or the LRC text with `synced`; looked up on LRCLIB once, then cached ([lyrics.md](lyrics.md)). No lyrics is an error. |
| `add_song` | `request` (words or a link) | the saved song | Runs yt-dlp and returns once the file is saved, so `play` can follow straight away and a failure is this tool's error. Can take a minute; when the call carries a progress token it sends a progress notification every 5 seconds, and it honors cancellation through the request context. |
| `similar_songs` | `song`, `limit?` (20 when unset, at most 50) | `{seed, songs: [{artist, title, reason?, in_library, id?, fetch}]}`, in YouTube's order | The song's YouTube Music radio, as [similar.md](similar.md) says. `fetch` is what to pass `add_song`; `id` is set for songs the library holds. Annotated `openWorldHint`; it saves the radio, so not `readOnlyHint`. A failed lookup is a tool error. |
| `rename_song` | `song`, `artist`, `title` | the renamed song | |
| `delete_song` | `song` | `{deleted}` | Annotated `destructiveHint`. Also removes it from every playlist, as `library.Delete` does. |
| `list_playlists` | | `{playlists: [{name, songs}]}` | |
| `show_playlist` | `name` | `{name, songs: [...]}` in play order | Songs whose files are gone are skipped, as on screen. |
| `create_playlist` | `name`, `songs?` | the playlist | Names are unique ignoring case. |
| `add_to_playlist` | `name`, `song` | the playlist | A song already in it is not added twice. |
| `remove_from_playlist` | `name`, `song` | the playlist | |
| `rename_playlist` | `name`, `new_name` | the playlist | When it is the playlist playing, the server's queue follows the new name. |
| `delete_playlist` | `name` | `{deleted}` | Annotated `destructiveHint`. Deletes the list, not the songs. |
| `import_from_leaf` | | `{copied, skipped}` | Same as `encore import`. |

### Playback (through the server)

| Tool | Input | Result |
|---|---|---|
| `now_playing` | | The server's state: `{state, song, position, volume, shuffle, loop, queue, ...}`, with `queue.up_next`, and `info`: everything the library knows of the song. Does not start a server; with none, `{state: "stopped"}`. |
| `play` | `song?`, `playlist?`, `view?` | The state after it starts. A song alone plays now, after the current one, with what was queued following (server `play`). A playlist or view replaces the queue and plays from its first song, or from `song` when given (server `play_list`). None resumes the queue. |
| `pause` / `resume` | | The state |
| `next` / `previous` | | The state |
| `seek` | `to` (`1:30` or seconds) or `by` (signed seconds) | The state |
| `set_volume` | `percent` (0 to 100) | The state |
| `set_shuffle` | `on` | The state |
| `set_loop` | `on` | The state. Repeats the playing song (server [`loop`](server.md#the-queue)); a tool error when nothing plays. |
| `mute` | `on` | The state. Silences the music and keeps the volume; `on: false` brings it back. |
| `enqueue` | `song` | The state. Adds the song to the end of the queue. |
| `clear_up_next` | | The state. Takes every coming song out of the queue. |
| `stop` | | The state. Stops the music; the server stays up. |

`encore mcp` resolves song text to an ID before it calls the server, which only takes IDs and
playlist names. Every playback tool except `now_playing` starts the server when none is running, so an
agent can start music from nothing; Claude Code asks before each call unless the tool is allowed.

## Errors

| Case | What the agent gets |
|---|---|
| Text matches several songs | Tool error listing up to 10 matches as `n. Artist - Title`. |
| No match | Tool error `no song matches "<text>"`. |
| yt-dlp or ffmpeg missing | Tool error with the `brew install yt-dlp ffmpeg` hint from `fetch.CheckTools`; `similar_songs` needs and names only yt-dlp. |
| Server could not start (playback tools) | Tool error `could not start the server: see <log path>`. |
| A playback request the server refuses | Tool error with the server's text, for example `"x": no playlist by that name`. |
| Server reply takes over 2 seconds | Tool error `the encore server did not answer`. |

## Concurrency

The TUI, the CLI and `encore mcp` all write the library. Every write already goes through
`writeAtomic`, so a reader never sees half a file. The last writer wins on the same playlist; each writer
sends `reload`, and the server's `library` counter makes an open TUI re-read before its next change.
Two agents adding the same request at once can both run yt-dlp; the second `Add` overwrites the first
with the same file, which is harmless.

## Testing

- `app/internal/mcp/server_test.go`: the initialize result carries the instructions; an SDK client over in-memory transports, against a temp library, a fake
  fetcher and a fake player that records requests: the tool list and annotations, filtering, ambiguous
  references, `add_song` telling the server, playlist order, `play` resolving songs and playlists and
  starting the server, seek, volume, shuffle and loop requests, `now_playing` with no server, a rename
  of the playing playlist, and `similar_songs` against a fake finder: songs in order, marked in the library,
  the limit capped, and a failed lookup as a tool error.

## Out of scope

- Anything the [server](server.md) does not offer. Playback tools are a thin layer over its commands.
- MCP over HTTP or anything reachable off this machine.
- Resources and prompts. Tools cover the use cases; `list_songs` is cheap enough that a resource adds
  nothing yet.
- Search outside YouTube.
