# Song metadata: what an agent picks by

Status: design, not built. When it lands, this becomes a durable spec, and [analysis.md](analysis.md) and
[mcp.md](mcp.md) take in the parts that change them.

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
| `bpm`, `bpm_confidence` | Onset strength (positive spectral flux over 32 ms frames), autocorrelated over lags for 60 to 190 BPM; the peak wins, halved or doubled into 70 to 160 when that peak is near as strong | whole BPM; confidence 0 to 1 is the peak over the mean |
| `energy` | Onsets per second mapped onto 0 to 1 (0.5/s is 0, 4/s is 1), averaged with `brightness` | 0 to 1 |
| `brightness` | Mean spectral centroid, scaled so 300 Hz is 0 and 2.5 kHz is 1 | 0 to 1 |
| `key`, `mode`, `key_confidence` | A chromagram (FFT bins from 65 Hz to 2 kHz folded into 12 pitch classes) summed over the song and correlated with the Krumhansl-Schmuckler major and minor profiles in all 12 keys | `C` to `B`, `major` or `minor`; key and mode are left out when the best correlation is under 0.5 |
| `intro` | Seconds until the outline first reaches half its peak | seconds |

`analysis.v` is 2. The server's background pass, which today measures songs with no `gain`, also takes songs
whose `analysis.v` is under the current version, so a new feature reaches the whole library without a
command. `encore analyze` does the same in the foreground; `--all` redoes every song.

Each measure is a rough guide, and that is fine for the job: telling 90 BPM from 140, a whisper from a wall of
sound. The spec does not promise musicologist-grade keys; `key_confidence` lets the agent ignore a weak one.

### Instrumental

`analysis.instrumental` is `true` when LRCLIB marks the song instrumental, `false` when LRCLIB has lyrics
for it, synced or plain, and absent when LRCLIB has never heard of it. The enrich pass asks; the TUI's lyrics
lookup, which already sees the same answer, records it too. A person or agent who knows better tags the song
`instrumental` or `vocals`, and the tag wins (`list_songs` reads it so).

## 2. Fetched metadata

### At download

yt-dlp already knows the album, the release year and YouTube's genre for a YouTube Music song, and `add`
throws them away. Its print template grows to `%(.{id,title,uploader,artist,track,duration,album,release_year,
upload_date,genre,categories,tags})j`, and `add` stores `album`, `year` (`release_year`, else the year of
`upload_date`) and `genres` (`genre` split on commas, lowercased; YouTube's `categories` such as "Music" are
dropped as noise).

### The enrich pass

For songs that never went through that (imported files, older downloads), and for moods, the server can run an
enrich pass in the background, like the analysis pass: one song at a time, only while stopped, and only
songs whose `enriched` stamp is missing or older than 90 days. It is **off until the person turns it on**,
because it sends each song's artist, title and length to outside services. The [settings](settings.md) modal
(`,` in the player) and `encore config enrich on` turn it on; so does `encore enrich --on`. It asks:

1. **LRCLIB** for the instrumental flag (and caches the lyrics it gets, as the TUI does).
2. **MusicBrainz** (free, no key): a recording search on the cleaned artist and title
   ([lyrics.md](lyrics.md) has the cleaning), taking the first result whose length is within 5 seconds and
   score is 90 or more. From it: the first release's year and album when the song has none, and the
   recording's and artist's top genres and tags, lowercased. MusicBrainz allows one request a second; the
   pass waits that long between calls.
3. **Last.fm**, only when a key is set, in the settings modal or `ENCORE_LASTFM_KEY`: `track.getTopTags`, keeping tags used at least 10
   times. These carry moods ("chill", "melancholic", "upbeat") that MusicBrainz rarely has.

Tags from both go into `moods` when they are on a fixed list of mood words (calm, chill, dark, dreamy,
energetic, happy, melancholic, mellow, sad, upbeat, uplifting, aggressive, romantic, relaxing, intense,
atmospheric, ...: kept in `internal/enrich/moods.go`) and into `genres` otherwise, at most 8 of each.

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
- The protocol's `play`, `play_list`, `next`, `previous` and `enqueue` requests gain `by`; clients set it, and
  the server takes `person` when it is missing. The MCP server always sends `agent`.

## 4. Likes, tags and descriptions

- **`liked`**: `true`, `false` (the person dislikes it) or absent. A disliked song means "don't pick this for
  me": `list_songs` leaves it out unless asked for `liked: false`, and the person can still play it by hand. The TUI's `f` toggles like, `F` dislike;
  the list marks liked songs with `♥`. CLI: `encore like <song>`, `encore like --off <song>`,
  `encore dislike <song>`. MCP: `like_song {song, liked}` where `liked` may be null to clear it.
- **`tags`**: lowercase, words joined with `-`, at most 20 a song. The TUI's `t` opens a prompt for the selected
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
| `tags`, `any_tags`, `not_tags` | has all, has one of, has none of |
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

And two habits: after the person reacts ("love this", "not now", a skip it sees in `now_playing`), record it
with `like_song` or `tag_songs`; and prefer songs tagged for the task over guessing from features, so the
library gets better at each kind of work.

## Code

| Path | What it holds |
|---|---|
| `internal/analysis/features.go` | Onsets, tempo, centroid, chroma and key from the outline's PCM |
| `internal/analysis/analysis.go` | `Result` gains `Features`; `Version = 2`; LRA from the ebur128 summary |
| `internal/enrich/` | `musicbrainz.go`, `lastfm.go`, `moods.go`, `enrich.go` (one song's pass) |
| `internal/library/library.go` | `Track` gains the fields above; `UpdateTrack`; `Filter` and its options |
| `internal/library/history.go` | `stats.json` and `history.jsonl`: append, counters, trimming, rebuilding |
| `internal/server/server.go` | Recording outcomes as songs end or change; the enrich pass beside the analysis pass; `by` on requests |
| `internal/fetch/fetch.go` | The longer print template and storing album, year and genres |
| `internal/mcp/server.go` | Filters on `list_songs`, metadata in results, `like_song`, `tag_songs`, `list_tags`, `describe_song`, the instructions |
| `internal/cli/` | `list` filters, `tag`, `like`, `dislike`, `describe`, `enrich` |
| `internal/tui/` | `f`/`F`, `t`, `♥` in the list, the playing song's tags on the stage |

## Testing

- `analysis`: tempo from a generated click track at 90 and 128 BPM (within 2); brightness of a low sine below a
  high one; key from a generated C major and A minor triad sequence; energy rising with onset rate.
- `enrich`: MusicBrainz and Last.fm against `httptest` servers: a good match, a match too far off in length,
  no match, a 503 retried once after a second, mood words sorted from genres; the User-Agent carries no more
  than `ENCORE_CONTACT`.
- `library`: `UpdateTrack` racing two writers; each filter against a small library; history trimming and
  counters rebuilt from history.
- `server`: outcomes recorded as `full`, `skip` and `partial` with the right `by`; enrich only while stopped,
  with fakes for the fetchers.
- `mcp`: the new tools, filters passed through, `by: agent` on every playback request.

## Out of scope

- Spotify's audio features (energy, valence, danceability): Spotify closed them to new apps in November 2024.
- AcousticBrainz: shut down in 2022.
- Recommending songs that are not in the library, and any model running inside encore. The agent is the model.
- Sharing history or stats anywhere off the machine.
