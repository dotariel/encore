# Settings

Every option encore has lives in one place the person can see and change: a settings modal in the player, and
`encore config` on the command line. Single keys such as `N` (leveling) and `c` (captions) stay as shortcuts;
they change the same settings.

## The modal

`,` opens it, the usual key for preferences, and `esc` or `,` closes it. It draws like the keys and theme
modals: a framed box centered on the screen, in groups.

```
╭─ Settings ─────────────────────────────────────────────────╮
│                                                            │
│   Playback                                                 │
│ ▎ Loudness leveling              on                        │
│   Captions                       on                        │
│   Visualizer                     spectrum                  │
│   Theme                          dark                      │
│                                                            │
│   Song info                                                │
│   Look up genres and moods       off                       │
│   Contact for MusicBrainz        (none)                    │
│   Last.fm API key                (none)                    │
│                                                            │
│   Server                                                   │
│   Exit when idle after           30 min                    │
│   Media keys                     on                        │
│                                                            │
│   Sends each song's artist, title and length to            │
│   MusicBrainz and LRCLIB, and Last.fm if keyed.            │
│                                                            │
│   enter change   esc close                                 │
╰────────────────────────────────────────────────────────────╯
```

- `j`/`k` or the arrows move; the line under the list explains the selected setting in one or two lines.
- `enter` or `space` flips an on/off setting, steps through a choice (visualizer, idle exit), opens the theme
  picker for Theme, and opens a one-line prompt for a text setting, where `enter` saves and `esc` cancels.
- A change is saved at once, and the status line says what changed ("Leveling off, from the next song").
- The Last.fm key shows as `••••abcd` (its last four characters) once set; an empty prompt clears it.

## The settings

| Setting | Key in `settings.json` | Values | Default | Takes effect |
|---|---|---|---|---|
| Loudness leveling | `level` | on, off | on | the next song or seek |
| Captions | `captions` | on, off | on | at once |
| Visualizer | `visualizer` | waveform, spectrum, off | waveform | at once; `v` cycles it and now remembers it |
| Song list | `hide_list` | shown, hidden | shown | at once; `b` toggles it, and `tab`, `/`, `o` and `w` show it again since they need it |
| Theme | `theme` | the [themes](themes.md) | encore | at once; the picker previews |
| Look up genres and moods | `enrich` | on, off | off | the next background pass |
| Contact for MusicBrainz | `contact` | text, up to 100 characters | none | the next request |
| Last.fm API key | `lastfm_key` | text | none | the next background pass |
| Exit when idle after | `idle_minutes` | 10, 30, 60, 120, never | 30 | the server's next idle check |
| Media keys | `media_keys` | on, off | on | within a second, without a restart ([media keys](media-keys.md)) |
| Open shelves | `open_shelves` | shelf names, set by folding in the list, not in the modal | none | at once ([shelves](shelves.md)) |
| Volume | `volume` | set with `+`/`-`, not in the modal | 100% | at once |

- Environment variables win over the file when set (`ENCORE_LASTFM_KEY`, `ENCORE_CONTACT`), and the modal shows
  `(from ENCORE_LASTFM_KEY)` for such a row and doesn't edit it.
- `settings.json` may hold an API key, so encore always writes it with mode `0600`, under the library's lock.
- The server re-reads `settings.json` when it uses a setting (a song starting, a background pass, an idle check)
  instead of caching it, so a change in the modal or the CLI reaches it without a restart or a protocol message.
- The player draws from its own copy of the settings: it reads `settings.json` when it opens, after each change
  it makes, and whenever the server's `library` count moves. A change from `encore config` shows in an open
  player's controls and modal after that. Its keys read the file when pressed, so `N` toggles the saved value.
- The library folder, the socket and the log path stay environment-only (`ENCORE_LIBRARY`, `ENCORE_SOCKET`):
  changing them means a different library or server, not a preference.

## On the command line

```
encore config                       # every setting and its value, a line each
encore config enrich on
encore config idle_minutes 60
encore config lastfm_key <key>      # stored with mode 0600
encore config contact "you@example.com"
encore config theme synthwave
```

An unknown setting or a value it doesn't take is an error that lists what it does take. `encore enrich --on`
and `--off` stay as shorter ways to say `encore config enrich on`.

## Agents

MCP has no tool for settings. Privacy settings, keys and server behaviour are the person's to change; an agent
that thinks one should change says so.

## Code

| Path | What it holds |
|---|---|
| `app/internal/library/settings.go` | The keys, their defaults and accessors (`EnrichOn`, `Idle`, `ContactValue`, `LastfmKeyValue`), the `0600` write, environment overrides |
| `app/internal/tui/settings.go` | The modal: rows, groups, the explanation line, the text prompt; `VisualizerNames`, `ThemeNames` for the CLI |
| `app/internal/cli/config.go` | `encore config` |
| `app/internal/server/server.go` | Reads `level`, `enrich`, `idle_minutes` and the lookup keys at use |
| `app/internal/cli/server.go` | Hands `media_keys` to `mediakeys.Run`, which reads it each second |

## Testing

- `library`: defaults, each key round-trips, an environment variable wins, the file is `0600` once a key is set.
- `tui`: `,` opens and closes; `enter` flips a switch, steps a choice and saves; the text prompt saves, cancels
  and clears; the Last.fm row masks the key; a row set by the environment doesn't change.
- `cli`: list, set, a bad name and a bad value.
- `server`: a change to `idle_minutes` or `enrich` in the file is honored at the next check without a restart.
