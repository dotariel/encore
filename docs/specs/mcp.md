# MCP server

`encore mcp` gives an agent the same reach as the keyboard. It answers in JSON, so there is no text to parse.

It is one process per agent session and holds no state. Library tools work on the files directly, the same
code the CLI uses; playback tools go through the [playback server](server.md), so music an agent starts keeps
playing after the session ends.

A tool does what the matching key or command does, and tells the agent the same thing.

## Choices

- The instructions name the agent the person's DJ, so "dj, something upbeat" is a request to act through
  encore's tools, not a question about what they mean. The rest of the instructions is in the code.
- Text matching several songs is an error listing them, so the agent asks or narrows instead of guessing.
- Tools that change several songs resolve every name first, so a bad name changes nothing.
- `add_song` returns only once the file is saved, so `play` can follow straight away and a failure belongs to
  that call. It sends progress because it can take a minute.
- `now_playing` never starts a server: with none, nothing is playing. Every other playback tool starts it, so
  an agent can play music from nothing.
- Every request carries `from: agent`, so history knows who picked the song.
- No tool changes [settings](settings.md): privacy, keys and server behaviour are the person's. An agent that
  thinks one should change says so.

## Concurrency

The TUI, CLI and MCP server all write the library. Writes are atomic, so a reader never sees half a file, and
the last writer wins on a playlist. Two agents adding the same request may both download it; the second
overwrites the first with the same file, which is harmless.

## Out of scope

- Anything the [server](server.md) does not offer.
- MCP over HTTP or anything reachable off this machine.
- Resources and prompts: `list_songs` is cheap enough that a resource adds nothing yet.
- Search outside YouTube.
