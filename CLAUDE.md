# leaf-audio

A terminal music player with its own library. It finds songs the way `leaf play` does (yt-dlp, YouTube Music search first), keeps them in `~/Music/leaf-audio` with no size limit, and adds what leaf's library lacks: delete, rename, filter, shuffle and import from leaf's cache.

## Layout

- `main.go`: calls `internal/cli`.
- `internal/cli`: subcommands and the default directories.
- `internal/library`: the on-disk library (load, find, delete, rename, import, `found.json`).
- `internal/fetch`: words or links to a saved song through yt-dlp; Spotify song links become a search.
- `internal/player`: ffmpeg decodes to raw PCM and `ebitengine/oto` plays it. Seeking restarts ffmpeg at the new offset.
- `internal/tui`: the bubbletea player screen.

## Build and test

```
go test -race ./...
go build -o ~/bin/leaf-audio .
```

Needs `yt-dlp` and `ffmpeg` on `PATH` (`brew install yt-dlp ffmpeg`). Tests fake yt-dlp and the audio device; one player test runs the real ffmpeg and is skipped without it.

## Usage

```
leaf-audio                          # the player
leaf-audio play <n|id|text>         # the player, starting on a song
leaf-audio list [text]
leaf-audio add <words|link>
leaf-audio delete <n|id|text> [-y]
leaf-audio rename <n|id|text> "Artist - Title"
leaf-audio import                   # copy leaf's saved songs in
```

Player keys: `enter` play, `space` pause, `←/→` 5s, `H/L` 30s, `+/-` volume, `n/p` next/previous, `s` shuffle, `/` filter, `esc` clear, `a` add, `r` rename, `d` delete, `i` import, `R` reload, `?` keys, `q` quit.

A song ending plays the next one in the shown list. Text that matches more than one song in `delete` or `rename` changes nothing and lists the matches.

## Directories

- Library: `~/Music/leaf-audio`, or `LEAF_AUDIO_LIBRARY`.
- leaf's cache, read by `import`: `~/Library/Caches/leaf/audio`, or `LEAF_AUDIO_DIR`.

Both use leaf's layout: `<id>.m4a`, `<id>.json` (`{"id","title","artist","duration"}`) and `found.json`, which maps a request to an ID so a repeat skips yt-dlp. Search words are keyed lower-cased with spacing collapsed, links as written, matching leaf.

## Upstream

leaf is https://github.com/DeepanshuMishraa/leaf. The yt-dlp flags, search order, title parsing and Spotify handling mirror its `src/online.rs` (`fetch`, `search`, `parse_printed`, `song_words`). When leaf changes its cache format, `import` is what breaks.
