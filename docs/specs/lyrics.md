# Lyrics

Lyrics come from [LRCLIB](https://lrclib.net), a free database that needs no key, and are cached beside the
song.

## Fetching

In the background while captions are on, by the enrich pass if turned on, or when someone asks.

**What is sent:** artist, title and duration, with the User-Agent `encore` and nothing about the person.

Names are cleaned first, because YouTube titles carry noise LRCLIB does not ("Official Video", "feat.", extra
artists, `- Topic`). A search result is accepted only when its duration is close to the song's.

## Cache

Plain lyrics are kept when LRCLIB has no timed ones: captions can't use them, but printing can. "No lyrics" is
remembered so it is not asked again, but a network or server error writes nothing, so the next play retries.
Rename drops the cache, since a corrected title is the usual reason nothing was found.

## Out of scope

- Scrolling or full-screen lyrics, other sources, and transcribing from audio.
