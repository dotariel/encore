# Similar songs

`S` on a song finds songs like it that the library lacks and offers them as a checklist to download. Agents get
the same list from the `similar_songs` MCP tool, and the CLI from `encore similar <n|id|text>`.

## Where the songs come from

The songs are the radio YouTube Music builds from one song. One `yt-dlp` run lists it without opening each video:
`yt-dlp --flat-playlist -I 1:51 "https://www.youtube.com/watch?v=<id>&list=RDAMVM<id>"`, which gives each video's
ID, title and uploader. 51 is the song itself and the 50 songs a lookup returns at most.

- A song whose ID is a YouTube ID starts the radio from its own video.
- Any other song (imported from disk, whose ID is `L` and ten hex digits, or downloaded from another site), and a
  song whose radio `yt-dlp` can't list, such as one taken down, is searched for first: the first song YouTube Music
  finds for its artist and title, cleaned by `lyrics.Clean`, starts the radio, and that video is left out of it.

A lookup runs `yt-dlp` at most three times, one after another, and gives up after 45 seconds in all. It runs only
when asked (`S`, the tool, the command).

What is sent: the video ID to YouTube, or the artist and title for a song searched by name.

### The saved radio

The answer is saved beside the song as `<id>.radio`, the lines `yt-dlp` printed. A lookup within 7 days of the save
reads that file and sends nothing, whatever its limit. A radio with no songs in it is not saved, nor one
whose song was deleted or renamed before YouTube answered. Delete removes the
file, and so does rename, because a song searched by name may find another video under its corrected name.

## The list

Songs keep YouTube's order. 20 are returned unless the tool's `limit` asks for another number, up to 50.

A video's name is read from its title and uploader: `Artist - Title` in the title gives both, `Title - Uploader`
gives the uploader as the artist, and any other title belongs to the uploader. A title whose second part names a
version is one title: `Live at`, `from`, `in` or `on` something, anything that ends in `Remix`, `Mix`, `Edit` or
`Version`, or a label such as `Remastered`, `2011 Remaster`, `Acoustic` or `Instrumental` by itself. In a title of
three parts the first is the artist. The uploader of a ` - Topic` channel, YouTube's own page for an artist, is always
the artist, without that suffix.

A video is left out when it is the seed song (same ID, or same artist and title ignoring case, spacing and the
YouTube noise `lyrics.Clean` removes), when it repeats an earlier one by that comparison, or when YouTube gives it
no title.

A song is **in the library** when a song there has the same ID, or the same artist and title by that comparison. It
is marked, carries the library song's ID, and is never downloaded again. The marks are made on every lookup, also
from a saved radio.

A song the library lacks may carry a short reason: `more by <artist>` for the seed's artist, else `artist in library` when the library
holds a song by its artist, else none.

## Downloading

A song's fetch input is its video link, `https://www.youtube.com/watch?v=<id>`, downloaded the way `a` and
`encore add` download any link. A video that names no artist or track in its metadata is saved, by `S`, `a`,
`encore add` and `add_song`, under the name read by the rule in [The list](#the-list).

## The player

- `S` in the song list (any view, playlist or filter) uses the highlighted song, or the playing one
  while the list is [hidden](server.md#tui). In the queue box (`u`) it uses
  the highlighted coming song; `k` above the first coming song highlights the playing song, and with nothing
  coming the playing song is the one. `S` with no song does nothing.
- The lookup runs off the screen's update loop. The status line reads `Finding songs like <song>…` until it
  answers.
- The answer opens the checklist when the song list or the queue box is showing. When another box or prompt
  opened meanwhile, the status line says the songs are ready and to press `S` again, and nothing opens.
- The checklist, titled `Songs like <song>`, lists each candidate with its reason, if any: `[ ]` unticked, `[x]` ticked,
  `[·]` in the library (never tickable). `j`/`k` move, `space` ticks or unticks, `a` ticks every song not in the
  library, `enter` downloads the ticked songs and closes, `esc` closes without downloading. When every candidate
  is in the library the checklist says so.
- `enter` with nothing ticked closes without fetching. Otherwise the ticked songs download one after another
  through `a`'s path, in the checklist's order: each goes to the end of the queue as it lands, and the status line
  names it. A song that fails shows `Couldn't add <Artist - Title>: <error>` and the rest go on.

## Errors

| Case | What it says |
|---|---|
| `yt-dlp` is not installed | `yt-dlp not installed: brew install yt-dlp` |
| `yt-dlp` fails on the search, or on the radio of the video the search found | `yt-dlp: <its last error line>: nothing found` |
| The search finds no song | `YouTube doesn't know <song>: nothing found` |
| The radio holds no song but the seed | `YouTube has no songs like <song>` |
| No answer in 45 seconds | `YouTube did not answer in 45s` |

The player shows it in the status line as `Couldn't find songs like <song>: <error>`, `encore similar` prints it on
stderr and exits 1, and `similar_songs` returns it as a tool error. Nothing is queued, downloaded or saved.

## Code

| Path | What it holds |
|---|---|
| `app/internal/fetch/similar.go` | `Finder`, `NewFinder`, `Candidate`: the lookup, names, marks and reasons |
| `app/internal/library/sidecar.go` | `Radio`, `SaveRadio` |
| `app/internal/tui/similar.go` | `S`, the checklist's keys and drawing |
| `app/internal/tui/queue.go` | The playing song's row in the queue box |
| `app/internal/mcp/server.go` | `similar_songs` |
| `app/internal/cli/similar.go` | `encore similar` and `newSimilar` |

## Testing

- `fetch`, with a fake `yt-dlp`: the order, names, reasons and library marks; the seed, repeats and untitled videos
  left out; the `yt-dlp` arguments; the default and largest number of songs; one request for two lookups within the
  week with library marks made on both, and another after it; nothing saved for a song deleted or renamed meanwhile;
  the search for a song without a video or with one taken down; each error but the timeout, with nothing saved; a
  canceled lookup.
- `library`: rename and delete remove the saved radio.
- `tui`: `S` shows the finding status and opens the checklist; `space`, `a` and `enter` download the ticked songs
  in order and queue them; `esc` and an empty `enter` fetch nothing; songs in the library can't be ticked; a
  failed lookup alerts; in the queue box `S` uses the playing song or the highlighted coming song.
- `mcp`: `similar_songs` returns the songs in order with `in_library` and `fetch`; a lookup error is a tool error.
- `cli`: `encore similar` prints the songs with how to add each; an error goes to stderr with exit 1.
