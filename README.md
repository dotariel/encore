<p align="center">
  <img src="brand/assets/banner.svg" alt="encore" width="420">
</p>

<p align="center"><em>Turn your agents into your DJ.</em></p>

encore turns the agents you already work with into your DJ. It is a music player that keeps its own
library and plays in the background, and it hands an agent such as Claude Code the controls through
MCP: while it works on your code, the agent picks the music for the job, queues the next song, builds a
playlist, turns it down, skips, or tells you what's on, and learns what you like as it goes. You get a terminal player to watch it all, with a spectrum, synced lyrics and a seek bar shaped
like the song.

```
you      Put on something to focus to while you work through these failing tests.
claude   ● encore - play (playlist: "Deep Work")
         Playing Deep Work from the top: Tycho - Awake. I'll keep it low.
         ● encore - set_volume (percent: 30)
         ...
         All 14 tests pass now.
         ● encore - enqueue (song: "victory lap")
         Queued Victory Lap to play next.
```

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


![The player: the song list, the spectrum, lyrics and what's up next](docs/screenshots/player.svg)

| Agents (`A`): who connected and what they did | Song info (`m`): sound, tags and history |
|---|---|
| ![The Agents box](docs/screenshots/agents.svg) | ![The Song info box](docs/screenshots/song-info.svg) |

The queue (`u`): what's playing, what's queued next, and what follows.

![The queue](docs/screenshots/queue.svg)

## Giving your agents the controls

`encore mcp` is an MCP server. Register it once for every project:

```
claude mcp add --scope user encore -- encore mcp
```

From then on an agent has 31 tools over your music. It can find songs by what they sound like and what
they're for (`list_songs`), read and change the library (`add_song`, `import_files`, `rename_song`,
`delete_song`), learn from you (`like_song`, `tag_songs`, `describe_song`), read lyrics (`get_lyrics`), build playlists
(`create_playlist`, `add_to_playlist` and the rest), and drive playback (`play`, `pause`, `next`,
`enqueue`, `seek`, `set_volume`, `mute`, `set_shuffle`, `now_playing`). Every result is JSON, so the agent works
from facts rather than screen text.

### How it picks the music

Every song gets measured once: whether it has words, its tempo, energy, brightness, loudness range, key and
how it starts. encore also records what you do with each song: full listens, skips in the first 30 seconds,
likes, and whether you or the agent started it. The agent filters on all of it, so "something to focus to" is
one call: instrumental, 60 to 115 BPM, even dynamics, nothing you skipped this week, songs tagged
`deep-work` first. When you react ("love this", "not now"), it records that with a like or a tag, and the
next pick for that kind of work is better.

Tell it what a song is for and it remembers: "I like this one when I'm working on a database" tags the
song `database-work`, and the next time you're on the database it reaches for those songs first. "Not
this one when I'm debugging" tags it `not:debugging`, which keeps it out of your debugging music without
hiding it anywhere else.

Genres and moods can come from MusicBrainz (and Last.fm, with your API key). That sends each song's artist,
title and length out, so it stays off until you turn it on: `,` in the player, or `encore enrich --on`.

Things to ask for:

- "Put on something to focus to while you refactor this."
- "Turn it down, I'm on a call," then later "back up."
- "Queue Danger Zone for when the deploy finishes."
- "Make a playlist of everything I added this week."
- "What's this song?"
- "Import ~/Downloads/new-album."

The agent can start the music from nothing: playback tools start the server when it isn't running.
Claude Code asks before each tool call unless you allow it, so you decide how much it can do on its own;
`delete_song` and `delete_playlist` are marked destructive for clients that treat those differently. Music
an agent starts keeps playing after the session ends.

You can always see what they did. While the player is open, each change an agent makes shows in its status
line ("claude-code: skipped to Da Funk"), and `A` lists every agent session: which client, from which project
folder, whether it's still connected, and its last few actions. `encore agents` prints the same, and
`encore agents --log` every action. The log stays in your library.

Agents that aren't on MCP can use the same controls from a shell, such as `encore next`,
`encore volume 30` or `encore status --json` (see below).

## Install

encore needs yt-dlp and ffmpeg on your `PATH` (`brew install yt-dlp ffmpeg` on a Mac; your package
manager elsewhere). On Linux it also needs ALSA's `libasound2`, which most desktops have.

**From a release.** Each [release](../../releases) has an archive for macOS, Linux and Windows on
amd64 and arm64, and `checksums.txt`. Unpack it and put `encore` (`encore.exe`) on your `PATH`. The
binaries aren't signed: on macOS run `xattr -d com.apple.quarantine encore` once, and on Windows allow it
past SmartScreen.

**From source,** with Go 1.27 or later:

```
make install        # runs the tests, then builds ~/bin/encore
```

