# Importing files from disk

Songs already on the machine (an old MP3 collection, a FLAC album, a voice memo) come into the library
through the same `add` that finds songs online. A path that exists on disk is imported; anything else is
words or a link, as before.

## Where a path comes in

| Place | Takes |
|---|---|
| `encore add <file\|folder>...` | Files and folders, several at once. An unquoted path with spaces, which the shell splits, is first tried whole. One line per file, then a count when there was more than one. |
| `a` in the player | A file, which is added like a found song (see [the TUI](server.md#tui)), or a folder, imported without queuing; the status line gives the counts. Dropping a file on the terminal pastes its path. |
| MCP `add_song` | A file path in `request`. A folder is an error pointing to `import_files`. |
| MCP `import_files` | A file or a folder: `{added, already_here, skipped: [{path, error}]}`. |

`fetch.LocalPath` decides whether input is a path, reading it the way a terminal pastes a dropped file:
surrounding quotes or backslash escapes are removed, a `file://` prefix is dropped and `~` is the home
directory. A relative path counts only when it contains a separator or ends in an audio extension, so
words that happen to name something in the working directory are still searched for.

## Importing a file

1. **ID:** `L` and the first ten hex digits of the file's SHA-256: eleven characters like a YouTube ID,
   and the same for the same bytes wherever they are. A file whose ID the library holds is reported
   "already here" and not touched.
2. **Probe:** `ffprobe` gives the first audio stream's codec, the duration, and the `title`, `artist`
   (or `album_artist`) tags. A file with no audio stream is skipped with that reason.
3. **Names:** the tags when there is a title; otherwise the file name as `Artist - Title`, without a
   leading track number (`03 - `, `1. `), or all of it as the title.
4. **Audio:** an AAC `.m4a` is copied unchanged. Anything else is converted to AAC at 192 kbps, the same
   conversion downloads use, since the library keeps every song as `<id>.m4a`. The original is never
   moved or changed.
5. **Analysis:** the song is [analyzed](analysis.md) before the import returns, like a download.

A folder is walked recursively for files ending in `.mp3 .m4a .aac .flac .wav .ogg .oga .opus .aif .aiff
.wma .mp4`, skipping hidden files, in path order. One bad file is skipped with its reason; the rest go on.
`encore add` exits 1 only when every file failed. Imports need `ffmpeg` and `ffprobe` (one package);
yt-dlp is not needed.

## Code

| Path | What it holds |
|---|---|
| `app/internal/fetch/local.go` | `LocalPath`, `Fetcher.Import` and `Imported`, the per-file steps above. |
| `app/internal/fetch/fetch.go` | `Fetch` sends a file path to the import. |
| `app/internal/cli/cli.go` | `localPaths` and `importPaths` for `encore add`. |
| `app/internal/tui/model.go` | `importFolder` and its status line. |
| `app/internal/mcp/server.go` | `import_files`. |

## Testing

- `fetch`: `LocalPath` against what terminals paste; file-name parsing; with the real ffmpeg (skipped
  without it), a folder of a tagged MP3, an untagged WAV named `03 - Artist - Title`, an AAC `.m4a` and
  a stray image imports three songs once, the `.m4a` byte for byte, and leaves the originals in place.
- `cli`: a folder with a good and a broken file, then the same file again.
- `tui`, `mcp`: a folder through the fake fetcher reports added, already-here and skipped files.

## Out of scope

- Watching a folder for new files, keeping a link to the original instead of a copy, and cover art.
