# Song analysis: loudness leveling and the song outline

Songs are mastered years apart, so one can be twice as loud as the next. And a flat progress bar hides what is
coming: the quiet intro, the drop, the long fade. Both need one pass over each song's decoded audio.

## The analysis pass

One ffmpeg run per song gives both loudness and the outline; the pass is bound by ffmpeg, not by Go.

`ebur128` is used over `loudnorm`: it measures the same integrated loudness, but `loudnorm` upsamples for true
peak and runs about twenty times slower (8 seconds against 0.4 for a 4-minute song).

- Gain levels to -14 LUFS, which is what streaming services level to, and is capped so the peak does not clip.
- A song too quiet to measure still gets a gain (0), so it is not analyzed again.
- A new song is analyzed before `add` returns, so it is level the first time it plays. A failure there is left
  to the background pass.
- The background pass runs only while stopped, not while paused.

## Leveling

The gain is applied by the same ffmpeg that decodes, so volume stays a separate control on top of it. A
toggle takes effect at the next song or seek.

## Out of scope

- ReplayGain tags in files, album gain, or EQ.
- Clicking the bar to seek; the TUI has no mouse support.
