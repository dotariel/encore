# tapedeck

A terminal music player with its own library. It finds songs the way `leaf play` does (yt-dlp, YouTube Music search first), keeps them in `~/Music/tapedeck` with no size limit (moved there from `~/Music/leaf-audio`, its name before), and adds what leaf's library lacks: delete, rename, filter, shuffle, playlists and import from leaf's cache.

## Layout

- `main.go`: calls `internal/cli`.
- `internal/cli`: subcommands and the default directories.
- `internal/library`: the on-disk library (load, find, delete, rename, import, `found.json`) and playlists (`playlist.go`).
- `internal/fetch`: words or links to a saved song through yt-dlp; Spotify song links become a search.
- `internal/player`: ffmpeg decodes to raw PCM and `ebitengine/oto` plays it. Seeking restarts ffmpeg at the new offset.
- `internal/tui`: the bubbletea player screen: a 40-column song list (title, then artist and length) beside a stage that centers the song, the visualizer, progress and transport, with the keys on the bottom row; `playlists.go` holds the playlist picker and edits, `wave.go` and `spectrum.go` the visualizers (braille waveform, FFT bars) of what is playing, from the PCM the player keeps.

## Specs

`docs/specs/<topic>.md`, one per subsystem or feature. A change to specified behavior updates its spec in the same commit. Designs not built yet: `server.md` (the playback server, first) and `mcp.md` (the MCP server on top of it).

## Build and test

```
make test      # go test -race ./...
make install   # tests, then builds ~/bin/tapedeck (BINDIR=... to change)
```

Needs `yt-dlp` and `ffmpeg` on `PATH` (`brew install yt-dlp ffmpeg`). Tests fake yt-dlp and the audio device; one player test runs the real ffmpeg and is skipped without it.

## Usage

```
tapedeck                          # the player
tapedeck play <n|id|text>         # the player, starting on a song
tapedeck list [text]
tapedeck add <words|link>
tapedeck delete <n|id|text> [-y]
tapedeck rename <n|id|text> "Artist - Title"
tapedeck import                   # copy leaf's saved songs in
tapedeck playlist                 # list playlists
tapedeck playlist new|show|play <name>
tapedeck playlist add <name> <n|id|text>
tapedeck playlist remove <name> <position|text>
tapedeck playlist rename <name> <new name>
tapedeck playlist delete <name> [-y]
```

Quote a playlist name with spaces when more arguments follow it.

Player keys: `enter` play, `space` pause, `←/→` 5s, `H/L` 30s, `+/-` volume, `n/p` next/previous, `s` shuffle, `v` visualizer (waveform, spectrum, off), `T` theme picker (`enter` keeps, `esc` cancels), `/` filter, `esc` clear, `a` add, `r` rename, `d` delete, `i` import, `R` reload, `?` keys (`esc` closes), `q` quit.

Playlists: `tab` picks All songs or a playlist (`n` new, `r` rename, `d` delete in the picker), `o` adds the selected song to a playlist or a new one, and inside a playlist `x` removes a song and `J`/`K` move it.

A song ending plays the next one in the shown list, so a playlist plays in its own order. Text that matches more than one song in `delete` or `rename` changes nothing and lists the matches.

## Directories

- Library: `~/Music/tapedeck`, or `TAPEDECK_LIBRARY`.
- leaf's cache, read by `import`: `~/Library/Caches/leaf/audio`, or `LEAF_AUDIO_DIR`.

Both use leaf's layout: `<id>.m4a`, `<id>.json` (`{"id","title","artist","duration"}`) and `found.json`, which maps a request to an ID so a repeat skips yt-dlp. Search words are keyed lower-cased with spacing collapsed, links as written, matching leaf.

Settings are `settings.json` in the library: `{"theme"}`, the last theme chosen in the `T` picker. The themes are copied from the skins of deck, a terminal tool with k9s-style themes, into `internal/tui/theme.go`: deck-dark (the default), deck-light, the two color-blind ones, deepspan and terminal, plus synthwave, tape-amber, catppuccin-mocha and tokyo-night.

Playlists are `playlists/<slug>.json` in the library: `{"name", "ids"}`, IDs in play order. Names are unique ignoring case. Deleting a song from the library removes it from every playlist; an ID whose song is gone is skipped when shown.

## Upstream

leaf is https://github.com/DeepanshuMishraa/leaf. The yt-dlp flags, search order, title parsing and Spotify handling mirror its `src/online.rs` (`fetch`, `search`, `parse_printed`, `song_words`). When leaf changes its cache format, `import` is what breaks.
