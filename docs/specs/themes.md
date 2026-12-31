# Themes

A theme is a JSON file of colors, named by its file name. The format, for people writing one, is in
[`app/internal/tui/themes/README.md`](../../app/internal/tui/themes/README.md).

## Loading

- Built-in themes are compiled in from `app/internal/tui/themes/*.json`. The person's are read from
  `ENCORE_THEMES`, else `~/.encore/themes`; a missing folder has none.
- Order in the picker: `encore`, `encore-light`, the other built-ins by name, the person's by name,
  `terminal`.
- A person's theme named like a built-in takes its place in the list.
- The player reads the files when it opens; an edit shows the next time. `encore config theme` reads them
  each time.
- A saved theme that no longer exists shows as `encore`.

## Errors

A file that cannot be used (bad JSON, unknown field, wrong or missing color) is left out; a built-in it
would have replaced stays. The player shows the first such problem when it opens, and `encore config theme`
lists them all when it rejects a name.
