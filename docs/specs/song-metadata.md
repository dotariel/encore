# Song metadata: what an agent picks by

An agent asked for "something to focus to" today sees a title, an artist and a duration, so it guesses from
names. This spec gives every song three more kinds of facts and one way to query them:

1. **What it sounds like**, measured from the audio: instrumental or not, tempo, energy, dynamics, brightness,
   key and mode, how it starts.
2. **What it is**, fetched: album, year, genres, mood tags.
3. **How the person reacts to it**, recorded: plays, full listens, skips, likes, when and who started it.
4. **What it is for**, written by the agent or the person: tags such as `deep-work` or `deploy-celebration`,
   and a one-line description.

Then `list_songs` filters on all of it, so "focus music" is one call, and the agent learns from what the
person skips and likes instead of guessing again tomorrow.

## Where each fact lives

| Fact | Field | File | Written by |
|---|---|---|---|
| Audio features | `analysis` | `<id>.json` | the analysis pass (server background, `add`, `encore analyze`) |
| Album, year, genres | `album`, `year`, `genres` | `<id>.json` | `add` from yt-dlp; the enrich pass for the rest |
| Mood tags | `moods` | `<id>.json` | the enrich pass (MusicBrainz, Last.fm when keyed) |
| Instrumental | `analysis.instrumental` | `<id>.json` | the enrich pass, from LRCLIB |
| Tags, description | `tags`, `description` | `<id>.json` | any client: TUI, CLI, MCP |
| [Shelf](shelves.md) | `shelf` | `<id>.json` | any client |
| Liked | `liked` | `<id>.json` | any client |
| Plays, skips, last played | per-song counters | `stats.json` | the server only |
| Each listen | one line per event | `history.jsonl` | the server only |

Song files keep leaf's layout and gain fields; leaf ignores what it doesn't know. Counters go in their own
file because they change on every play and only the server writes them, so a song's `.json` is never
rewritten while a client edits its tags.

```json
{
  "id": "bX9RMdcFQAw", "title": "Jump (2015 Remaster)", "artist": "Van Halen", "duration": 242, "gain": -4.8,
  "album": "1984", "year": 1984, "genres": ["hard rock", "synth-rock"], "moods": ["energetic", "uplifting"],
  "tags": ["deploy-celebration"], "description": "Synth riff opener, big and bright. Good for a win.",
  "liked": true,
  "analysis": {"v": 2, "bpm": 130, "bpm_confidence": 0.82, "energy": 0.86, "lra": 5.0, "brightness": 0.71,
               "key": "C", "mode": "major", "key_confidence": 0.64, "intro": 1.5, "instrumental": false}
}
```

## 1. Audio features

The [analysis pass](analysis.md) already decodes every song once to 8 kHz mono for its outline. Version 2 of
the pass computes the rest from the same samples and the same ffmpeg run, in Go, with no new tools.

| Field | How | Range |
|---|---|---|
| `lra` | ebur128's loudness range, already in its summary (`LRA: 5.0 LU`) | LU; under 6 is even, over 12 has big builds and drops |
| `bpm`, `bpm_confidence` | Onset strength (positive log-magnitude spectral flux, 64 ms windows every 8 ms), autocorrelated over lags for 60 to 190 BPM; the peak wins, refined between lags, halved or doubled into 70 to 160 when that is near as strong | whole BPM; confidence maps the beat's share of the signal's power (0.2 to 0.7) onto 0 to 1 |
| `energy` | The mean of brightness, tempo (60 BPM is 0, 160 is 1) and the master's loudness before leveling (-20 LUFS is 0, -6 is 1) | 0 to 1 |
| `brightness` | Spectral centroid weighted by magnitude, so bass doesn't swamp it, scaled so 600 Hz is 0 and 1.6 kHz is 1 | 0 to 1 |
| `key`, `mode`, `key_confidence` | A chromagram (FFT bins from 65 Hz to 2 kHz folded into 12 pitch classes) summed over the song and correlated with the Krumhansl-Schmuckler major and minor profiles in all 12 keys | `C` to `B`, `major` or `minor`; key and mode are left out when the best correlation is under 0.5 |
| `intro` | Seconds until the outline first reaches half its peak | seconds |

