# Media keys

While its server runs, encore answers the keyboard's play/pause, next and previous keys, headphone and AirPods
buttons, and the Now Playing tile in Control Center and on the lock screen, the way Music or Spotify do.
macOS only so far.

## Behavior

- The server registers with macOS as the Now Playing app when it starts, and shows the current song's title,
  artist, length and position. macOS moves the position along by itself; the server sends it again only when the
  song, playing or paused, or the position changes (a seek of more than 2 seconds), checking once a second.
- Keys go through the same requests as the CLI, marked `from: person`, so history and stats treat them as yours:

  | Key or control | Request |
  |---|---|
  | Play | `resume` (starts the library from the top when nothing is queued) |
  | Pause | `pause` |
  | Play/pause | `toggle` |
  | Next, previous | `next`, `previous` |
  | Dragging Now Playing's position | `seek` to that time |

- When the music stops, the Now Playing tile is cleared.
- macOS gives the keys to whichever app played most recently: start Music or a browser video after encore and
  the keys go there until encore plays again. When the server isn't running (it exits when idle), nothing claims
  them and macOS opens Music.
- The `media_keys` setting (`,` in the player, `encore config media_keys off`) turns it off and on without a
  restart: the server checks it each second, removes its handlers and clears the tile when it goes off.
- Each key press is logged in the server log as `media key: <request>`.

## How

macOS calls the handlers on the main thread's run loop. `main` locks the main goroutine to the main thread in
`init`, and `encore server` runs `Serve` on another goroutine while `mediakeys.Run` runs the run loop until
`Serve` returns. MediaPlayer is reached through `purego`'s Objective-C bridge, so the build stays cgo-free;
everything that touches it runs on the main thread through `CFRunLoopPerformBlock`.

## Code

| Path | What it holds |
|---|---|
| `internal/mediakeys/mediakeys.go` | The key to request mapping, `Info`, and the tracker that decides when the display needs updating |
| `internal/mediakeys/keys_darwin.go` | `Run` for macOS: MediaPlayer's command center and Now Playing info, on the main run loop |
| `internal/mediakeys/keys_other.go` | `Run` elsewhere: waits for the server to stop |
| `internal/cli/server.go` | Starts `Serve` beside `mediakeys.Run` |
| `main.go` | Locks the main goroutine to the main thread |

## Testing

- `mediakeys`: each key asks for its request as the person, a seek carries its time; the display updates when a
  song starts, on a seek, on pause and on a new song, not while a song plays on as expected or stays paused, and
  clears once when the music stops.
- The MediaPlayer calls are checked by hand: start the server, press the keys, watch the Now Playing tile and the
  server log.
