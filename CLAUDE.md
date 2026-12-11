# tapedeck

A terminal music player with its own library. It finds songs the way `leaf play` does (yt-dlp, YouTube Music search first), keeps them in `~/Music/tapedeck` with no size limit (moved there from `~/Music/leaf-audio`, its name before), and adds what leaf's library lacks: delete, rename, filter, shuffle, playlists and import from leaf's cache.

## Layout

- `main.go`: calls `internal/cli`.
- `internal/cli`: subcommands and the default directories.
- `internal/library`: the on-disk library (load, find, delete, rename, import, `found.json`) and playlists (`playlist.go`).
- `internal/fetch`: words or links to a saved song through yt-dlp; Spotify song links become a search. `local.go` imports files and folders from disk.
- `internal/player`: ffmpeg decodes to raw PCM and `ebitengine/oto` plays it. Seeking restarts ffmpeg at the new offset.
- `internal/server`: the background playback server: owns the player and the queue (`queue.go`), answers on a Unix socket. `internal/protocol` is its wire format, `internal/client` dials it and starts it when allowed.
- `internal/mcp`: `tapedeck mcp`, the MCP tools over the library and the server.
- `internal/analysis`: one ffmpeg pass per song for its loudness (the leveling gain) and its outline (the seek bar's shape).
- `internal/lyrics`: synced lyrics from LRCLIB, LRC parsing, and cleaning YouTube names before the lookup.
- `internal/tui`: the bubbletea player screen: a 40-column song list (title, then artist and length) beside a stage that centers the song, the visualizer, progress and transport, with the keys on the bottom row; `playlists.go` holds the playlist picker and edits, `wave.go` and `spectrum.go` the visualizers (braille waveform, FFT bars) of what is playing, from the PCM the player keeps.

## Specs

`docs/specs/<topic>.md`, one per subsystem or feature: `server.md` (the playback server, its protocol, its queue and up next, and its clients), `mcp.md` (the MCP tools), `analysis.md` (leveling and the song outline), `lyrics.md` (captions) and `import-files.md` (adding songs from disk). A change to specified behavior updates its spec in the same commit.

## Build and test

```
make test      # go test -race ./...
make install   # tests, then builds ~/bin/tapedeck (BINDIR=... to change)
```

Needs `yt-dlp` and `ffmpeg` on `PATH` (`brew install yt-dlp ffmpeg`). Tests fake yt-dlp and the audio device and never start a real server; one player test runs the real ffmpeg and is skipped without it. Test sockets live under `/tmp` because macOS caps socket paths at 104 bytes.

## Usage

```
tapedeck                          # the player
tapedeck play <n|id|text>         # the player, starting on a song
tapedeck list [text]
tapedeck add <words|link|file|folder>
tapedeck delete <n|id|text> [-y]
tapedeck rename <n|id|text> "Artist - Title"
tapedeck import                   # copy leaf's saved songs in
tapedeck playlist                 # list playlists
tapedeck playlist new|show|play <name>
tapedeck playlist add <name> <n|id|text>
tapedeck playlist remove <name> <position|text>
tapedeck playlist rename <name> <new name>
tapedeck playlist delete <name> [-y]
tapedeck pause|resume|toggle|next|prev|stop
tapedeck status [--json]            # never starts a server; for a status bar
tapedeck volume <30|+10|-10>
tapedeck seek <+15|-15|1:30>
tapedeck enqueue <n|id|text>        # play next, before the queue goes on
tapedeck analyze [--all]            # loudness and outline; the server also does this while stopped
tapedeck server stop|status
tapedeck mcp                        # claude mcp add tapedeck -- tapedeck mcp
```

Music plays in a background server that the first client starts (`tapedeck server`, logging to `~/Library/Logs/tapedeck/server.log`) and that exits after 30 minutes stopped with no client. After `make install`, `tapedeck server stop` so the next start runs the new build.

Quote a playlist name with spaces when more arguments follow it.

Player keys: `enter` play, `space` pause, `←/→` 5s, `H/L` 30s, `+/-` volume, `n/p` next/previous, `s` shuffle, `e` play next, `E` clear up next, `N` leveling, `c` captions, `v` visualizer (waveform, spectrum, off), `T` theme picker (`enter` keeps, `esc` cancels), `/` filter, `esc` clear, `a` add, `r` rename, `d` delete, `i` import, `R` reload, `?` keys (`esc` closes), `q` quit (the music plays on), `Q` stop the music and the server.

Playlists: `tab` picks All songs or a playlist (`n` new, `r` rename, `d` delete in the picker), `o` adds the selected song to a playlist or a new one, and inside a playlist `x` removes a song and `J`/`K` move it.

A song ending plays the next one in the list that was shown when it started (the server keeps that queue), so a playlist plays in its own order. Text that matches more than one song in `delete` or `rename` changes nothing and lists the matches.

## Directories

- Library: `~/Music/tapedeck`, or `TAPEDECK_LIBRARY`.
- leaf's cache, read by `import`: `~/Library/Caches/leaf/audio`, or `LEAF_AUDIO_DIR`.

Both use leaf's layout: `<id>.m4a`, `<id>.json` (`{"id","title","artist","duration"}`, plus `"gain"` here once analyzed) and `found.json`, which maps a request to an ID so a repeat skips yt-dlp. Search words are keyed lower-cased with spacing collapsed, links as written, matching leaf.

Settings are `settings.json` in the library: `{"theme", "volume", "level", "captions"}`: the last theme chosen in the `T` picker, the server's volume, and leveling and captions (both on unless set false). Each writer changes only its own key (`UpdateSettings`). The themes are copied from the skins of deck, a terminal tool with k9s-style themes, into `internal/tui/theme.go`: deck-dark (the default), deck-light, the two color-blind ones, deepspan and terminal, plus synthwave, tape-amber, catppuccin-mocha and tokyo-night.

Beside each song tapedeck may keep `<id>.outline` (512 bytes of loudness over time), `<id>.lrc` (synced lyrics) or `<id>.nolyrics` (looked up, none found). Delete removes them; rename forgets the lyrics.

Playlists are `playlists/<slug>.json` in the library: `{"name", "ids"}`, IDs in play order. Names are unique ignoring case. Deleting a song from the library removes it from every playlist; an ID whose song is gone is skipped when shown.

## Upstream

leaf is https://github.com/DeepanshuMishraa/leaf. The yt-dlp flags, search order, title parsing and Spotify handling mirror its `src/online.rs` (`fetch`, `search`, `parse_printed`, `song_words`). When leaf changes its cache format, `import` is what breaks.
