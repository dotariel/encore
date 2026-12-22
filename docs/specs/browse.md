# Browsing the library

As a library grows past a screenful, `tab` opens a browser in place of the song list, to show a part of it: a
**view**. A view is a source like a playlist: the list shows its songs, `/` filters inside it, and `P` plays
them all as the queue.

## The browser

```
  Show which songs?

  Library
  • All songs                214
    Liked                     31
    Recently added            12
    Most played               50

  Browse
    Shelves ▸                  7
    Artists ▸                 88
    Genres ▸                  14
    Tags ▸                     9
    Decades ▸                  6

  Playlists
    Road Trip                 18
```

- **Library**: All songs; Liked (liked songs, library order); Recently added (songs whose file was saved in the
  last 30 days, newest first); Most played (songs with full listens, most first, at most 50).
- **Browse**: each kind opens its groups, A to Z ignoring case, with the songs each holds: every
  [shelf](shelves.md), artist, genre, tag (activities; `not:` tags are left out, since they say where a song doesn't belong) and decade (from the
  song's year). A kind's count is how many groups it has.
- **Playlists**: as before; `n`, `r` and `d` create, rename and delete them here.
- Rows with no songs, and kinds with no groups, are left out: Shelves appear once a song is placed on one, Genres once online lookups have run, Decades
  once years are known.
- `j`/`k`, `g`/`G` move past the headings; `enter` shows a view or opens a kind; inside a kind `esc` (or `h`)
  goes back to the top with the cursor on that kind; at the top `esc` or `tab` closes. `•` marks what the list
  shows, and `tab` reopens on it, inside its kind.
- The list's heading names the view: "Liked", "Artist · Daft Punk", "1980s".

## Views as sources

A view is written as a queue source with an `@`: `@liked`, `@recent`, `@top`, `@shelf:<name>`, `@artist:<name>`, `@genre:<name>`,
`@tag:<name>`, `@decade:<1980>`. Playlist names can't start with `@`, so the two never collide. `P` sends the view
as `source` in `play_list`; the server resolves it with the same code (`library.View.Songs`), so the queue
matches the list. The queue is fixed once made: Recently added and Most played are worked out then, and a later
listen that reorders Most played doesn't touch it.

Agents play views through the `play` tool's `view` argument (`liked`, `recent`, `top`, `shelf:<name>`, `artist:<name>`,
`genre:<name>`, `tag:<name>`, `decade:<1980>`), with or without a `song`; anything else is an error listing these.

## Code

| Path | What it holds |
|---|---|
| `app/internal/library/view.go` | `View`, `ParseView`, `Source`, `Name`, `Songs`, `Groups` |
| `app/internal/library/library.go` | `Track.Added`, the song file's time |
| `app/internal/tui/browse.go` | The browser's rows, movement, choosing and drawing; `showView` |
| `app/internal/server/server.go` | `ids` resolves a view source |
| `app/internal/mcp/server.go` | The `play` tool's `view` |

## Testing

- `library`: each view's songs and order, its name and source; only view sources parse as views; groups count
  songs per value ignoring case; a playlist can't be named like a view.
- `tui`: `tab` shows Library and Browse; Artists opens A to Z; choosing one shows its songs under its name and
  `P` queues them; `tab` reopens on it and `esc` goes back to Artists; Liked appears
  once a song is liked.
- `server`: playing a view queues only its songs.
- `mcp`: `play` with a view, with and without a song; an unknown view is an error.