`make install BINDIR=/usr/local/bin` puts it somewhere else. Make sure that folder is on your `PATH`.
`encore version` says which build you have.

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

Each new song gets measured once. Its loudness levels it, so a quiet 1970s master and a loud 2020s
single play at about the same level (-14 LUFS); its outline becomes the seek bar; and its tempo, energy,
brightness, loudness range and key are what agents pick by. Songs that came in some other way get
measured in the background while nothing is playing, or all at once with `encore analyze`.

## Playing

Run `encore` to open the player. Press `?` to see every key.

| Key | Does |
|---|---|
| `enter` | Play the selected song |
| `space` | Pause or resume |
| `←` `→` / `H` `L` | Seek 5 or 30 seconds |
| `n` `p` | Next, previous |
| `+` `-` | Volume (unmutes) |
| `M` | Mute or unmute, keeping the volume; the visualizer keeps moving in grey while muted |
| `s` | Shuffle |
| `e` / `E` | Play the selected song next / clear up next |
| `u` | The queue: what's playing, what's queued next (`x` removes one), and what follows |
| `A` | Agents: who connected, from which folder, and what they did |
| `/` | Filter the list as you type, `esc` clears it |
| `tab` | Switch between All songs and your playlists |
| `o` | Add the selected song to a playlist |
| `a` `r` `d` | Add, rename, delete |
| `b` | Hide or show the song list (the stage takes the whole width) |
| `v` | Waveform, spectrum, or no visualizer |
| `f` / `F` | Like / dislike the selected song (a disliked song is one agents won't pick) |
| `t` | Tag the selected song: `+focus -party not:debugging` |
| `m` | Everything known about the selected song: sound, words, genres, moods, tags, likes, listens, file |
| `,` | Settings: leveling, captions, visualizer, theme, online lookups, server idle time |
| `c` | Synced lyrics on or off |
| `N` | Loudness leveling on or off |
| `T` | Pick a theme |
| `q` | Close the player, music keeps playing |
| `Q` | Stop the music and quit |

A song that ends plays the next one in the list you played it from, so a playlist plays in its own
order and a filtered list stays filtered. Lyrics come from [LRCLIB](https://lrclib.net), are cached next
to the song, and show one line at a time under the visualizer. `encore lyrics <song>` prints them
(`--synced` keeps the timings), and agents read them with `get_lyrics`.

There are twelve themes: encore (the default) and encore-light in the brand's colors, plus deck-dark,
deepspan, synthwave, tape-amber, catppuccin-mocha, tokyo-night and more. `T` previews each one as you move through the list.

## Controlling it from the shell

Playback runs in a small background server that the first command starts. That's why `q` doesn't stop
the music, and why an agent, a hotkey, a status bar or a script can all drive the same player:

```
encore toggle                 # play/pause; starts the library from the top if nothing is queued
encore next | prev | stop
encore volume 30              # or +10, -10
encore mute                   # or mute on / mute off
encore seek 1:30              # or +15, -15
encore enqueue dai dai        # play it next
encore status                 # ▶ Shakira - Dai Dai  1:12 / 3:43
encore status --json          # never starts the server, safe to poll
encore server status | stop
encore list --tag focus --instrumental --bpm 70-110 --long
encore tag danger zone +deploy-celebration
encore like 3                   # or dislike, or like --off
encore lyrics danger zone       # the words; --synced for timings
encore config                   # every setting; encore config enrich on
```

The server exits on its own after 30 minutes with nothing playing and nobody connected. It logs to
`~/Library/Logs/encore/server.log`. After `make install`, run `encore server stop` so the next start
uses the new build.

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
| Songs | `<id>.m4a` and `<id>.json` (title, artist, duration, gain, sound, genres, moods, tags, likes) |
| Per-song extras | `<id>.outline` (seek bar shape), `<id>.lrc` (timed lyrics), `<id>.txt` (lyrics without timings), `<id>.nolyrics` (looked up, none found) |
| Playlists | `playlists/<name>.json` |
| Settings | `settings.json` (theme, volume, visualizer, captions, leveling, lookups, idle time), readable only by you; change them with `,` or `encore config` |
| Listening history | `history.jsonl` and `stats.json` |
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
make check          # vet (here and for Windows), the tests, and a build of every platform
make dist           # every released platform into dist/, with checksums
make screenshots    # redraws docs/screenshots from a demo library
make release VERSION=v0.1.0   # tests, builds and publishes that tag as a GitHub release
```

Releases are cut from a machine, not CI: tag, push the tag, then `make release`.

```
git tag -a v0.2.0 -m "encore v0.2.0" && git push origin v0.2.0
make release VERSION=v0.2.0
```

The tests never open an audio device, never start a real server and never touch the network. A few use
the real ffmpeg and skip themselves when it isn't installed. How each part works is in `docs/specs/`,
starting with `server.md`.
