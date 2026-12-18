# Similar songs

`S` on a song finds songs like it that the library lacks, ranks them by what the library knows about the
song, and offers them as a checklist to download. Agents get the same list from the `similar_songs` MCP tool, and
the CLI from `encore similar <n|id|text>`.

## Where the songs come from

A lookup makes three requests, one after another:

1. **MusicBrainz** artist search on the seed song's artist, cleaned of YouTube noise as the enrich pass cleans it
   ([song-metadata.md](song-metadata.md)). The best match must score at least 95, the bar enrich uses for an
   artist found by name. It uses the enrich pass's client code: a second between the finder's own MusicBrainz
   requests, one retry when MusicBrainz is busy, and the User-Agent `encore/<version>` with the contact setting in
   parentheses when set. Each process (player, `encore similar`, `encore mcp`, the server's enrich pass) keeps its
   own gap; they do not share one.
2. **ListenBrainz** radio for that artist:
   `GET /1/lb-radio/artist/<mbid>?mode=easy&max_similar_artists=8&max_recordings_per_artist=3&pop_begin=0&pop_end=100`.
   It answers with recordings by the seed artist and by up to 8 similar artists, at most 3 each.
3. **ListenBrainz** metadata for every recording the radio named, in one call:
   `GET /1/metadata/recording/?recording_mbids=<a,b,...>&inc=artist release tag`. It gives each recording's
   title, artist, release year, its streaming and download links (`url_rels`), and its genres and tags
   (the recording's, its release group's and its artist's).

What is sent: the seed's artist name to MusicBrainz, and MusicBrainz IDs to ListenBrainz. Nothing about the person.
The lookup runs only when asked (`S`, the tool, the command), so the enrich setting, which governs the background
pass, does not gate it. Base URLs come from `enrich.Options`; tests point them at `httptest` servers.

A candidate is left out when it is the seed song itself (same artist and title, ignoring case, spacing and the
YouTube noise `lyrics.Clean` removes) or repeats a candidate kept before it; of two such recordings, the one with more ListenBrainz listens is
kept. At most 20 are returned (`limit` for
the tool, up to 50).

## Ranking

Each candidate gets a score from three parts, each from 0 to 1, weighted 3, 2 and 1:

- **Genres and moods (×3):** the share of the seed's genres and moods that the candidate's tags also carry.
  The candidate's tags go through the enrich pass's split (lowercased, noise dropped).
- **Sound (×2):** for a candidate whose artist has analyzed songs in the library besides the seed, how close those songs
  sound to the seed, averaged over them. Per song: tempo (1 at the same BPM, 0 at 40 BPM apart), energy and
  brightness (1 minus the difference), mode (1 when both major or both minor) and the instrumental flag (1 when
  they agree), averaging the parts both songs have. A candidate whose artist has no analyzed songs scores 0 here.
- **Year (×1):** 1 at the seed's release year, falling to 0 at 20 years apart. 0 when either year is unknown.

Higher scores come first; ListenBrainz's listen count breaks ties, then the name. Nothing is reordered after a
download.

Each candidate carries a short reason, its parts joined by `; `:

- `shares <tag>, <tag>`: the first two shared genres or moods, in the seed's order.
- `artist in library` when the library holds other songs by the candidate's artist, with `, sounds close` when the
  sound part is 0.75 or more.
- `same era (<year>)` when the years are at most 3 apart.
- With none of these: `more by <artist>` for the seed's artist, else `similar artist to <seed artist>`.

## Downloading

A candidate's fetch input is its Bandcamp track page when its `url_rels` list one (type `free streaming` or
`purchase for download`, on a `bandcamp.com` host), else the words `Artist - Title`, which go through the same
search as `a` and `encore add`. No Bandcamp address is guessed.

A candidate is **in the library** when a song there has the same artist and title by the comparison above. It is
marked, carries the library song's ID, and is never downloaded again.

## The player

- `S` in the song list (any view, playlist or filter) uses the highlighted song. In the queue box (`u`) it uses
  the highlighted coming song; `k` above the first coming song highlights the playing song, and with nothing
  coming the playing song is the one. `S` with no song does nothing.
- The lookup runs off the screen's update loop. The status line reads `Finding songs like <song>…` until it
  answers.
- The answer opens the checklist when the song list or the queue box is showing. When another box or prompt
  opened meanwhile, the status line says the songs are ready and to press `S` again, and nothing opens.
- The checklist, titled `Songs like <song>`, lists each candidate with its reason: `[ ]` unticked, `[x]` ticked,
  `[·]` in the library (never tickable). `j`/`k` move, `space` ticks or unticks, `a` ticks every song not in the
  library, `enter` downloads the ticked songs and closes, `esc` closes without downloading. When every candidate
  is in the library the checklist says so.
- `enter` with nothing ticked closes without fetching. Otherwise the ticked songs download one after another
  through `a`'s path, in the checklist's order: each goes to the end of the queue as it lands, and the status line
  names it. A song that fails shows `Couldn't add <input>: <error>` and the rest go on.

## Errors

| Case | Player | `encore similar` | `similar_songs` |
|---|---|---|---|
| The seed has no artist | status line: `Couldn't find songs like <song>: <song> has no artist to look up` | that text on stderr, exit 1 | tool error, same text |
| MusicBrainz knows no such artist (or none scores 95) | `MusicBrainz doesn't know the artist "<artist>"` | same | same |
| ListenBrainz has nothing (empty radio, or only the seed) | `ListenBrainz has no songs like <song>` | same | same |
| A service answers non-200 or does not answer in 15 seconds | `<service> answered <code>` or the network error | same | same |
| An answer that is not the expected JSON | `reading <host>: <error>` | same | same |

Nothing is queued or downloaded on any of these.

## Code

| Path | What it holds |
|---|---|
| `app/internal/enrich/similar.go` | `Finder`, `NewFinder`, `Candidate`: the lookup, ranking, reasons and fetch input |
| `app/internal/enrich/listenbrainz.go` | The ListenBrainz radio and metadata requests |
| `app/internal/enrich/musicbrainz.go` | `findArtist`, shared with the enrich pass |
| `app/internal/tui/similar.go` | `S`, the checklist's keys and drawing |
| `app/internal/tui/queue.go` | The playing song's row in the queue box |
| `app/internal/mcp/server.go` | `similar_songs` |
| `app/internal/cli/similar.go` | `encore similar` and `newSimilar` |

## Testing

- `enrich`: MusicBrainz and ListenBrainz against `httptest` servers: ranking by shared genres, library sound and
  year with the listen count as tiebreak, and each reason; the seed and repeats left out; library songs marked;
  a Bandcamp link preferred over words; an unknown artist, an empty radio, a ListenBrainz 500 and a malformed
  answer each an error.
- `tui`: `S` shows the finding status and opens the checklist; `space`, `a` and `enter` download the ticked songs
  in order and queue them; `esc` and an empty `enter` fetch nothing; songs in the library can't be ticked; a
  failed lookup alerts; in the queue box `S` uses the playing song or the highlighted coming song.
- `mcp`: `similar_songs` returns the ranked songs with `in_library` and `fetch`; a lookup error is a tool error.
- `cli`: `encore similar` prints the ranked songs with how to add each; an error goes to stderr with exit 1.
