# Themes

A theme is a JSON file of colors. Its file name is the theme's name: `ocean.json` is `ocean`. The files in
this folder are built into encore.

## Add your own

1. Make the folder `~/.encore/themes` (or set `ENCORE_THEMES` to another one).
2. Save a file there, such as `ocean.json`:

   ```json
   {
     "bg": "#0b1622",
     "fg": "#e3eef7",
     "muted": "#7f95a8",
     "key": "#4fd1c5",
     "accent": "#3ea6ff",
     "violet": "#8f7cf7",
     "amber": "#f6c453"
   }
   ```

3. Restart the player and press `T` to preview and choose it, or run `encore config theme ocean`.

No rebuild is needed. A theme named like a built-in one, such as `dark.json`, replaces it.

## Colors

| Field | Colors |
|---|---|
| `bg`, `fg` | the background and the text. Leave out both to keep the terminal's own. |
| `muted` | secondary text |
| `key` | key hints and the cursor |
| `accent`, `violet` | the two ends of the spectrum |
| `amber` | the spectrum's peaks and messages |

A color is `#rrggbb`, or an ANSI color number from `"0"` to `"255"` written as a string.

These are worked out from the colors above, and you can set any of them yourself:

| Field | Colors | When left out |
|---|---|---|
| `faint` | tags and the faintest text | `muted`, faded toward `bg` |
| `line` | box borders and dividers | `muted`, faded further |
| `reflection` | three colors for the spectrum's reflection, nearest first | mixes of `accent` and `violet`, faded |
| `gradient_from`, `gradient_to` | the spectrum's gradient, `#rrggbb` only | `accent` and `violet` |

Fading needs `bg`, `muted`, `accent` and `violet` as `#rrggbb`. Without that, set `faint`, `line`,
`reflection`, `gradient_from` and `gradient_to` yourself, as [`terminal.json`](terminal.json) does.

## If a theme does not show up

encore leaves out a file it cannot use and keeps running. The player says why when it opens. An unknown field,
a color in the wrong form and a missing color are the usual causes.

## Add a built-in theme

Put the file in this folder, `app/internal/tui/themes/`, run `make test`, and open a pull request.
