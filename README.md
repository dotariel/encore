<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="brand/assets/lockup-horizontal-dark.svg">
  <img src="brand/assets/lockup-horizontal.svg" alt="encore" width="320">
</picture>
</p>

<p align="center"><em>Your music, played again.</em></p>

A music player for the terminal that keeps its own library. You give it a few words or a link, it finds
the song on YouTube Music with yt-dlp and saves it, and then it plays it with a spectrum or waveform,
synced lyrics and a seek bar shaped like the song. The music keeps playing after you close the window.

```
                                        │
  All songs                         10  │                   Dai Dai
                                        │                Shakira, Burna Boy
  Waterloo                              │
  Abba                            3:20  │      ▃ ▅ ▆ █ ▇ ▅ ▃     ▂ ▅ ▇ █ ▆ ▄
▎ ♪ Dai Dai                             │    ▂ █ █ █ █ █ █ █ ▆ ▄ █ █ █ █ █ █ ▃
▎ Shakira, Burna Boy              3:43  │    ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀ ▀
  Danger Zone                           │
  Kenny Loggins                   3:35  │      Oh, yeah, oh, yeah, oh, yeah
                                        │   ▃▅▅▄▄▆▅▆▆▆▅▅▅▆▆▆█▅▅▅▅▆▅▆▆▅▅▄▄▄▅▄▅▃▁
                                        │   0:06                          -3:36
                                        │        vol 80%   «   ❚❚   »   level
  enter play   / filter                 │  space play   ←/→ seek   c captions
```

## Install

encore needs Go 1.27 or later, plus yt-dlp and ffmpeg.

```
brew install yt-dlp ffmpeg
make install        # runs the tests, then builds ~/bin/encore
```

`make install BINDIR=/usr/local/bin` puts it somewhere else. Make sure that folder is on your `PATH`.

## Getting songs in

```
encore add daft punk one more time               # YouTube Music first, then YouTube
encore add https://youtu.be/CG2Kyq8llOw          # YouTube, SoundCloud, Bandcamp
encore add https://open.spotify.com/track/...    # a Spotify link becomes a search
encore add ~/Music/Old\ Albums                   # files or folders from disk
encore import                                    # songs leaf already saved
```

Files from disk can be MP3, FLAC, WAV, OGG, AAC or anything else ffmpeg reads. encore copies them
and converts anything that isn't AAC, and it never touches the originals. Importing the same file twice
does nothing, because a song's ID comes from the file's contents. In the player, press `a` and drop a
file or folder on the terminal.

Each new song gets measured once for loudness, so a quiet 1970s master and a loud 2020s single play at
about the same level (-14 LUFS). The same pass draws the song's outline for the seek bar. Songs that
came in some other way get measured in the background while nothing is playing, or all at once with
`encore analyze`.

## Playing

Run `encore` to open the player. Press `?` to see every key.

| Key | Does |
|---|---|
| `enter` | Play the selected song |
| `space` | Pause or resume |
| `←` `→` / `H` `L` | Seek 5 or 30 seconds |
| `n` `p` | Next, previous |
| `+` `-` | Volume |
| `s` | Shuffle |
| `e` / `E` | Play the selected song next / clear up next |
| `/` | Filter the list as you type, `esc` clears it |
| `tab` | Switch between All songs and your playlists |
| `o` | Add the selected song to a playlist |
| `a` `r` `d` | Add, rename, delete |
| `v` | Waveform, spectrum, or no visualizer |
| `c` | Synced lyrics on or off |
| `N` | Loudness leveling on or off |
| `T` | Pick a theme |
| `q` | Close the player, music keeps playing |
| `Q` | Stop the music and quit |

A song that ends plays the next one in the list you played it from, so a playlist plays in its own
order and a filtered list stays filtered. Lyrics come from [LRCLIB](https://lrclib.net), are cached next
to the song, and show one line at a time under the visualizer.

There are ten themes, including deck-dark (the default), deepspan, synthwave, tape-amber,
catppuccin-mocha and tokyo-night. `T` previews each one as you move through the list.

## Controlling it from anywhere

Playback runs in a small background server that the first command starts. That's why `q` doesn't stop
the music. It also means a hotkey, a status bar or a script can drive it:

```
encore toggle                 # play/pause; starts the library from the top if nothing is queued
encore next | prev | stop
encore volume 30              # or +10, -10
encore seek 1:30              # or +15, -15
encore enqueue dai dai        # play it next
encore status                 # ▶ Shakira - Dai Dai  1:12 / 3:43
encore status --json          # never starts the server, safe to poll
encore server status | stop
```

The server exits on its own after 30 minutes with nothing playing and nobody connected. It logs to
`~/Library/Logs/encore/server.log`. After `make install`, run `encore server stop` so the next start
uses the new build.

## Using it from Claude Code

`encore mcp` is an MCP server, so an agent can list and change the library and control what plays.

```
claude mcp add --scope user encore -- encore mcp
```

Then ask for things like "play something by Daft Punk", "what's playing?", "make a playlist of
everything by Abba" or "import ~/Downloads/new-album". Playback tools start the server when it isn't
running, and Claude Code asks before each tool call unless you allow it.

## Playlists

```
encore playlist                          # list them
encore playlist new "Road Trip"
encore playlist add "Road Trip" danger zone
encore playlist show "Road Trip"
encore playlist play "Road Trip"         # open the player on it
encore playlist remove | rename | delete ...
```

In the player, `tab` opens the playlist picker, `o` adds the selected song to one, and inside a playlist
`x` removes a song and `J`/`K` move it.

## Where things live

| What | Where |
|---|---|
| Library | `~/Music/encore`, or `ENCORE_LIBRARY` |
| Songs | `<id>.m4a` and `<id>.json` (title, artist, duration, loudness gain) |
| Per-song extras | `<id>.outline` (seek bar shape), `<id>.lrc` (lyrics) |
| Playlists | `playlists/<name>.json` |
| Settings | `settings.json` (theme, volume, captions, leveling) |
| Server socket | `$TMPDIR/encore-<uid>.sock`, or `ENCORE_SOCKET` |

The library uses the same layout as [leaf](https://github.com/DeepanshuMishraa/leaf), which encore
started out as a companion to, so `encore import` can copy leaf's cache straight in. If you used
it back when it was called tapedeck or leaf-audio, the first run moves `~/Music/tapedeck` or
`~/Music/leaf-audio` over for you.

## Brand

The mark, wordmark, colors and type are in [`brand/`](brand/), with the rules in
[`brand/BRAND.md`](brand/BRAND.md) and every asset rebuilt by `brand/tools/build.py`.

## Development

```
make test           # go test -race ./...
make build
```

The tests never open an audio device, never start a real server and never touch the network. A few use
the real ffmpeg and skip themselves when it isn't installed. How each part works is in `docs/specs/`,
starting with `server.md`.
