# Media keys

While its server runs, encore answers the keyboard's play/pause, next and previous keys, headphone and AirPods
buttons, and the Now Playing tile in Control Center and on the lock screen, the way Music or Spotify do.
macOS only so far.

## Behavior

- The server registers with macOS as the Now Playing app when it starts, and shows the current song's title,
  artist, length, position and artwork: the song's cover, or the encore mark when it has none: the bars alone on a
  clear background, light for dark mode and dark for light mode (macOS's `AppleInterfaceStyle`, read at each
  update). `brand/tools/build.py` renders them and copies them into `app/internal/mediakeys` to embed. macOS moves the position along by itself; the server sends it again only when the
  song, playing or paused, its cover (when one arrives) or the position changes (a seek of more than 2
  seconds), checking once a second.
- Keys go through the same requests as the CLI, marked `from: person`, so history and stats treat them as yours:

  | Key or control | Request |
  |---|---|
  | Play | `resume` (plays the queue; with nothing queued the key does nothing) |
  | Pause | `pause` |
  | Play/pause | `toggle` |
  | Next, previous | `next`, `previous` |
  | Dragging Now Playing's position | `seek` to that time |

- From the moment the server starts, and whenever nothing is loaded, Now Playing shows an idle card: "encore",
  "Nothing playing", the mark, paused. So encore holds Now Playing and the play key as soon as its server runs,
  and play starts the library. The card is cleared only when the `media_keys` setting goes off.
- macOS gives the keys to whichever app played most recently: start Music or a browser video after encore and
  the keys go there until encore plays again. When the server isn't running (it exits when idle), nothing claims
  them and macOS opens Music.
- The `media_keys` setting (`,` in the player, `encore config media_keys off`) turns it off and on without a
  restart: the server checks it each second, removes its handlers and clears the tile when it goes off.
- Each key press is logged in the server log as `media key: <request>`.

## Covers

A song added from YouTube has a cover: its video's thumbnail (`https://i.ytimg.com/vi/<id>/hqdefault.jpg`, 480x360
with the video letterboxed in), cut to the middle 270x270 square and kept as `<id>.jpg` beside the song. The
server fetches covers in the background every 2 seconds, one song at a time, the playing song first, whether or
not music plays: each is one small request to YouTube, where the song came from. A thumbnail YouTube doesn't have
is recorded as `<id>.nocover` and not asked for again; any other failure is retried after the server restarts.
Songs imported from files (IDs of `L` and ten hex digits) and other sites have no cover. Deleting a song deletes
both files.

## How

macOS calls the handlers on the main thread's run loop. `main` locks the main goroutine to the main thread in
`init`, and `encore server` runs `Serve` on another goroutine while `mediakeys.Run` runs the run loop until
`Serve` returns. MediaPlayer is reached through `purego`'s Objective-C bridge, so the build stays cgo-free;
everything that touches it runs on the main thread through `CFRunLoopPerformBlock`.

## Code

| Path | What it holds |
|---|---|
| `app/internal/mediakeys/mediakeys.go` | The key to request mapping, `Info`, and the tracker that decides when the display needs updating |
| `app/internal/mediakeys/keys_darwin.go` | `Run` for macOS: MediaPlayer's command center and Now Playing info with artwork, on the main run loop |
| `app/internal/cover/cover.go` | Which songs have covers, fetching a thumbnail and cutting it square |
| `app/internal/server/server.go` | `fetchCovers`: the background loop |
| `app/internal/library/sidecar.go` | `CoverPath`, `CoverLookedUp`, `SaveCover` |
| `app/internal/mediakeys/keys_other.go` | `Run` elsewhere: waits for the server to stop |
| `app/internal/cli/server.go` | Starts `Serve` beside `mediakeys.Run` |
| `app/cmd/encore/main.go` | Locks the main goroutine to the main thread |

## Testing

- `mediakeys`: each key asks for its request as the person, a seek carries its time; the display updates when a
  song starts, when its cover arrives, on a seek, on pause and on a new song, not while a song plays on as expected or stays paused;
  a server with nothing loaded shows the idle card at once, and again when the music stops.
- `cover`: YouTube IDs have covers and local file IDs don't; a letterboxed thumbnail becomes its middle square
  without the bars; a missing one is `ErrNone`.
- `server`: covers are fetched for YouTube songs only, the playing song first, each once; a missing cover is
  recorded, a failed fetch isn't.
- The MediaPlayer calls are checked by hand: start the server, press the keys, watch the Now Playing tile and the
  server log.
