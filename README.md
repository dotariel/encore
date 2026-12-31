<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/assets/lockup-horizontal-dark.svg">
    <img src="brand/assets/lockup-horizontal.svg" alt="encore" width="330">
  </picture>
</p>

<p align="center"><em>Turn your agents into your DJ.</em></p>

encore is a terminal music player with its own library that plays in the background. It gives an agent
like Claude Code the controls through MCP, so while it works on your code it picks music for the job,
queues the next song, turns it down when you're on a call, and learns what you like.

![The player: the song list, the spectrum, lyrics and what's up next](docs/screenshots/player.svg)

```
you      Put on something to focus to while you work through these failing tests.
claude   ● encore - play (playlist: "Deep Work")
         Playing Deep Work from the top: Tycho - Awake. I'll keep it low.
         ● encore - set_volume (percent: 30)
         ...
         All 14 tests pass now.
         ● encore - play (song: "victory lap")
         Playing Victory Lap. Deep Work picks up after it.
```

## Contents

- [Quick start](#quick-start)
- [Your agent as DJ](#your-agent-as-dj): [a day of work](#a-day-of-work-with-it), [how it works](#how-it-works)
- [The player](#the-player)
- [Adding music](#adding-music)
- [From the shell](#from-the-shell)
- [Where things live](#where-things-live)
- [Development](#development)

## Quick start

1. **Install encore.** With Homebrew on macOS or Linux:
   ```
   brew tap dotariel/encore git@github.com:dotariel/encore.git
   brew trust dotariel/encore
   brew install encore
   ```
   That brings ffmpeg and yt-dlp too, and builds the latest release from source. The repo is private, so
   Homebrew clones it over SSH: you need an SSH key on your GitHub account. `brew trust` is Homebrew's
   one-time opt-in for a tap outside its own. `brew upgrade encore` picks
   up new releases.

   <details>
   <summary>Without Homebrew</summary>

   Install yt-dlp and ffmpeg with your package manager (Linux also needs ALSA's `libasound2`, which most
   desktops have). Then download the archive for your platform from [releases](../../releases) (macOS,
   Linux and Windows, amd64 and arm64) and put `encore` on your `PATH`. The binaries aren't signed: on
   macOS run `xattr -d com.apple.quarantine encore` once. Or build from source with Go 1.27+:
   `make install` puts it in `~/bin`.

   </details>
2. **Add some music.** `encore add daft punk one more time`, or a folder: `encore add ~/Music/Albums`.
3. **Hand your agent the controls.**
   ```
   claude mcp add --scope user encore -- encore mcp
   ```
4. **Open the player** with `encore`. Press `?` for every key.

## Your agent as DJ

With `encore mcp` registered, an agent gets 32 tools over your music: search by sound and purpose,
playback, the queue, playlists, likes and tags, lyrics, songs like one you have, and the library itself. Every result is JSON, so
it works from facts, not screen text. You talk to it the way you'd talk to someone sitting next to you,
in the same session you're coding in. Call it DJ if you like: "dj, something upbeat" or "hey DJ, skip this"
goes straight to encore.

### A day of work with it

**Starting the day.** You open a session to triage last night's alerts.

```
you      Morning. Something easy while I go through these alerts, nothing with words.
claude   ● encore - list_songs (instrumental: true, energy_max: 0.5, skipped_within_days: 7, sort: "random")
         ● encore - create_playlist (name: "Morning", songs: [12 songs])
         ● encore - play (playlist: "Morning")
         Playing 12 calm instrumentals, starting with Juniper Vale - Glass Bridge.
```

**Heads-down work.** The agent picks by what the task needs, and remembers what worked.

```
you      I'm about to refactor the billing module, this is going to take a while.
claude   ● encore - show_playlist (name: "Deep Work")
         ● encore - set_shuffle (on: true)
         ● encore - play (playlist: "Deep Work")
         Deep Work on shuffle, 41 songs, about 2h40m. I'll leave it alone unless you ask.
```

**Teaching it your taste.** Say what a song is for, or what it isn't.

```
you      This one is perfect for database work.
claude   ● encore - now_playing
         ● encore - tag_songs (songs: ["glass bridge"], add: ["database-work"])
         Tagged Glass Bridge database-work. I'll reach for it next time we're in the schema.

you      Skip, and never this one while I'm debugging.
claude   ● encore - tag_songs (songs: ["paper planet"], add: ["not:debugging"])
         ● encore - next
         Kept it out of debugging music. Now playing Kestrel Bay - North Current.
```

**Interruptions.** Calls, pairing and screen shares.

```
you      Jumping on a call.
claude   ● encore - mute (on: true)
         Muted. It keeps your volume at 60% for when you're back.

you      Back. Something more upbeat, this review is dragging.
claude   ● encore - mute (on: false)
         ● encore - list_songs (energy_min: 0.6, liked: true, sort: "random", limit: 5)
         ● encore - play (song: "copperfield")
         ● encore - enqueue (song: "low tide runs")
         Copperfield now, Low Tide Runs after.
```

**Wiring music to the work itself.** The agent knows when the tests pass or the deploy lands.

```
you      Run the full suite, and if it's green put on something to celebrate.
claude   ● Bash (make test)
         All 412 tests pass.
         ● encore - play (song: "copperfield")
         Green. Playing Copperfield.
```

**Curating along the way.**

```
you      Make a playlist of the songs I liked and played this week that have no words.
claude   ● encore - list_songs (liked: true, instrumental: true, played_within_days: 7)
         ● encore - create_playlist (name: "Week 50 focus", songs: [9 songs])
         Made Week 50 focus: 9 songs, 38 minutes.

you      Grab that album I keep mentioning, the Tycho one, and tag it deep-work.
claude   ● encore - add_song (request: "tycho awake")
         ● encore - tag_songs (songs: ["awake"], add: ["deep-work"])
```

**Wrapping up.**

```
you      What was that song an hour ago with the piano intro?
claude   ● encore - list_songs (played_within_days: 1, sort: "last_played", limit: 10)
         That was Ana Teodoro - Slow Signals, around 2:40pm. Want me to like it?

you      Yes, and stop the music, I'm done for the day.
claude   ● encore - like_song (song: "slow signals")
         ● encore - stop
```

More things to ask for:

- "Turn it down, I'm thinking." / "A bit louder."
- "What's this song?" / "Show me the lyrics."
- "Play something like this, but faster."
- "Tag everything by this artist focus."
- "Shuffle my liked songs, skip anything I've heard today."
- "Import ~/Downloads/new-album and tell me what you got."

### How it works

**How it picks.** encore measures every song once: whether it has words, tempo, energy, brightness,
loudness range, key and how it opens. It also records what you do with each song: full listens, early
skips, likes, and whether you or the agent started it. "Something to focus to" becomes one call:
instrumental, 60 to 115 BPM, even dynamics, nothing you skipped this week, `deep-work` songs first.

**It learns.** "I like this one when I'm on the database" tags the song `database-work`, and next time
you're on the database those come first. "Not this one when I'm debugging" tags it `not:debugging`,
which keeps it out of debugging music without hiding it anywhere else.

**You see what it did.** Each change an agent makes shows in the player's status line for a few seconds
("claude-code 5436f97d: skipped to Da Funk"). `A` lists every session: which agent, its session ID,
the project it's working in, whether it's still connected, and its last few actions. `encore agents`
prints the same from a shell, and `encore agents --log` prints every action.

![The Agents box](docs/screenshots/agents.svg)

**You stay in charge.** Claude Code asks before each tool call unless you allow it. `delete_song` and
`delete_playlist` are marked destructive. Playback tools start the server when it isn't running, and
music an agent starts keeps playing after its session ends.

Genres and moods can come from MusicBrainz (and Last.fm with your API key). That sends each song's
artist, title and length out, so it's off until you turn it on: `,` in the player, or
`encore enrich --on`. Agents that aren't on MCP can use the shell commands below.

## The player

`encore` opens the player. `q` closes it and the music keeps going; `Q` stops it.

| Song info (`m`) | The queue (`u`) |
|---|---|
| ![The Song info box](docs/screenshots/song-info.svg) | ![The queue](docs/screenshots/queue.svg) |

**Shelves** group All songs by style, one shelf a song. Put a first song on one with `O` (or ask your agent to
shelve the library) and the list becomes headings you open and fold with `enter`. encore guesses the shelf of
the rest from their artist and genres, and `P` on a heading plays that shelf.

**Browsing** (`tab`): the left side becomes a browser. **Library** has All songs, Liked, Recently added
(the last 30 days) and Most played; **Browse** opens every shelf, artist, genre, tag or decade, with how many songs
each holds; then your **Playlists**. Pick one and the list shows just those songs, and `P` plays them all.
Agents can play the same views ("play my liked songs", "something from the 80s").

![The browser](docs/screenshots/browse.svg)

Song keys (`f`, `t`, `m`, `e` and the like) act on the **selected** song, the one under the cursor. To act on the
song you're hearing, press `w` first to go to it, or hide the list with `b` and they act on the playing song.

<details>
<summary><b>Every key</b></summary>

| Key | Does |
|---|---|
| `enter` | Play the selected song now; what was queued still follows. On a shelf, open or fold it |
| `w` | Go to the playing song in the list |
| `z` / `Z` | Fold the selected song's shelf / fold or open them all |
| `O` | Put the selected song on a shelf; empty lets encore guess |
| `space` | Pause or resume |
| `←` `→` / `H` `L` | Seek 5 or 30 seconds |
| `n` `p` | Next, previous |
| `+` `-` | Volume (unmutes) |
| `M` | Mute or unmute, keeping the volume; the visualizer keeps moving in grey while muted |
| `s` | Shuffle |
| `.` | Loop the playing song until you turn it off, play another song or stop the music |
| `P` | Play the whole list as shown (view, playlist or filter results) as the queue; on a shelf, play that shelf |
| `e` / `E` | Add the selected song to the end of the queue / clear what's coming |
| `u` | The queue: what's playing and everything to come (`J`/`K` move, `x` removes, `S` finds songs like the highlighted one) |
| `S` | Songs like the selected one, from YouTube Music's radio: tick them (`space`, `a` for all) and `enter` downloads them to the end of the queue |
| `A` | Agents: who connected, from which folder, and what they did |
| `/` | Filter the list as you type, `esc` clears it |
| `tab` | Browse: All songs, Liked, Recently added, Most played, by shelf, artist, genre, tag or decade, and your playlists |
| `o` | Add the selected song to a playlist |
| `a` `r` `d` | Add (the song goes to the end of the queue), rename, delete |
| `b` | Hide or show the song list (the stage takes the whole width) |
| `v` | Waveform, spectrum, or no visualizer |
| `f` / `F` | Like / dislike the selected song (a disliked song is one agents won't pick) |
| `t` | Tag the selected song: `+focus -party not:debugging` |
| `m` | Everything known about the selected song: sound, words, genres, moods, tags, likes, listens, file. `w` there turns to the playing song and back |
| `,` | Settings: leveling, captions, visualizer, song list, theme, online lookups, server idle time, media keys |
| `c` | Synced lyrics on or off |
| `N` | Loudness leveling on or off |
| `T` | Pick a theme |
| `q` | Close the player, music keeps playing |
| `Q` | Stop the music and quit |

</details>

Your keyboard's play/pause, next and previous keys, headphone buttons and Control Center's Now Playing control
encore while its server runs (macOS), and show what's playing with the song's cover (the YouTube thumbnail;
the encore mark for songs from files). Turn that off in settings (`,`) if you'd rather
they stay with Music.

**The play queue** holds only what you ask for. `enter` plays a song now (whatever was queued still
follows it), `e` adds a song to the end, and `P` plays the whole list on screen, a view, a playlist or
your filter results, as the queue. When the queue runs out, the music stops. `u` shows it, `J`/`K`
reorder it, and it's still there after a restart. Synced lyrics come from [LRCLIB](https://lrclib.net) and are cached
with the song. Twelve themes: `encore` (the default) and `encore-light` in the brand colors, plus dark, synthwave, tape-amber, catppuccin-mocha, tokyo-night and more. `T`
previews them. You can
[add your own](app/internal/tui/themes/README.md) without rebuilding.

## Adding music

```
encore add daft punk one more time               # YouTube Music first, then YouTube
encore add https://youtu.be/CG2Kyq8llOw          # YouTube, SoundCloud, Bandcamp
encore add https://open.spotify.com/track/...    # a Spotify link becomes a search
encore add ~/Music/Old\ Albums                   # files or folders: MP3, FLAC, WAV, anything ffmpeg reads
```

encore copies files and converts what isn't AAC; it never touches the originals. Adding the same file
twice does nothing, because a song's ID comes from its contents. In the player, press `a` and drop a
file or folder on the terminal. A song added there goes to the end of the queue; a folder's songs go
into the library without being queued.

To grow the library from a song you like, press `S` on it. encore lists the radio YouTube Music
builds from that song and marks the songs in your library. Tick the ones you want and `enter` downloads them to the
end of the queue. The list is kept for a week, so asking again is instant. `encore similar danger zone` prints the
same list.

Each new song gets measured once. Its loudness levels it, so a quiet 1970s master and a loud 2020s
single play at about the same level (-14 LUFS); its outline becomes the seek bar; and its sound is what
agents pick by. `encore analyze` measures any backlog at once.

### Optional: getting past download limits

YouTube sometimes refuses a download ("Sign in to confirm you're not a bot"), and age-restricted or
members-only songs need an account. encore has no sign-in of its own, but yt-dlp can use the YouTube login
from your browser. Sign in to YouTube in Chrome, then:

```
mkdir -p ~/.config/yt-dlp
echo '--cookies-from-browser chrome' >> ~/.config/yt-dlp/config
yt-dlp --simulate --print title "ytsearch1:daft punk one more time"   # test it
```

On macOS, allow access to "Chrome Safe Storage" if asked. For another Chrome profile, use
`chrome:Profile 1`.

This applies to every yt-dlp run on your machine, not only encore's. YouTube can restrict or ban accounts
used this way, so consider a secondary account. Delete the line to turn it off.

## From the shell

Playback runs in a small background server that the first command starts. That's why `q` doesn't stop
the music, and why an agent, a hotkey or a status bar can all drive the same player.

```
encore toggle                 # play/pause
encore next | prev | stop
encore volume 30              # or +10, -10; encore mute
encore loop                   # repeat the playing song; again to turn it off
encore seek 1:30              # or +15, -15
encore enqueue dai dai        # add it to the end of the queue
encore status                 # ▶ Shakira - Dai Dai  1:12 / 3:43
encore status --json          # never starts the server, safe to poll
encore list --tag focus --instrumental --bpm 70-110
encore tag danger zone +deploy-celebration
encore like danger zone       # or dislike
encore lyrics danger zone     # --synced keeps the timings
encore similar danger zone    # songs like it from YouTube, with how to add each
encore agents                 # who connected and what they did
encore config                 # every setting; encore config theme encore
```

Playlists:

```
encore playlist                          # list them
encore playlist new "Road Trip"
encore playlist add "Road Trip" danger zone
encore playlist play "Road Trip"
encore playlist show | remove | rename | delete ...
```

In the player, `tab` opens the browser (playlists are at its bottom), `o` adds the selected song to one, and inside a playlist `x`
removes a song and `J`/`K` move it.

The server exits after 30 minutes with nothing playing and nobody connected, and logs to
`~/Library/Logs/encore/server.log`. `encore server stop` restarts it on the next command, which you
want after upgrading.

## Where things live

| What | Where |
|---|---|
| Library | `~/.encore/library`, or `ENCORE_LIBRARY` |
| Songs | `<id>.m4a` and `<id>.json` (title, artist, duration, gain, sound, genres, moods, tags, likes) |
| Per-song extras | `<id>.outline` (seek bar shape), `<id>.lrc` (timed lyrics), `<id>.txt` (lyrics without timings), `<id>.nolyrics` (looked up, none found), `<id>.jpg` (cover), `<id>.nocover` (none on YouTube), `<id>.radio` (songs like it, used for a week) |
| Playlists | `playlists/<name>.json` |
| Settings | `settings.json`: playback, look, lookup and server settings ([every key](docs/specs/settings.md)), readable only by you; change them with `,` or `encore config`, the volume with `+`/`-` or `encore volume` |
| Listening history | `history.jsonl` and `stats.json` |
| Server socket | `$TMPDIR/encore-<uid>.sock`, or `ENCORE_SOCKET` |
| Your themes | `~/.encore/themes/*.json`, or `ENCORE_THEMES` ([how to write one](app/internal/tui/themes/README.md)) |
| Agent log | `agents.jsonl` |

A library from an earlier version (`~/Music/encore`, or the older `~/Music/tapedeck`) moves over the
first time encore runs with no server running.

## Development

```
make test           # go test -race ./...
make check          # vet (also for Windows), tests, and a build of every platform
make screenshots    # redraws docs/screenshots from a demo library
make dist           # every platform into dist/, with checksums
```

The tests never open an audio device, start a real server or touch the network; a few use the real
ffmpeg and skip without it. How each part works is in [`docs/specs/`](docs/specs/), starting with
`server.md`. The brand (mark, colors, type) is in [`brand/`](brand/BRAND.md).

**Releasing.** Tag and push a version:

```
make release VERSION=vX.Y.Z
```

The [release workflow](.github/workflows/release.yml) runs `make check`, publishes a GitHub release with the
archives, and points `HomebrewFormula/encore.rb` at the tag on `master`, which is what `brew upgrade` reads.
Pull `master` afterwards.

## License

[MIT](LICENSE). The bundled IBM Plex fonts are under the [OFL](brand/fonts/).
