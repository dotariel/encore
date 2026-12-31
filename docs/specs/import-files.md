# Importing files from disk

Songs already on the machine come in through the same `add` that finds songs online.

- A path is read the way a terminal pastes a dropped file (quotes, escapes, `file://`, `~`). A relative one
  counts only with a separator or an audio extension, so words that happen to name a file are still searched.
- The ID comes from the file's contents, so the same file is never added twice. It is shaped like a YouTube ID.
- Audio that isn't already AAC `.m4a` is converted, since the library keeps every song in one format. The
  original is never moved or changed.
- One bad file is skipped with its reason; the rest go on.
- Imports need only `ffmpeg`, not `yt-dlp`.

## Out of scope

- Watching a folder, linking to the original instead of copying, and cover art.
