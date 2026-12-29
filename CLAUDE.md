# encore

Turn your agents into your DJ: a music player that agents such as Claude Code drive through MCP while they work, with a terminal player for the person and its own library. It finds songs the way `leaf play` does (yt-dlp, YouTube Music search first), keeps them in `~/.encore/library` with no size limit (moved there from `~/Music/encore`, `~/Music/tapedeck` or `~/Music/leaf-audio`, where earlier versions kept it, the first time encore runs with no server running), and adds what leaf's library lacks: delete, rename, filter, shuffle, playlists and import from leaf's cache.

`REVIEW.md` is the review contract. Read it before starting a change.

## Layout

The Go module is `app/` (`go.mod` is there; the module is still named `encore`, so imports read `encore/internal/...`). Run `go` commands from `app/`, or use `make` from the root.

- `app/cmd/encore`: the `encore` command; `main` locks itself to the main thread and calls `app/internal/cli`.
- `app/internal/cli`: subcommands and the default directories.
- `app/internal/library`: the on-disk library (load, find, delete, rename, import, `found.json`) and playlists (`playlist.go`).
- `app/internal/fetch`: words or links to a saved song through yt-dlp; Spotify song links become a search. `local.go` imports files and folders from disk; `similar.go` finds songs like one in its YouTube Music radio.
- `app/internal/player`: ffmpeg decodes to raw PCM and `ebitengine/oto` plays it. Seeking restarts ffmpeg at the new offset.
- `app/internal/server`: the background playback server: owns the player and the queue (`queue.go`), answers on a Unix socket. `app/internal/protocol` is its wire format, `app/internal/client` dials it and starts it when allowed.
- `app/internal/mcp`: `encore mcp`, the MCP tools over the library and the server.
- `app/internal/analysis`: one ffmpeg pass per song for its loudness (the leveling gain) and its outline (the seek bar's shape).
- `app/internal/lyrics`: synced lyrics from LRCLIB, LRC parsing, and cleaning YouTube names before the lookup.
- `app/internal/enrich`: genres, moods, year and the instrumental flag from MusicBrainz, Last.fm and LRCLIB. Off in the background until the person turns it on.
- `app/internal/tui`: the bubbletea player screen: a 40-column song list (title, then artist and length) beside a stage that centers the song, the visualizer, progress and transport, with the keys on the bottom row; `playlists.go` holds the playlist picker and edits, `wave.go` and `spectrum.go` the visualizers (braille waveform, FFT bars) of what is playing, from the PCM the player keeps.

## Specs

`docs/specs/<topic>.md`, one per subsystem or feature: `server.md` (the playback server, its protocol, its play queue, and its clients), `mcp.md` (the MCP tools), `analysis.md` (leveling and the song outline), `lyrics.md` (captions), `import-files.md` (adding songs from disk), `song-metadata.md` (what agents pick by: features, history, tags, filters), `settings.md` (the settings modal and `encore config`), `media-keys.md` (the keyboard's media keys and Now Playing, macOS) and `agent-log.md` (who connected and what they did), `browse.md` (the `tab` browser and views as queue sources), `similar.md` (`S`, `encore similar` and `similar_songs`: songs like one, from YouTube Music's radio), `shelves.md` (All songs grouped by style). A change to specified behavior updates its spec in the same commit.

## Build and test

```
make test      # go test -race ./...
make install   # tests, then builds ~/bin/encore (BINDIR=... to change)
make check     # vet (also for Windows), tests, and a build of every platform
make screenshots  # redraws docs/screenshots (README images) from a demo library, via app/internal/tui/screenshots_test.go
make dist      # scripts/dist.sh: darwin, linux, windows on amd64 and arm64 into dist/, with checksums
```

Releases: there is no CI (GitHub-hosted runners are disabled for this repository by its enterprise). `make check` is the pre-release gate: vet here and for Windows, the tests, and a build of every platform. `make release VERSION=vX.Y.Z`, after tagging and pushing the tag, tests, runs `scripts/dist.sh`, publishes with `gh release create`, then `scripts/bump-formula.sh` points `HomebrewFormula/encore.rb` (the Homebrew formula; the repo doubles as its tap) at the tag and commits and pushes that. The formula builds from source over SSH because Homebrew can't use a token for a private repo. Every target builds with `CGO_ENABLED=0` (the audio library loads the system's at run time); Windows-only code lives in `*_windows.go` beside a `!windows` file (`app/internal/library/lock_*.go`, `app/internal/client/detach_*.go`). The tag is stamped into `encore version` with `-X encore/internal/cli.version`.

Needs `yt-dlp` and `ffmpeg` on `PATH` (`brew install yt-dlp ffmpeg`). Tests fake yt-dlp and the audio device and never start a real server; one player test runs the real ffmpeg and is skipped without it. Test sockets live under `/tmp` because macOS caps socket paths at 104 bytes.

## Usage