`analysis.v` is 2. The server's background pass, which today measures songs with no `gain`, also takes songs
whose `analysis.v` is under the current version, so a new feature reaches the whole library without a
command. `encore analyze` does the same in the foreground; `--all` redoes every song.

Each measure is a rough guide, and that is fine for the job: telling 90 BPM from 140, a whisper from a wall of
sound. The spec does not promise musicologist-grade keys; `key_confidence` lets the agent ignore a weak one.
Tempo can land an octave off (a 157 BPM song read as 79), the usual failure of beat tracking.

Energy was first specified as onsets a second; measured on a real library it came out near 4 a second for every
song, ballads included, so it was replaced by three parts an agent can reason about. On that library a ballad
reads 0.12 and dance tracks 0.6 to 0.7.

### Instrumental

`analysis.instrumental` is `true` when LRCLIB marks the song instrumental, `false` when LRCLIB has lyrics
for it, synced or plain, and absent when LRCLIB has never heard of it. The enrich pass asks; the TUI's lyrics
lookup, which already sees the same answer, records it too. A person or agent who knows better tags the song
`instrumental` or `vocals`, and the tag wins (`list_songs` reads it so).

## 2. Fetched metadata

### At download and import

yt-dlp already knows the album, the release year and YouTube's genre for a YouTube Music song, and `add`
threw them away. Its print template grows to `%(.{id,title,uploader,artist,track,duration,album,release_year,
upload_date,genre,categories,tags})j`, and `add` stores `album`, `year` (`release_year`, else the year of
`upload_date`) and `genres` (`genre` split on commas, lowercased; YouTube's `categories` such as "Music" are
dropped as noise). [Imported files](import-files.md) take `album`, `year` (from the `date` tag) and `genre` from
their own tags.

### The enrich pass

For songs that never went through that (imported files, older downloads), and for moods, the server can run an
enrich pass in the background, like the analysis pass: one song at a time, only while stopped, and only
songs whose `enriched` stamp is missing or older than 90 days. It is **off until the person turns it on**,
because it sends each song's artist, title and length to outside services. The [settings](settings.md) modal
(`,` in the player) and `encore config enrich on` turn it on; so does `encore enrich --on`. It asks:

1. **LRCLIB** for the instrumental flag (and caches the lyrics it gets, as the TUI does).
2. **MusicBrainz** (free, no key): a recording search on the cleaned artist and title
   ([lyrics.md](lyrics.md) has the cleaning), first limited to official releases that are not live or
   compilations, then without those limits when that finds nothing. A recording matches when its score is 90 or
   more, it has no disambiguation ("2002 5.1 mix", "live, 1981" mark versions, not the song), and its length is
   known and within 5 seconds; of the matches the earliest released wins, since later ones are remasters and
   reissues. From it: the year and album when the song has none, and the recording's genres and tags, then its
   artist's when the recording has fewer than three. With no match, the artist is found by name (score 95 or
   more) and its genres are used, with no year: a well-known song's search is crowded with versions, and no
   year is better than a remaster's. MusicBrainz allows one request a second; the pass waits that long between
   calls and retries once, a second later, on a 503.
3. **Last.fm**, only when a key is set, in the settings modal or `ENCORE_LASTFM_KEY`: `track.getTopTags`, keeping tags used at least 10
   times. These carry moods ("chill", "melancholic", "upbeat") that MusicBrainz rarely has.

Tags from both go into `moods` when they are on a fixed list of mood words (calm, chill, dark, dreamy,
energetic, happy, melancholic, mellow, sad, upbeat, uplifting, aggressive, romantic, relaxing, intense,
atmospheric, ...: kept in `app/internal/enrich/moods.go`) and into `genres` otherwise, at most 8 of each.

Requests carry the User-Agent `encore/<version>`, with nothing about the person. MusicBrainz asks for contact
details in it; the contact setting (or `ENCORE_CONTACT`), when the person sets it, is appended in parentheses.

`encore enrich [--all]` runs it once in the foreground, for every song not enriched yet or every song, whether
or not the background pass is on: running it is the person asking. Until enrich has run, songs still have
their audio features, history and tags; only `genres` and `moods` from outside, and `instrumental` for songs
the TUI never looked up lyrics for, are missing.

