# Similar songs

Finds songs like one that the library lacks, to download.

## Where the songs come from

The radio YouTube Music builds from one song, listed by `yt-dlp` without opening each video.

A song with no YouTube video (imported from disk, from another site, or since taken down) is searched for
first, by its cleaned artist and title, and that video starts the radio.

It runs only when asked, never in the background, and is bounded in calls and time.

**What is sent:** the video ID to YouTube, or the artist and title for a song searched by name. Nothing else.

### The saved radio

An answer is reused for a week, so asking again sends nothing. An empty one is not saved, nor one whose song
was deleted or renamed meanwhile. Rename drops it, because a corrected name may find another video.

## The list

Videos name songs loosely, so names are read from title and uploader. A trailing part that names a version
(live, remix, remaster) stays in the title rather than being read as a song name. A ` - Topic` channel is
YouTube's own page for an artist, so it is always the artist.

Songs already in the library are matched ignoring case, spacing and YouTube noise, and never downloaded again.
Marks are made on every lookup, also from a saved radio.

## The player

The lookup runs off the UI loop. If another box opened meanwhile, the list waits to be asked for again rather
than taking over the screen. One song failing to download does not stop the rest.

## Errors

A failed lookup says what failed. Nothing is queued, downloaded or saved.
