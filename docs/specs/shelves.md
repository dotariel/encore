# Shelves

All songs sorted by artist reads as a random list when most artists have one song. A **shelf** is a group of
songs by style, and every song is on exactly one, so All songs becomes a short list of shelves to open.

```
  All songs                         60

  ▸ 80s & classics                  12
  ▾ Ambient & downtempo              9
      Kerala
      Bonobo                      3:58
      …
  ▸ Dance pop                     ♪ 12
```

## Which shelf a song is on

- `shelf` in the song's `<id>.json` is the shelf the person or an agent chose: any name up to 40 characters.
  Names that differ only in case are one shelf.
- A song without one gets a guess each time the library loads: the shelf of a song by the same artist, else
  the shelf whose songs share the most genres with it on average, else **Not shelved**. Guesses are never saved,
  so they follow the library as songs are placed.
- Until a first song is placed the library has no shelves, and All songs is the plain list by artist.

## In the player

- Shelves run A to Z ignoring case, Not shelved last, each with its song count. Songs keep the library's order
  inside a shelf.
- `enter` on a heading opens or folds it. `z` folds the shelf of the selected song. `Z` folds every shelf, or
  opens them all when none is open. All start folded; the open ones are kept in `settings.json` as
  `open_shelves`.
- `P` on a heading plays that shelf. `P` on a song plays All songs, folded shelves included, shelf by shelf; the
  server queues All songs in the same order (`library.ByShelf`).
- `♪` on a heading marks the shelf of the playing song. When the cursor [follows](server.md#tui) a
  change of song onto a folded shelf, it goes to the heading and the shelf stays folded; `w` opens the shelf. The song info box and the add-to-playlist picker keep the
  song they were opened for, wherever the cursor goes.
- `O` asks for the selected song's shelf; an empty answer goes back to the guess. The song info box (`m`) shows
  the shelf, with "(guessed)" when nobody chose it.
- A filter's matches, views and playlists show without headings.
- Shelves are also a kind in the [browser](browse.md), and a view: `@shelf:<name>`.

## Elsewhere

- CLI: `encore shelf <song> "Modern rock"`, with `""` to go back to the guess. `encore list --long` shows each
  song's shelf.
- MCP: `shelve_songs {songs, shelf}`; `list_songs` gives each song's `shelf`, chosen or guessed; `play` takes
  the view `shelf:<name>`.

## Code

| Path | What it holds |
|---|---|
| `app/internal/library/shelf.go` | `SetShelf`, the guess, `ByShelf`, `Unshelved` |
| `app/internal/library/library.go` | `Track.Shelf` (chosen, saved) and `Track.On` (shown, set by `Load`) |
| `app/internal/tui/shelves.go` | The list's rows, folding, the heading, the `O` prompt |

## Testing

- `library`: guesses by artist, then genres; no shelves until one is chosen; the order; the view; a guess is
  not saved.
- `tui`: opening and folding, and that it is kept; `P` on a heading and on a song; the playing mark; a filter
  over folded shelves; `O`; `w` onto a folded shelf; scrolling with rows of both heights.
- `server`: All songs queue shelf by shelf.
- `mcp`, `cli`: placing songs, and clearing on the command line.
