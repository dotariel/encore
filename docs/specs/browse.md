# Browsing the library

As a library grows past a screenful, `tab` shows a part of it: a **view** (liked, an artist, a decade). A view
is a source like a playlist, so it can be filtered and played.

- Empty rows and kinds are left out, so the browser only offers what the library can answer.
- `not:` tags are not listed: they say where a song doesn't belong.
- Views are written with an `@`, which playlist names can't start with, so the two never collide.
- The server resolves a view with the same code as the list, so the queue matches the screen. The queue is
  fixed once made, even for Most played.
