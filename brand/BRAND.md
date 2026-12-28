# encore: brand and identity

> **Turn your agents into your DJ.**
> This file, [`tokens.json`](./tokens.json) and [`assets/`](./assets) are the source of truth for the encore
> identity. Open [`preview.html`](./preview.html) to see it all in one place.

## At a glance

| | |
|---|---|
| Name | `encore`, always lowercase, one word |
| Tagline | Turn your agents into your DJ. |
| Positioning | The music player that makes the agents you work with your DJ |
| Mark | *Spectrum*: five bars, the middle one lit, with the reflection the player draws |
| Brand pair | `ink` (the bars, the stage) + `amber` (the light on them) |
| Type | IBM Plex Sans + IBM Plex Mono (OFL-1.1), the same faces as deepspan and forge |
| Wordmark | Plex Sans SemiBold (600), tracking -0.035em, two-tone `en`·`core` |

## 1. Name and usage

- Written `encore`, lowercase, one word. Never `Encore`, `ENCORE` or `encore-player`. (Go code and env vars
  follow their own rules: `ENCORE_LIBRARY` is fine.)
- The wordmark splits in two colors at the seam between **n** and **c**: `en` in ink, `core` in amber. Same face
  and weight for both, color alone carries the split. "core" is the part that comes back, the way the lit bar is
  the one that stands out.
- Tagline: *Turn your agents into your DJ.* Use it whole. The DJ is your agent, not encore: encore is what
  makes it one.

## 2. Positioning

encore turns the agents a person already works with into their DJ. The agent, such as Claude Code, is the DJ:
it gets the controls through MCP and picks, plays, queues, skips and turns the music down while it works on
something else, learning what the person likes as it goes. encore is the decks and the record crate; the person
listens and watches the player. Everything about encore follows from that:

- **It plays in the background.** The music outlives the window and the agent's session, so an agent can start
  it and move on.
- **It answers in facts.** Every tool returns JSON: what is playing, where, what is queued next.
- **The person stays in charge.** Their agent client asks before each call unless they allow it, and the player
  shows everything the agent did.

How to talk about it:

- The agent is the DJ, never encore. Say "your agent picks the music", not "encore picks the music" or "encore
  is your DJ".
- Lead with what the agent does with the music, in a sentence a person would say to their agent: "put on
  something to focus to", "turn it down, I'm on a call", "queue Danger Zone for when the deploy finishes".
- Name the agent plainly ("your agent", "Claude Code"). No robot or AI imagery, no "smart", "intelligent" or
  "AI-powered".
- Music words are fine where they are literal (queue, track, set, encore). Don't stretch the DJ metaphor past
  the tagline.

## 3. Logo

### The mark: *Spectrum*

Five bars at rest heights 26, 44, 62, 40 and 52 in a 100-unit box. The middle and tallest bar is amber; the others
are ink. The lit bar is the track the agent picked: one choice, made for you, standing out from the rest. Each bar is mirrored below the baseline at 28% height and 28% opacity, exactly as the player's spectrum
draws its reflection, so the mark and the app look like each other.

| File | Use |
|---|---|
| [`mark.svg`](./assets/mark.svg) | Full color on light grounds |
| [`mark-reversed.svg`](./assets/mark-reversed.svg) | Off-white bars and bright amber on dark grounds |
| [`mark-mono.svg`](./assets/mark-mono.svg) | One ink (`currentColor`), for print, embossing and one-color places |
| [`favicon.svg`](./assets/favicon.svg) | 32 px and below: three thicker bars on the dark tile, no reflection, so they never run together |

Clear space is one bar width (11 units) on every side. Below 32 px always use the favicon.

### Wordmark and lockups

- [`wordmark.svg`](./assets/wordmark.svg), [`wordmark-dark.svg`](./assets/wordmark-dark.svg): Plex Sans SemiBold,
  outlined to paths, so they render the same everywhere with no font installed.
- [`lockup-horizontal.svg`](./assets/lockup-horizontal.svg) and
  [`lockup-horizontal-dark.svg`](./assets/lockup-horizontal-dark.svg): mark then wordmark, for README headers.
  The wordmark sits on the bars' baseline, and its x-height is half the tallest bar.
- [`lockup-stacked.svg`](./assets/lockup-stacked.svg): mark over wordmark, for square spots.
- [`banner.svg`](./assets/banner.svg): the dark lockup on its own rounded stage, for the README. One image that
  reads on light and dark pages, since GitHub does not resolve a relative `<picture>` `srcset` in a private repo.
- In the terminal player, where no SVG can draw, the top of the song list carries the name and the tagline:
  `encore` in bold, `en` in the theme's text color and `core` in its accent, then *Turn your agents into your DJ.*
  in the accent, then a blank row before the list. The accent is amber in the `encore` themes. The `stack` theme
  draws the tagline in its second accent, purple. With the list hidden, both move to the stage's top-left corner.
- The player's default theme, `encore`, is the Stage palette on its dark ground (`#0F0C09`, ink `#F4EEE6`, amber
  `#F59E0B` for keys, the cursor, progress and the spectrum's low end, pale amber `#FDE68A` at its high end and
  for peak caps). `encore-light` is the same on the light ground, with `amber-text` `#B45309` for keys.
