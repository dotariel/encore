# Media keys

While its server runs, encore answers the media keys, headphone buttons and Now Playing, the way Music or
Spotify do. macOS only so far.

## Behavior

- Key presses count as the person's in history and stats.
- From the moment the server starts, an idle card holds Now Playing even with nothing loaded, so the play key
  starts the library.
- macOS gives the keys to whichever app played most recently. When the server isn't running, nothing claims
  them and macOS opens Music.
- macOS advances the position itself, so it is sent again only when something actually changes.

## Covers

**What is sent:** one small thumbnail request to YouTube per song, where the song came from. Covers are fetched
whether or not music plays. A thumbnail YouTube doesn't have is remembered and not asked for again. Imported
files and other sites have no cover.

## How

macOS calls the handlers on the main thread's run loop, so `main` locks its goroutine to that thread and the
server runs on another. MediaPlayer is reached through `purego`, so the build stays cgo-free.

The MediaPlayer calls have no automated test: check them by hand against the Now Playing tile and server log.
