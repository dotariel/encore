# leaf-audio

A small CLI to list and delete the songs that `leaf play` saves to its audio cache. leaf has no way to delete a saved song itself: its `s` key only un-keeps a track saved in the same player session, and it prunes the library to the 60 newest tracks on its own.

## Layout

- `leaf-audio`: the whole tool, a single Python 3 script (stdlib only, no build step). It runs directly through its `#!/usr/bin/env python3` line.
- `~/bin/leaf-audio` is a symlink to this file, which puts it on `PATH`.

## Usage

```
leaf-audio                       # interactive menu: [l]ist [d]elete [q]uit
leaf-audio list
leaf-audio delete <n|id|text>    # list number, YouTube ID, or text in artist/title
leaf-audio delete <...> -y       # skip the confirmation
```

Text that matches more than one song deletes nothing and lists the matches instead. List numbers come from sorting by artist, then title, and stay the same in filtered output.

## The cache it reads

`~/Library/Caches/leaf/audio`, overridable with `LEAF_AUDIO_DIR`.

- `<id>.m4a`: the audio. `<id>` is the YouTube video ID.
- `<id>.json`: `{"id", "title", "artist", "duration"}`. leaf lists a track only when both files exist.
- `found.json`: maps search words or links to an `<id>`, so leaf can skip yt-dlp on a repeat request.

Deleting a song removes its `.m4a`, its `.json`, and every `found.json` entry that points to it. leaf itself never cleans `found.json`, and a stale entry is harmless: leaf just downloads the song again.

## Upstream

leaf is https://github.com/DeepanshuMishraa/leaf (installed through Homebrew from `deepanshumishraa/tap`). The cache format is defined in `src/online.rs` (`Keeping::settle`, `prune`, `KEEP`, `FOUND`, `cache_dir`), and the player's library sidebar is in `src/audiolibrary.rs`. When leaf upgrades, check that file for changes to the cache format.
