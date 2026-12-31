# encore

Turn your agents into your DJ: a music player that agents such as Claude Code drive through MCP while they work, with a terminal player for the person and its own library. It finds songs with yt-dlp (YouTube Music search first), keeps them in `~/.encore/library` with no size limit (moved there from `~/Music/encore` or `~/Music/tapedeck`, where earlier versions kept it, the first time encore runs with no server running), with delete, rename, filter, shuffle and playlists.

`REVIEW.md` is the review contract. Read it before starting a change.

## Layout

The Go module is `app/` (`go.mod` is there; the module is still named `encore`, so imports read `encore/internal/...`). Run `go` commands from `app/`, or use `make` from the root.

- `main` locks itself to the main thread before calling into the CLI.
- ffmpeg decodes to raw PCM and `ebitengine/oto` plays it. Seeking restarts ffmpeg at the new offset.
- Enrich (online genres and moods) is off in the background until the person turns it on.

`docs/specs/` has one spec per subsystem or feature. A change to specified behavior updates its spec in the same commit.

## Build and test

```
make test      # go test -race ./...
make install   # tests, then builds ~/bin/encore (BINDIR=... to change)
make check     # vet (also for Windows), tests, and a build of every platform
make screenshots  # redraws docs/screenshots (README images) from a demo library, via app/internal/tui/screenshots_test.go
make dist      # scripts/dist.sh: darwin, linux, windows on amd64 and arm64 into dist/, with checksums
```

Releases: pushing a `vX.Y.Z` tag runs `.github/workflows/release.yml`, which runs `make check` (vet here and for Windows, the tests, and a build of every platform), runs `scripts/dist.sh`, publishes with `gh release create`, then `scripts/bump-formula.sh` points `HomebrewFormula/encore.rb` (the Homebrew formula; the repo doubles as its tap) at the tag and the workflow commits and pushes that to `master`. The formula builds from source over SSH because Homebrew can't use a token for a private repo. Every target builds with `CGO_ENABLED=0` (the audio library loads the system's at run time); Windows-only code lives in `*_windows.go` beside a `!windows` file (`app/internal/library/lock_*.go`, `app/internal/client/detach_*.go`). The tag is stamped into `encore version` with `-X encore/internal/cli.version`.

Needs `yt-dlp` and `ffmpeg` on `PATH` (`brew install yt-dlp ffmpeg`). Tests fake yt-dlp and the audio device and never start a real server; one player test runs the real ffmpeg and is skipped without it. Test sockets live under `/tmp` because macOS caps socket paths at 104 bytes.

## Behavior

`encore help` lists the commands and `?` in the player lists the keys.

Music plays in a background server that the first client starts (`encore server`, logging to `~/Library/Logs/encore/server.log`) and that exits after 30 minutes stopped with no client. After `make install`, `encore server stop` so the next start runs the new build.

The play queue is explicit: it starts empty, `enter` plays a song now (after the current one, keeping what was coming), `e` adds to the end, `P` plays the whole list as shown as the queue, and the music stops when the queue runs out. The server keeps it in `queue.json`, so it survives restarts. Text that matches more than one song in `delete` or `rename` changes nothing and lists the matches.

## Directories

- Library: `~/.encore/library`, or `ENCORE_LIBRARY`.

The library layout: `<id>.m4a`, `<id>.json` (`{"id","title","artist","duration"}`, plus `"gain"` here once analyzed) and `found.json`, which maps a request to an ID so a repeat skips yt-dlp. Search words are keyed lower-cased with spacing collapsed, links as written.

Settings are `settings.json` in the library (mode 0600): theme, volume, visualizer, level, captions, enrich (off unless true), contact, lastfm_key, idle_minutes, open_shelves (set by folding in the list). `,` in the player and `encore config` change them. Each writer changes only its own key (`UpdateSettings`). Themes are JSON files (`docs/specs/themes.md`): built-in ones in `app/internal/tui/themes/`, the person's in `~/.encore/themes` or `ENCORE_THEMES`. The default is `encore`.

Listens go to `history.jsonl` and `stats.json` in the library (server-written); agent sessions and tool calls to `agents.jsonl` (written by `encore mcp`). Beside each song encore may keep `<id>.outline` (512 bytes of loudness over time), `<id>.lrc` (synced lyrics), `<id>.txt` (lyrics without timings) or `<id>.nolyrics` (looked up, none found), and `<id>.radio` (the songs like it, used for a week). Delete removes them; rename forgets the lyrics and the radio.

Playlists are `playlists/<slug>.json` in the library: `{"name", "ids"}`, IDs in play order. Names are unique ignoring case. Deleting a song from the library removes it from every playlist; an ID whose song is gone is skipped when shown.