## 3. Listening history

The server knows every start and end, so it writes them.

- **`history.jsonl`**, one line per finished listen (`skip` is drawn this way so a song left late, which
  says "not now" more than "not this", doesn't teach the agent a dislike):
  `{"id","at","seconds","of","outcome","by","hour"}`. `outcome` is `full` (reached 90% of the song), `skip`
  (left before 30 seconds or before 25% of it, whichever is later) or `partial`. `by` is who started it:
  `person` (TUI or CLI), `agent` (MCP) or `queue` (the song before it ended). `hour` is the local hour,
  0 to 23. Trimmed to its last 50,000 lines when the server starts.
- **`stats.json`**, counters per song, rebuilt from `history.jsonl` when missing:
  `{"<id>": {"plays", "full", "skips", "last_played", "last_skipped", "by_agent"}}`.
- Every protocol request gains `from` (`by` was taken, by the relative seek and volume amount); clients set it,
  and the server takes `person` when it is missing. The MCP server always sends `agent`.

## 4. Likes, tags and descriptions

- **`liked`**: `true`, `false` (the person dislikes it) or absent. A disliked song means "don't pick this for
  me": `list_songs` leaves it out unless asked for `liked: false`, and the person can still play it by hand. The TUI's `f` toggles like, `F` dislike;
  the list marks liked songs with `♥`. CLI: `encore like <song>`, `encore like --off <song>`,
  `encore dislike <song>`. MCP: `like_song {song, liked}` where `liked` may be null to clear it.
- **`tags`**: lowercase, words joined with `-`, at most 20 a song. Most name an activity the song suits
  (`database-work`, `code-review`). An **avoid tag**, `not:<tag>`, keeps a song away from that activity:
  asking for songs tagged `<tag>` (in `tags` or `any_tags`) leaves it out, and it stays fine for everything else.
  A tag and its avoid tag can't both stand; adding one drops the other. The TUI's `t` opens a prompt for the selected
  song (`+focus -party`). CLI: `encore tag <song> +focus -party`. MCP: `tag_songs {songs, add, remove}` and
  `list_tags`, which returns each tag with its count.
- **`description`**: one line, at most 200 characters, for what a name can't say ("starts quiet, huge chorus
  at 1:10"). MCP: `describe_song {song, description}`; CLI: `encore describe <song> "..."`.

All three are written with `library.UpdateTrack`, which reads the song's `.json`, changes the field and writes
it back atomically, so two clients tagging at once lose nothing. Each change sends `reload` to the server, as
other library edits do.

## 5. Asking for songs: filters

`list_songs` and `encore list` take filters, all optional and combined with AND:

| Filter | Matches |
|---|---|
| `query` | text in artist and title, as now |
| `tags`, `any_tags`, `not_tags` | has all, has one of, has none of; a song with `not:<tag>` for an asked tag is left out |
| `genres`, `moods` | has one of |
| `instrumental` | `true`, `false` (an `instrumental` or `vocals` tag overrides the measure) |
| `bpm_min`, `bpm_max` | tempo range, ignoring songs with `bpm_confidence` under 0.3 |
| `energy_min`, `energy_max`, `brightness_min`, `brightness_max`, `lra_max` | feature ranges |
| `mode`, `key` | `major` or `minor`; a key name |
| `year_min`, `year_max` | release year |
| `liked` | `true` (liked), `false` (disliked); disliked songs are left out unless asked for |
| `skipped_within_days` | leave out songs skipped in the last N days |
| `played_within_days`, `not_played_within_days` | recently played, or not |
| `sort` | `name` (default), `plays`, `last_played`, `energy`, `bpm`, `random` |
| `limit` | at most this many, default 50 |

Each song in the result carries its metadata, counters included, so the agent can explain its pick.
`now_playing` carries the playing song's metadata too. CLI: `encore list --tag focus --instrumental
--bpm 70-110 --not-skipped 7`.

## 6. Teaching the agent

The MCP server's instructions gain a short section on picking by task, with filters as starting points the
agent adjusts:

| Ask | Start from |
|---|---|
| focus, deep work, reading, writing | `instrumental`, `lra_max` 8, `bpm` 60 to 115, `skipped_within_days` 7, tag `deep-work` first |
| debugging, grind | `energy` 0.4 to 0.7, steady (`lra_max` 8), liked first |
| celebration, it worked | `mode` major, `energy_min` 0.7, liked or tagged for it |
| winding down | `energy_max` 0.4, `bpm_max` 100 |

Activities get their own section: when the person ties a song to something they do ("I like this when I'm
working on a database"), the agent checks `list_tags`, reuses the closest tag in use (one activity, one tag) or
makes one from the activity's words, and tags the playing song; "not this one when I'm debugging" becomes
`not:debugging`, and a dislike is kept for "never". When the person starts that activity later, the agent asks
for its tag first.

And two habits: after the person reacts ("love this", "not now", a skip it sees in `now_playing`), record it
with `like_song` or `tag_songs`; and prefer songs tagged for the task over guessing from features, so the
library gets better at each kind of work.

## Code

| Path | What it holds |
|---|---|
| `app/internal/analysis/features.go` | Onsets, tempo, centroid, chroma and key from the outline's PCM |
| `app/internal/analysis/analysis.go` | `Result` gains `Features`; `Version = 2`; LRA from the ebur128 summary |
| `app/internal/enrich/` | `musicbrainz.go`, `lastfm.go`, `moods.go`, `client.go` (pacing, retry), `enrich.go` (`Lookup`, `Change.Apply`, `Save`, `Due`) |
| `app/internal/lyrics/lrclib.go` | `Lookup` and `Answer`: synced lyrics and whether the song has words |
| `app/internal/library/library.go`, `features.go`, `filter.go` | `Track` and `Features`; `UpdateTrack` under a file lock (`.lock` in the library); `Retag`, `SetDescription`, `IsInstrumental`; `Filter` and `Query` |
| `app/internal/library/history.go` | `stats.json` and `history.jsonl`: append, counters, trimming, rebuilding |
| `app/internal/server/server.go` | Recording outcomes as songs end or change; the enrich pass beside the analysis pass; `from` on requests |
| `app/internal/fetch/fetch.go` | The longer print template and storing album, year and genres |
| `app/internal/mcp/server.go` | Filters on `list_songs`, metadata in results, `like_song`, `tag_songs`, `list_tags`, `describe_song`, the instructions |
| `app/internal/cli/meta.go`, `config.go` | `list` filters and `--long`, `tag`, `like`, `dislike`, `describe`, `enrich`, `config` |
| `app/internal/tui/settings.go` | `f`/`F`, `t`, `♥` in the list, the playing song's tags on the stage, the [settings](settings.md) modal |
| `app/internal/tui/info.go` | `m`: a box with everything known about the selected song, or the playing one when no song is selected (sound, words and lyrics, genres, moods, tags, like, listens, note, file). `f`/`F` like the song shown and `t` edits its tags in place; `w` turns the box to the playing song and back, leaving the cursor. The title says `Selected song` or `Playing song`, or `Song info` once the song shown is neither |

## Testing

- `analysis`: tempo from generated click tracks at 75, 90 and 128 BPM (within 2); brightness of a low sine below a
  high one; energy of a quiet slow track below a loud busy one; key from generated C major and A minor
  progressions; intro and LRA.
- `enrich`: MusicBrainz and Last.fm against `httptest` servers: the earliest close match over a longer one, a
  later remaster and a disambiguated version; the artist's genres when no recording matches; a 503 retried once;
  failing only when nothing answered; mood words sorted from genres; the User-Agent carries no more than the
  contact.
- `library`: `UpdateTrack` racing 20 writers; each filter against a small library; the skip line; counters
  counted once as listens happen and rebuilt from history when missing; settings defaults, environment and mode.
- `server`: outcomes recorded as `full`, `skip` and `partial` with the right `by`; enrich only while stopped,
  with fakes for the fetchers.
- `mcp`: the new tools, filters passed through, `from: agent` on every playback request.

## Out of scope

- Spotify's audio features (energy, valence, danceability): Spotify closed them to new apps in November 2024.
- AcousticBrainz: shut down in 2022.
- Recommending songs that are not in the library, and any model running inside encore. The agent is the model.
- Sharing history or stats anywhere off the machine.
