# encore

Turn your agents into your DJ: a music player that agents drive through MCP while they work, with a terminal player for the person.

`REVIEW.md` is the review contract. Read it before starting a change.

## Layout

- The Go module is `app/`. Run `go` commands from there, or use `make` from the root.
- `docs/specs/` records why each feature works as it does, not what the code already says. A change to specified behavior updates its spec in the same commit.

## Build, test, release

- `make check` is the gate before a release; pushing a `vX.Y.Z` tag (`make release`) releases.
- The Homebrew formula builds from source over SSH, because Homebrew can't use a token for a private repo.
- Everything builds with `CGO_ENABLED=0`: the audio library loads the system's at run time.
- Tests fake yt-dlp and the audio device and never start a real server. Their sockets live under `/tmp` because macOS caps socket paths at 104 bytes.
- After `make install`, `encore server stop` so the next start runs the new build.