- App icon: [`icon-dark.svg`](./assets/icon-dark.svg) (primary) and [`icon-light.svg`](./assets/icon-light.svg),
  with rasterized `favicon-16.png`, `favicon-32.png`, `icon-512.png`, and `mark-512.png` and
  `mark-reversed-512.png` (copied into `app/internal/mediakeys` as the Now Playing fallback artwork).

## 4. Color: *Stage*

Ink is the dark stage, amber the light on it. Warm where deepspan is cool blue, so the family sits together without
looking alike. All values live in [`tokens.json`](./tokens.json).

| Token | Light | Dark | Role |
|---|---|---|---|
| `ink` | `#1C1714` | `#F4EEE6` | bars, `en`, text |
| `amber` | `#D97706` | `#F59E0B` | the lit bar, the one accent |
| `amber-text` | `#B45309` | `#F59E0B` | amber as text and in the wordmark on light grounds |
| `ground` | `#FAF7F2` | `#0F0C09` | page background |
| `surface` | `#FFFFFF` | `#1A1511` | cards |
| `muted` | `#6B5F52` | `#A89B8C` | captions, secondary text |
| `hairline` | `#E8E0D4` | `#2A231C` | borders |

- On dark grounds ink inverts to warm off-white, never near-black, and amber brightens one step.
- Neutrals lean warm, toward the amber. No default greys.
- Amber is the only accent. Status colors (ok, warning, error) are separate and never stand in for it.

### Contrast

- Ink on ground is about 16:1 in both themes.
- `amber` `#D97706` on white is about 3.2:1: fine for the mark, large type and UI accents, not for small text.
  Small amber text on light grounds uses `amber-text` `#B45309`, about 5.0:1 (AA). That is also why the
  wordmark's `core` is `#B45309` on light.
- On dark, `#F59E0B` on `#0F0C09` is about 9.1:1, and `#B45309` on the light ground about 4.7:1, still AA.
- The mark never depends on color alone: the lit bar is also the tallest.

## 5. Typography

| Role | Face | Weights | Stack |
|---|---|---|---|
| Sans (wordmark, body, UI) | IBM Plex Sans | 400, 600 | `"IBM Plex Sans", system-ui, -apple-system, sans-serif` |
| Mono (CLI examples, code, labels) | IBM Plex Mono | 400 | `"IBM Plex Mono", ui-monospace, "SF Mono", Menlo, monospace` |

Both are OFL-1.1 and bundled in [`fonts/`](./fonts). In the terminal encore uses the person's own font and controls
only color; the player's themes are its terminal palette, and `tokens.json` → `ansi` maps the brand onto ANSI
colors for anything plain-text.

## 6. Package

```
brand/
├─ BRAND.md          # this file
├─ tokens.json       # color, type, radius, ansi
├─ preview.html      # the identity sheet; open it in a browser
├─ fonts/            # Plex woff2 and the OFL license
├─ tools/build.py    # rebuilds every asset from the geometry and tokens
└─ assets/           # mark, wordmark, lockups, banner, icons, favicons (SVG and PNG)
```

Rebuild after changing a color in `tokens.json` or the geometry in `tools/build.py`:

```
pip install fonttools brotli
python3 brand/tools/build.py      # PNGs need rsvg-convert: brew install librsvg
```

## 7. Do and don't

Do:
- Use the outlined SVGs for anything shipped.
- Keep the amber bar in the middle and the tallest.
- Use `mark-reversed.svg` or the dark lockup on dark grounds, and `favicon.svg` at 32 px and below.

Don't:
- Recolor the bars, light a different bar, or add bars.
- Drop the reflection from the full mark (only the favicon goes without).
- Set small text in `amber` `#D97706` on light grounds.
- Re-space or re-weight the wordmark by hand; change `tools/build.py` and rebuild.
- Add a second accent hue.

## 8. Decision record

- **Name, `encore`.** After leaf-audio and tapedeck. Chosen from musical nouns for being a real word, short to
  type and about what the player does: the music comes back, including after you close the window, and an agent
  can call for one more.
- **Positioning, your agents as your DJ.** encore started as a terminal player. Once the background server and
  the MCP tools existed, the player that agents can drive while they work was the part no other player had, so
  the brand leads with it. The first tagline, "Your agents' DJ.", read as encore being the DJ; the DJ is the
  agent, and encore is what turns it into one, so it became "Turn your agents into your DJ." Chosen over "Music
  your agents can play" (literal but flat), "A soundtrack for agents at work" and "Let your agents pick the
  music" (both longer).
- **Mark, *Spectrum*.** Chosen over *Replay disc* (a record with a returning arrow), *Curtain call* (a spotlight on
  a note) and *Waveform loop* (the song's outline as a ring). The bars are what you see in the player, and the
  reflection makes them encore's rather than any equalizer's.
- **Palette, *Stage*.** Chosen over periwinkle (the player's deck-dark theme, too close to deepspan's blue) and
  synthwave pink and cyan (loud, and least like the family). Warm ink and amber reads as a lit stage.
- **Type, IBM Plex.** Shared with deepspan and forge on purpose, so the three read as one family.