```
encore                          # the player
encore play <n|id|text>         # the player, starting on a song
encore list [text]
encore add <words|link|file|folder>
encore delete <n|id|text> [-y]
encore rename <n|id|text> "Artist - Title"
encore import                   # copy leaf's saved songs in
encore playlist                 # list playlists
encore playlist new|show|play <name>
encore playlist add <name> <n|id|text>
encore playlist remove <name> <position|text>
encore playlist rename <name> <new name>
encore playlist delete <name> [-y]
encore pause|resume|toggle|next|prev|stop
encore status [--json]            # never starts a server; for a status bar
encore volume <30|+10|-10>
encore mute [on|off]
encore loop [on|off]              # repeat the playing song
encore seek <+15|-15|1:30>
encore enqueue <n|id|text>        # add to the end of the play queue
encore analyze [--all]            # loudness, outline, tempo, energy, key; the server also does this while stopped
encore list --tag focus --instrumental --bpm 70-110 --long
encore tag <n|id|text> +focus -party
encore like|dislike [--off] <n|id|text>
encore describe <n|id|text> "..."
encore shelf <n|id|text> "Modern rock"   # its group in All songs; "" lets encore guess
encore lyrics <n|id|text> [--synced] [--refresh]
encore enrich [--all|--on|--off]    # genres and moods from MusicBrainz/Last.fm; background off until --on
encore similar <n|id|text>        # songs like it from YouTube Music's radio, with how to add each
encore config [name [value]]
encore server stop|status
encore mcp                        # claude mcp add encore -- encore mcp
```

Music plays in a background server that the first client starts (`encore server`, logging to `~/Library/Logs/encore/server.log`) and that exits after 30 minutes stopped with no client. After `make install`, `encore server stop` so the next start runs the new build.

Quote a playlist name with spaces when more arguments follow it.

Player keys: `enter` play, `space` pause, `←/→` 5s, `H/L` 30s, `+/-` volume, `M` mute, `n/p` next/previous, `s` shuffle, `.` loop the playing song, `P` play the list shown, `e` add to queue, `E` clear queue, `u` queue (`S` there: songs like the highlighted or playing song), `S` songs like the selected one (a checklist: `space` ticks, `a` ticks all, `enter` downloads to the end of the queue, `esc` cancels), `A` agents, `N` leveling, `c` captions, `f` like, `F` dislike, `t` tags, `m` song info (`w` there: the playing song and back), `w` go to the playing song, `b` song list (hidden, the song keys act on the playing song), `,` settings, `v` visualizer (waveform, spectrum, off), `T` theme picker (`enter` keeps, `esc` cancels), `/` filter, `esc` clear, `a` add, `r` rename, `d` delete, `i` import, `R` reload, `?` keys (`esc` closes), `q` quit (the music plays on), `Q` stop the music and the server.

Shelves (`docs/specs/shelves.md`): once a song has one, All songs shows headings; `enter` opens or folds one, `z` folds the selected song's, `Z` folds or opens all, `O` puts the song on one, `P` on a heading plays that shelf.

Browsing and playlists: `tab` opens the browser (All songs, Liked, Recently added, Most played; Shelves, Artists, Genres, Tags and Decades, each opening a list of groups; then playlists, with `n` new, `r` rename, `d` delete), `o` adds the selected song to a playlist or a new one, and inside a playlist `x` removes a song and `J`/`K` move it.

The play queue is explicit: it starts empty, `enter` plays a song now (after the current one, keeping what was coming), `e` adds to the end, `P` plays the whole list as shown as the queue, and the music stops when the queue runs out. The server keeps it in `queue.json`, so it survives restarts. Text that matches more than one song in `delete` or `rename` changes nothing and lists the matches.

## Directories

- Library: `~/.encore/library`, or `ENCORE_LIBRARY`.
- leaf's cache, read by `import`: `~/Library/Caches/leaf/audio`, or `LEAF_AUDIO_DIR`.

Both use leaf's layout: `<id>.m4a`, `<id>.json` (`{"id","title","artist","duration"}`, plus `"gain"` here once analyzed) and `found.json`, which maps a request to an ID so a repeat skips yt-dlp. Search words are keyed lower-cased with spacing collapsed, links as written, matching leaf.

Settings are `settings.json` in the library (mode 0600): theme, volume, visualizer, level, captions, enrich (off unless true), contact, lastfm_key, idle_minutes, open_shelves (set by folding in the list). `,` in the player and `encore config` change them. Each writer changes only its own key (`UpdateSettings`). The themes live in `app/internal/tui/theme.go`: encore (the default) and encore-light in the brand's Stage palette, the ones copied from the skins of deck, a terminal tool with k9s-style themes (deck-dark, deck-light, the two color-blind ones, deepspan and terminal), plus synthwave, tape-amber, catppuccin-mocha and tokyo-night.

Listens go to `history.jsonl` and `stats.json` in the library (server-written); agent sessions and tool calls to `agents.jsonl` (written by `encore mcp`). Beside each song encore may keep `<id>.outline` (512 bytes of loudness over time), `<id>.lrc` (synced lyrics), `<id>.txt` (lyrics without timings) or `<id>.nolyrics` (looked up, none found), and `<id>.radio` (the songs like it, used for a week). Delete removes them; rename forgets the lyrics and the radio.

Playlists are `playlists/<slug>.json` in the library: `{"name", "ids"}`, IDs in play order. Names are unique ignoring case. Deleting a song from the library removes it from every playlist; an ID whose song is gone is skipped when shown.

## Upstream

leaf is https://github.com/DeepanshuMishraa/leaf. The yt-dlp flags, search order, title parsing and Spotify handling mirror its `src/online.rs` (`fetch`, `search`, `parse_printed`, `song_words`), except that a video with no artist or track in its metadata is named by `splitName` (`docs/specs/similar.md`). When leaf changes its cache format, `import` is what breaks.
