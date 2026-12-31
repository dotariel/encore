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

Facts about a song live in its `.json`. Counters and listens go in their own files, because they change on every
play and only the server writes them, so a song's `.json` is never rewritten while a client edits its tags.

## 1. Audio features

The [analysis pass](analysis.md) already decodes every song once, so the features are computed from the same
samples in Go, with no new tools. A newer version of the pass re-measures old songs, so a new feature reaches
the whole library without a command.

Each measure is a rough guide, and that is fine for the job: telling 90 BPM from 140, a whisper from a wall of
sound. The spec does not promise musicologist-grade keys; `key_confidence` lets the agent ignore a weak one.
Tempo can land an octave off (a 157 BPM song read as 79), the usual failure of beat tracking.

Energy was first specified as onsets a second; measured on a real library it came out near 4 a second for every
song, ballads included, so it was replaced by three parts an agent can reason about. On that library a ballad
reads 0.12 and dance tracks 0.6 to 0.7.

### Instrumental

LRCLIB answers it, and a song it has never heard of stays unknown. An `instrumental` or `vocals` tag overrides
it, for when a person or agent knows better.

## 2. Fetched metadata

### At download and import

yt-dlp and a file's own tags already know album, year and genre, so they are kept. YouTube's categories are
dropped as noise.

### The enrich pass

For songs that never went through that, and for moods. It is **off until the person turns it on**, because
**it sends each song's artist, title and length to outside services**: LRCLIB, MusicBrainz, and Last.fm only
when a key is set. Last.fm is there because it carries moods MusicBrainz rarely has. `encore enrich` runs it
in the foreground even when the background pass is off: running it is the person asking.

Requests carry the User-Agent `encore/<version>` and nothing about the person. MusicBrainz asks for contact
details, so the contact setting is appended when the person sets it.

MusicBrainz matching is strict: a close score and length, no disambiguation (which marks versions, not the
song), and the earliest release, since later ones are remasters and reissues. Without a match only the
artist's genres are used and no year, since no year is better than a remaster's. It allows one request a
second, which the pass respects.

## 3. Listening history

The server knows every start and end, so it writes them. A song left late counts as `partial`, not `skip`:
that says "not now" more than "not this", and shouldn't teach the agent a dislike. Counters can be rebuilt
from the history.

## 4. Likes, tags and descriptions

- A dislike means "don't pick this for me": lists leave the song out, and the person can still play it.
- Tags mostly name an activity. An avoid tag, `not:<tag>`, keeps a song away from that activity and leaves it
  fine for everything else.
- The description says what a name can't ("starts quiet, huge chorus at 1:10").
- Edits are made under a lock, so two clients tagging at once lose nothing.

## Out of scope

- Spotify's audio features (energy, valence, danceability): Spotify closed them to new apps in November 2024.
- AcousticBrainz: shut down in 2022.
- Recommending songs that are not in the library, and any model running inside encore. The agent is the model.
- Sharing history or stats anywhere off the machine.
