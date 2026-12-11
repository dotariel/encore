# Lyrics

The stage shows the line being sung, under the visualizer, timed to the music, and `encore lyrics` and the MCP
tool `get_lyrics` print a song's lyrics. Lyrics come from [LRCLIB](https://lrclib.net), a free lyrics database
that needs no key, and are cached beside the song.

## Fetching

- **Who:** the TUI, in the background, when the playing song changes, captions are on, and the song has
  no cached answer; the [enrich pass](song-metadata.md) when the person turned it on; and `encore lyrics` and
  `get_lyrics`, when asked for a song never looked up or with `--refresh` / `refresh`. All go through
  `lyrics.ForTrack` and `lyrics.Store`, so they cache the same way.
- **Request:** `GET https://lrclib.net/api/get?artist_name=<artist>&track_name=<title>&duration=<seconds>`.
  On 404 it searches, `GET /api/search?track_name=<title>&artist_name=<artist>`, and takes the first
  result with synced lyrics whose duration is within 5 seconds of the song's.
- **Cleaning the names first,** since YouTube titles carry noise LRCLIB does not:
  - bracketed parts naming the upload, not the song (`(Official Video)`, `[HD]`, `(Lyrics)`,
    `(Official Audio)`, `(Visualizer)`, `(Remastered 2009)`), matched case-blind on the words
    official, video, audio, lyric, lyrics, visualizer, hd, 4k, remaster, remastered;
  - `ft.`/`feat.` and what follows, in the title;
  - in the artist, ` - Topic` (YouTube's auto channels) and everything from the first `,`, `&`, `x` or
    `feat.`, so `Shakira, Burna Boy` asks for `Shakira`.
- **Client:** a 10-second timeout and the User-Agent `encore`, with nothing about the person.

## Cache

| File | Means |
|---|---|
| `<id>.lrc` | The synced lyrics, as LRC text. |
| `<id>.txt` | Lyrics without timings, kept when LRCLIB has only those. Captions can't use them; `encore lyrics` and `get_lyrics` can. |
| `<id>.nolyrics` | Empty. LRCLIB has no lyrics for this song, or marks it instrumental. Not asked again. |

A network error or a 5xx writes nothing, so the next play asks again. `library.Delete` removes both
files; `library.Rename` removes them too, since a corrected title is the usual reason no lyrics were found.

## LRC

Lines look like `[01:02.50]text`. A line may carry several timestamps (`[00:12.00][01:30.00]chorus`).
Metadata tags (`[ar:...]`, `[ti:...]`, `[length:...]`) are skipped; `[offset:+250]` shifts every
timestamp by that many milliseconds, later for positive. Lines without a timestamp are ignored. The
parsed lyrics are the lines sorted by time.

## Getting them out

- `encore lyrics <song>` prints the words, one sung line per line, from the synced lyrics with their timings and
  metadata removed, or from the plain lyrics. `--synced` prints the LRC text instead, and is an error for a song
  with plain lyrics only. `--refresh` drops the cache and asks again. A song with no lyrics is an error, exit 1.
- MCP `get_lyrics {song, synced?, refresh?}` returns `{song, lyrics, timed}` the same way, so an agent can read a
  song's words, to tag its mood or answer what a line says.

## Showing them

- The current line is the last one whose time is at or before the server's position (from `frame`, every
  50ms). Before the first line, or on an empty line, the row is blank.
- One row, centered, in the theme's bright text, between the visualizer and the progress bar, cut with
  `…` to the stage width. The row is there only when captions are on, so turning them off gives the
  stage that row back.
- **`c`** toggles captions, saved as `captions` in `settings.json`; on by default. The bottom key hints
  show `c captions` highlighted when they are on. While a fetch runs the row says `finding lyrics…`
  in the faint color; with none found it stays blank.

## Code

| Path | What it holds |
|---|---|
| `app/internal/lyrics/lyrics.go` | `Parse(lrc) Lines`, `Lines.At(seconds) string`, `Clean(artist, title)`. |
| `app/internal/lyrics/lrclib.go` | `Fetcher.Fetch(ctx, track) (lrc string, found bool, err error)`; its base URL and `http.Client` are fields, for tests. |
| `app/internal/lyrics/cache.go` | `ForTrack` (cached, else look up and store), `Store`, `Cached`, `Song.Text`, `PlainText`. |
| `app/internal/library/sidecar.go` | `Lyrics`, `PlainLyrics`, `SaveLyrics`, `SavePlainLyrics`, `SaveNoLyrics`, `ForgetLyrics`, sidecar removal. |
| `app/internal/cli/meta.go`, `app/internal/mcp/server.go` | `encore lyrics`, `get_lyrics`. |
| `app/internal/tui` | The caption row, the `c` key and the background fetch. |

## Testing

- `lyrics`: parsing (several timestamps on a line, metadata, offset, unsorted input), `At` at, before and
  between lines, and name cleaning against a table of real YouTube titles.
- `lrclib`: against an `httptest` server: a direct hit, a 404 falling back to search with the duration
  check, an instrumental, no match, and a 500 that must not be cached.
- `tui`: the caption row follows the position, `c` hides it, and a song with no cache starts one fetch.
- `cli`, `mcp`: words from synced lyrics, the timed text, plain-only lyrics kept and refused for `--synced`,
  a song with none, and the cache written once.

## Out of scope

- Scrolling or full-screen lyrics, other lyrics sources, and transcribing lyrics from the audio.
