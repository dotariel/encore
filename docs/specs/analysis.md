# Song analysis: loudness leveling and the song outline

Songs come from YouTube, SoundCloud, Bandcamp and leaf's cache, mastered years apart, so one song can
be twice as loud as the next. And the stage's progress bar is a flat line where a
shaped one would show what is coming: the quiet intro, the drop, the long fade. Both need the same thing: one pass over
the decoded audio of each song. This spec covers that pass and its two uses.

## The analysis pass

`app/internal/analysis` runs one ffmpeg per song and reads two results from it:

```
ffmpeg -nostdin -hide_banner -i <id>.m4a -filter_complex \
  "asplit=2[l][o];[l]ebur128=peak=sample:framelog=quiet[lo];[o]aresample=8000,pan=mono|c0=0.5*c0+0.5*c1[oo]" \
  -map "[lo]" -f null - -map "[oo]" -f s16le pipe:1
```

- **Loudness:** `ebur128` prints a summary on stderr with the integrated loudness (`I: -9.2 LUFS`) and
  the sample peak (`Peak: 2.3 dBFS`). `loudnorm` measures the same integrated loudness but upsamples to
  192 kHz for true peak and runs about twenty times slower: 8 seconds against 0.4 for a 4-minute song.
- **Outline:** the mono 8 kHz PCM on stdout, cut into `outlineBuckets` (512) equal spans; each bucket is
  the RMS of its span, scaled so the loudest bucket is 255, stored as one byte.
- A 4-minute song takes about 0.4 seconds on an M-series Mac; the pass is bound by ffmpeg, not by Go.

### Results, stored beside the song

| Result | Where | Shape |
|---|---|---|
| Gain | `gain` in `<id>.json` | dB, one decimal. Absent means not analyzed yet. |
| Outline | `<id>.outline` | 512 bytes, one per bucket, 0 to 255. |

`gain` is `-14 - I` (-14 LUFS is what streaming services level to), then capped so the peak stays under
-1 dBFS (`min(gain, -1 - peak)`) and clamped to -12..+12 dB. A song too quiet or short to measure (`I`
at -70 LUFS, ebur128's floor) gets a gain of 0 and an outline of zeros, so it is not analyzed again.

`library.Track` gains `Gain *float64 \`json:"gain,omitempty"\``. `library.Delete` removes
`<id>.outline` with the song, and `library.Import` analyzes nothing: imported songs are picked up by
the background pass below.

### When songs are analyzed

- **After `add`:** `fetch.Fetcher` analyzes the new file before it returns, so a song is leveled the
  first time it plays. This adds under a second to an add that already takes several. A failure is
  left for the background pass.
- **Everything else, in the background:** the [server](server.md) analyzes songs that have no `gain`,
  one every 2 seconds, only while stopped (not while paused). A song that fails is logged and skipped
  until the server restarts. Each one bumps
  the state's `library` count, so an open TUI re-reads the song and picks up its outline.
- **On demand:** `encore analyze [--all]` analyzes every song without a `gain`, or every song with
  `--all`, printing one line per song. It runs in the foreground and does not need the server.

Version 2 of the pass also measures tempo, energy, brightness, loudness range, key and intro from the same PCM, and
records them in `analysis` in `<id>.json`: see [song-metadata.md](song-metadata.md). The background pass takes songs
with no gain and songs measured by an older version.

## Leveling

- The player applies the gain in the same ffmpeg that decodes: `decodeArgs` adds `-af volume=<gain>dB`
  when the track has a `gain` and leveling is on.
- **On by default.** `N` (normalize) in the TUI toggles it, saved as `level` in `settings.json`; the server reads
  the setting when a song starts, so a toggle takes effect at the next song or seek. The stage's
  transport line shows `level` beside `shuffle` when it is on.
- Volume stays a separate control on top of the gain. The visualizer's samples are taken before the
  volume but after the gain.

## The song outline (the waveform seek bar)

- The stage's progress bar becomes the outline when the song has one: each column of the bar is the
  loudest bucket under it, drawn with `▁▂▃▄▅▆▇█`, in the theme's accent color up to the playhead and in
  its line color after. A song with no outline yet keeps the flat bar.
- The bar is one row high, as wide as now (up to 96 columns). The elapsed and remaining times stay
  under it.
- The TUI reads `<id>.outline` from the library itself when the song changes; no protocol change.

## Code

| Path | What it holds |
|---|---|
| `app/internal/analysis/analysis.go` | `Analyze(ctx, path) (Result, error)`: runs the pass and parses both outputs. `Result{Gain, Outline}`, `Gain`, `Outline`. |
| `app/internal/library/library.go`, `sidecar.go` | `Track.Gain`; `SaveAnalysis(id, gain, outline)`, `Outline(id)`; sidecars removed on delete. |
| `app/internal/library/settings.go` | `Level`, read through `LevelOn()`. |
| `app/internal/server/server.go` | `Server.Analyze` and the background pass, `analyzeWhileStopped`. |
| `app/internal/fetch/fetch.go` | `Fetcher.Analyze`, run after a download. |
| `app/internal/player/player.go` | `Play(path, duration, gain)`; `decodeArgs` with the volume filter. |
| `app/internal/tui/view.go` | `outlineBar`. |
| `app/internal/cli/server.go` | `encore analyze [--all]`. |

## Testing

- `analysis`: parsing ebur128's summary, the gain cap, clamp and silence, bucketing PCM into the outline,
  ffmpeg's error; one test runs the real ffmpeg on a generated tone and is skipped without it.
- `player`: `decodeArgs` with and without a gain.
- `server`: the background pass analyzes each song without a gain once, and a song plays at its gain
  with leveling on and at 0 with it off, with `Analyze` swapped for a fake.
- `fetch`: a new song is analyzed before `Fetch` returns.
- `tui`: the outline bar replaces the flat one once a song has an outline; `N` toggles leveling.
- `cli`: `analyze` measures what lacks a gain, reports a failure per song and tells the server.

## Out of scope

- ReplayGain tags in files, album gain, or EQ.
- Clicking the bar to seek; the TUI has no mouse support.
