// Package mcp serves encore's library and playback as MCP tools over stdio. Library tools
// work on the files; playback tools go through the playback server.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"encore/internal/client"
	"encore/internal/fetch"
	"encore/internal/library"
	"encore/internal/lyrics"
	"encore/internal/protocol"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxMatches caps the songs an ambiguous reference lists back.
const maxMatches = 10

// progressEvery is how often add_song reports that yt-dlp is still working.
var progressEvery = 5 * time.Second

type Fetcher interface {
	Fetch(ctx context.Context, input string) (library.Track, error)
	Import(ctx context.Context, path string, each func(fetch.Imported)) error
}

// Player is the playback server, through internal/client.
type Player interface {
	Do(req protocol.Request, start bool) (protocol.Reply, error)
}

// SimilarFinder looks up songs like one in the library; fetch.Finder does.
type SimilarFinder interface {
	Similar(ctx context.Context, seed library.Track, tracks []library.Track, limit int) ([]fetch.Candidate, error)
}

type tools struct {
	lib, leaf *library.Library
	fetcher   Fetcher
	player    Player
	lyrics    lyrics.Looker
	similar   SimilarFinder
}

type SimilarSong struct {
	Artist    string `json:"artist"`
	Title     string `json:"title"`
	Reason    string `json:"reason,omitempty"`
	InLibrary bool   `json:"in_library"`
	ID        string `json:"id,omitempty"`
	Fetch     string `json:"fetch"`
}

type SimilarSongs struct {
	Seed  string        `json:"seed"`
	Songs []SimilarSong `json:"songs"`
}

type Song struct {
	N           int               `json:"n"`
	ID          string            `json:"id"`
	Artist      string            `json:"artist"`
	Title       string            `json:"title"`
	Duration    float64           `json:"duration"`
	Album       string            `json:"album,omitempty"`
	Year        int               `json:"year,omitempty"`
	Genres      []string          `json:"genres,omitempty"`
	Moods       []string          `json:"moods,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Description string            `json:"description,omitempty"`
	Shelf       string            `json:"shelf,omitempty"`
	Liked       *bool             `json:"liked,omitempty"`
	Sound       *library.Features `json:"sound,omitempty"`
	Listens     *library.Stat     `json:"listens,omitempty"`
}

type Songs struct {
	Songs []Song `json:"songs"`
}

type Lyrics struct {
	Song   string `json:"song"`
	Lyrics string `json:"lyrics"`
	// Timed says whether lyrics carries [mm:ss.xx] timings.
	Timed bool `json:"timed"`
}

type TagCount struct {
	Tag   string `json:"tag"`
	Songs int    `json:"songs"`
}

type Tags struct {
	Tags []TagCount `json:"tags"`
}

// NowPlaying is the server's state with what the library knows of the song. The state's
// fields are spelled out: the SDK's output schema does not flatten an embedded struct.
type NowPlaying struct {
	State    string         `json:"state"`
	Song     *protocol.Song `json:"song,omitempty"`
	Position float64        `json:"position"`
	Volume   float64        `json:"volume"`
	Shuffle  bool           `json:"shuffle"`
	Loop     bool           `json:"loop"`
	Muted    bool           `json:"muted"`
	Queue    protocol.Queue `json:"queue"`
	Library  int            `json:"library"`
	Error    string         `json:"error,omitempty"`
	Info     *Song          `json:"info,omitempty"`
}

func nowPlaying(st protocol.State) NowPlaying {
	return NowPlaying{State: st.State, Song: st.Song, Position: st.Position, Volume: st.Volume, Shuffle: st.Shuffle, Loop: st.Loop, Muted: st.Muted,
		Queue: st.Queue, Library: st.Library, Error: st.Error}
}

type PlaylistSummary struct {
	Name  string `json:"name"`
	Songs int    `json:"songs"`
}

type Playlists struct {
	Playlists []PlaylistSummary `json:"playlists"`
}

type Playlist struct {
	Name  string `json:"name"`
	Songs []Song `json:"songs"`
}

type Deleted struct {
	Deleted string `json:"deleted"`
}

type Imported struct {
	Copied  int `json:"copied"`
	Skipped int `json:"skipped"`
}

type FileImport struct {
	Added   []Song       `json:"added"`
	Already []Song       `json:"already_here"`
	Skipped []FileFailed `json:"skipped"`
}

type FileFailed struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type (
	queryIn struct {
		Query               string   `json:"query,omitempty" jsonschema:"text to match against Artist - Title"`
		Tags                []string `json:"tags,omitempty" jsonschema:"songs with all of these tags"`
		AnyTags             []string `json:"any_tags,omitempty" jsonschema:"songs with at least one of these tags"`
		NotTags             []string `json:"not_tags,omitempty" jsonschema:"songs with none of these tags"`
		Genres              []string `json:"genres,omitempty" jsonschema:"songs in one of these genres"`
		Moods               []string `json:"moods,omitempty" jsonschema:"songs with one of these moods"`
		Instrumental        *bool    `json:"instrumental,omitempty" jsonschema:"true for songs without words, false for songs with them"`
		BPMMin              *float64 `json:"bpm_min,omitempty"`
		BPMMax              *float64 `json:"bpm_max,omitempty"`
		EnergyMin           *float64 `json:"energy_min,omitempty" jsonschema:"0 to 1: brightness, tempo and loudness together"`
		EnergyMax           *float64 `json:"energy_max,omitempty"`
		BrightnessMin       *float64 `json:"brightness_min,omitempty" jsonschema:"0 dark and mellow to 1 bright and airy"`
		BrightnessMax       *float64 `json:"brightness_max,omitempty"`
		LRAMax              *float64 `json:"lra_max,omitempty" jsonschema:"loudness range in LU: under 6 is even, over 12 has big builds and drops"`
		Mode                string   `json:"mode,omitempty" jsonschema:"major or minor"`
		Key                 string   `json:"key,omitempty" jsonschema:"a key name such as C or F#"`
		YearMin             int      `json:"year_min,omitempty"`
		YearMax             int      `json:"year_max,omitempty"`
		Liked               *bool    `json:"liked,omitempty" jsonschema:"true for liked songs, false for disliked ones; disliked songs are left out unless asked for"`
		SkippedWithinDays   int      `json:"skipped_within_days,omitempty" jsonschema:"leave out songs skipped in the last N days"`
		PlayedWithinDays    int      `json:"played_within_days,omitempty" jsonschema:"only songs played in the last N days"`
		NotPlayedWithinDays int      `json:"not_played_within_days,omitempty" jsonschema:"leave out songs played in the last N days"`
		Sort                string   `json:"sort,omitempty" jsonschema:"name (default), plays, last_played, energy, bpm or random"`
		Limit               int      `json:"limit,omitempty" jsonschema:"at most this many songs, 50 when unset"`
	}
	likeIn struct {
		Song  string `json:"song"`
		Liked *bool  `json:"liked" jsonschema:"true likes the song, false dislikes it (agents leave it out), null clears either"`
	}
	tagIn struct {
		Songs  []string `json:"songs" jsonschema:"songs, each a list number, an ID or text matching one song"`
		Add    []string `json:"add,omitempty" jsonschema:"tags to add, such as database-work, or not:debugging to keep the songs away from an activity"`
		Remove []string `json:"remove,omitempty"`
	}
	shelveIn struct {
		Songs []string `json:"songs" jsonschema:"songs, each a list number, an ID or text matching one song"`
		Shelf string   `json:"shelf" jsonschema:"the shelf's name, in use or new, at most 40 characters; empty leaves the songs to encore's guess"`
	}
	lyricsIn struct {
		Song    string `json:"song"`
		Synced  bool   `json:"synced,omitempty" jsonschema:"the LRC text with [mm:ss.xx] timings instead of the words alone"`
		Refresh bool   `json:"refresh,omitempty" jsonschema:"ask LRCLIB again even when lyrics are cached"`
	}
	describeIn struct {
		Song        string `json:"song"`
		Description string `json:"description" jsonschema:"one line, at most 200 characters, for what the name can't say; empty clears it"`
	}
	requestIn struct {
		Request string `json:"request" jsonschema:"search words, a YouTube, YouTube Music, SoundCloud, Bandcamp or Spotify song link, or the path of an audio file on this machine"`
	}
	pathIn struct {
		Path string `json:"path" jsonschema:"an audio file or a folder on this machine; ~ is the home directory"`
	}
	songIn struct {
		Song string `json:"song" jsonschema:"a list number, a YouTube ID, or text matching one song's Artist - Title"`
	}
	renameSongIn struct {
		Song   string `json:"song" jsonschema:"a list number, a YouTube ID, or text matching one song"`
		Artist string `json:"artist"`
		Title  string `json:"title"`
	}
	nameIn struct {
		Name string `json:"name" jsonschema:"the playlist's name, ignoring case"`
	}
	createIn struct {
		Name  string   `json:"name"`
		Songs []string `json:"songs,omitempty" jsonschema:"songs to put in it, in order, each named like the song argument of other tools"`
	}
	playlistSongIn struct {
		Name string `json:"name" jsonschema:"the playlist's name"`
		Song string `json:"song" jsonschema:"a list number, a YouTube ID, or text matching one song"`
	}
	renamePlaylistIn struct {
		Name    string `json:"name"`
		NewName string `json:"new_name"`
	}
	playIn struct {
		Song     string `json:"song,omitempty" jsonschema:"the song to play now; with a playlist or view, the song in it to start from"`
		Playlist string `json:"playlist,omitempty" jsonschema:"a playlist whose songs become the whole queue"`
		View     string `json:"view,omitempty" jsonschema:"instead of a playlist, a view of the library whose songs become the whole queue: liked, recent (added in the last 30 days), top (most played), shelf:<name>, artist:<name>, genre:<name>, tag:<name> or decade:<1980>"`
	}
	seekIn struct {
		To string   `json:"to,omitempty" jsonschema:"a place in the song: seconds (90) or minutes and seconds (1:30)"`
		By *float64 `json:"by,omitempty" jsonschema:"seconds to move, negative to go back"`
	}
	volumeIn struct {
		Percent float64 `json:"percent" jsonschema:"0 to 100"`
	}
	shuffleIn struct {
		On bool `json:"on"`
	}
	similarIn struct {
		Song  string `json:"song" jsonschema:"a list number, a YouTube ID, or text matching one song"`
		Limit int    `json:"limit,omitempty" jsonschema:"at most this many songs, 20 when unset, 50 at most"`
	}
	noIn struct{}
)

// Instructions tell an agent how to play music for a person while it works on something else.
const Instructions = `encore plays music for the person while you work: you are their DJ.
When the person talks to "DJ" or "dj" ("dj, something upbeat", "hey DJ, skip this", "DJ, what's playing?",
"ask the DJ for focus music"), they mean you, working through these tools: act on it with them, without asking
what they mean or reaching for another music app.
- Call now_playing before changing anything, so you know what is on and what is queued.
- Pick from the library first: list_songs, show_playlist. Use add_song only when they ask for something it lacks.
- Keep changes small and say what you changed in one line: "Skipped to Da Funk", "Volume down to 30%".
- "I'm on a call" or "quiet for a minute": mute, then unmute when they're back; the volume is kept.
- The queue holds only what is asked for, and the music stops when it runs out. play plays a song now (what was
  queued still follows it); enqueue adds a song to the end; play with a playlist or view replaces the queue with
  its songs. To set a mood, play a view or playlist, or pick songs with list_songs and enqueue them.
- The music keeps playing after your session ends. Use stop or pause only when asked.
- Songs are named by list number, ID or text. A name matching several songs comes back as an error listing
  them: pick one or ask, never guess.

Picking for a task: start from these list_songs filters and loosen them when too few songs come back.
- focus, deep work, reading, writing: instrumental true, lra_max 8, bpm 60 to 115, skipped_within_days 7.
  Try tags ["deep-work"] first.
- debugging, a long grind: energy 0.4 to 0.7, lra_max 8, liked songs first.
- celebrating, it worked: mode major, energy_min 0.7, liked or tagged for it.
- winding down: energy_max 0.4, bpm_max 100.
Prefer songs tagged for the task over guessing from how they sound.

Learn from the person: when they react ("love this", "not now", "too much"), or now_playing shows they skipped
what you picked, record it with like_song or tag_songs, so the next pick for that kind of work is better.

Activities: when the person ties a song to something they do ("I like this when I'm working on a database",
"this one's great for code review"), tag it with that activity.
- Call list_tags first and reuse the closest tag in use, so one activity keeps one tag: database-work, not also
  databases and db. A new tag is the activity in a few words, lowercase, joined with -.
- "Not this one when I'm debugging" is the avoid tag not:debugging. A song with it is left out whenever songs
  tagged debugging are asked for; it stays fine for everything else. Use like_song false only for "never".
- When they start that activity later ("working on the database again"), ask list_songs for its tag first and
  fall back to the task filters when too few come back. Say which songs you picked because of the tag.

Shelves: the player groups all songs by style, one shelf a song (list_songs gives each song's shelf). encore
guesses a new song's shelf. When the guess is wrong or the song is "Not shelved", move it with shelve_songs to
the closest shelf in use; make a new shelf only when the person asks for one.`

// NewServer builds the MCP server with every tool. The returned function records that the
// agent left; call it when the server stops.
func NewServer(lib, leaf *library.Library, f Fetcher, p Player, look lyrics.Looker, similar SimilarFinder, version string) (*sdk.Server, func()) {
	t := &tools{lib: lib, leaf: leaf, fetcher: f, player: p, lyrics: look, similar: similar}
	log := newAgentLog(lib)
	s := sdk.NewServer(&sdk.Implementation{Name: "encore", Version: version},
		&sdk.ServerOptions{Instructions: Instructions, InitializedHandler: log.connected})
	s.AddReceivingMiddleware(log.middleware)
	read := &sdk.ToolAnnotations{ReadOnlyHint: true}
	destructive := &sdk.ToolAnnotations{DestructiveHint: protocol.Bool(true)}

	sdk.AddTool(s, &sdk.Tool{Name: "list_songs", Description: "Find songs by text, tags, genres, moods, how they sound (instrumental, tempo, energy, brightness, loudness range, key) and how the person has reacted (liked, skipped or played lately). Each song comes with everything known about it. Disliked songs are left out unless asked for.", Annotations: read}, t.listSongs)
	sdk.AddTool(s, &sdk.Tool{Name: "like_song", Description: "Record that the person likes a song, dislikes it (agents then leave it out), or neither."}, t.likeSong)
	sdk.AddTool(s, &sdk.Tool{Name: "tag_songs", Description: "Add or remove tags on songs, such as deep-work, database-work or deploy-celebration, so the next pick for that kind of work is better. not:<tag> keeps a song away from that activity: it is left out whenever songs tagged <tag> are asked for. Call list_tags first to reuse a tag already in use."}, t.tagSongs)
	sdk.AddTool(s, &sdk.Tool{Name: "shelve_songs", Description: "Put songs on a shelf, the group each shows under in the player's list of all songs, such as Modern rock. A song is on one shelf. An empty shelf leaves the songs to encore's guess."}, t.shelveSongs)
	sdk.AddTool(s, &sdk.Tool{Name: "list_tags", Description: "Every tag in use, with how many songs carry it.", Annotations: read}, t.listTags)
	sdk.AddTool(s, &sdk.Tool{Name: "get_lyrics", Description: "A song's lyrics: the words, or with synced the LRC text with timings. Looked up on LRCLIB (sending the artist, title and length) the first time, then kept beside the song.", Annotations: &sdk.ToolAnnotations{OpenWorldHint: protocol.Bool(true)}}, t.getLyrics)
	sdk.AddTool(s, &sdk.Tool{Name: "describe_song", Description: "Set a song's one-line description, for what its name can't say."}, t.describeSong)
	sdk.AddTool(s, &sdk.Tool{Name: "add_song", Description: "Find a song with yt-dlp and save it to the library. Returns once the file is saved; can take a minute.", Annotations: &sdk.ToolAnnotations{OpenWorldHint: protocol.Bool(true)}}, t.addSong)
	sdk.AddTool(s, &sdk.Tool{Name: "similar_songs", Description: "Find songs like one in the library, from the radio YouTube Music builds from it, in YouTube's order, with a short reason when the library lacks the song and its artist is the seed's or in the library. Songs the library holds are marked in_library with their id; for the rest, pass fetch to add_song, then enqueue the song.", Annotations: &sdk.ToolAnnotations{OpenWorldHint: protocol.Bool(true)}}, t.similarSongs)
	sdk.AddTool(s, &sdk.Tool{Name: "import_files", Description: "Import an audio file, or every audio file in a folder and its subfolders, from this machine into the library. Files already in it are not added twice."}, t.importFiles)
	sdk.AddTool(s, &sdk.Tool{Name: "rename_song", Description: "Set a song's artist and title."}, t.renameSong)
	sdk.AddTool(s, &sdk.Tool{Name: "delete_song", Description: "Delete a song from the library and from every playlist.", Annotations: destructive}, t.deleteSong)
	sdk.AddTool(s, &sdk.Tool{Name: "list_playlists", Description: "List the playlists and how many songs each holds.", Annotations: read}, t.listPlaylists)
	sdk.AddTool(s, &sdk.Tool{Name: "show_playlist", Description: "Show a playlist's songs in play order.", Annotations: read}, t.showPlaylist)
	sdk.AddTool(s, &sdk.Tool{Name: "create_playlist", Description: "Create a playlist, optionally with songs. Names are unique ignoring case."}, t.createPlaylist)
	sdk.AddTool(s, &sdk.Tool{Name: "add_to_playlist", Description: "Add a song to the end of a playlist; a song already in it is not added twice."}, t.addToPlaylist)
	sdk.AddTool(s, &sdk.Tool{Name: "remove_from_playlist", Description: "Remove a song from a playlist. The song stays in the library."}, t.removeFromPlaylist)
	sdk.AddTool(s, &sdk.Tool{Name: "rename_playlist", Description: "Rename a playlist."}, t.renamePlaylist)
	sdk.AddTool(s, &sdk.Tool{Name: "delete_playlist", Description: "Delete a playlist. Its songs stay in the library.", Annotations: destructive}, t.deletePlaylist)
	sdk.AddTool(s, &sdk.Tool{Name: "import_from_leaf", Description: "Copy the songs leaf play saved into this library."}, t.importFromLeaf)

	sdk.AddTool(s, &sdk.Tool{Name: "now_playing", Description: "What is playing: the song and everything known about it, position, volume, shuffle, loop, the queue it plays from and the songs up next.", Annotations: read}, t.nowPlaying)
	sdk.AddTool(s, &sdk.Tool{Name: "play", Description: "Play a song now: it goes into the queue after the current one, and what was queued still follows. Or replace the queue with a playlist or view (liked, recent, top, one shelf, artist, genre, tag or decade) and play it from its first song, or from the song given. With none, resume the queue."}, t.play)
	sdk.AddTool(s, &sdk.Tool{Name: "pause", Description: "Pause the music."}, t.command(protocol.Pause))
	sdk.AddTool(s, &sdk.Tool{Name: "resume", Description: "Resume the music, or start the library from the top when nothing was queued."}, t.command(protocol.Resume))
	sdk.AddTool(s, &sdk.Tool{Name: "next", Description: "Play the next song in the queue."}, t.command(protocol.Next))
	sdk.AddTool(s, &sdk.Tool{Name: "previous", Description: "Play the previous song in the queue."}, t.command(protocol.Previous))
	sdk.AddTool(s, &sdk.Tool{Name: "stop", Description: "Stop the music. The queue stays for resume."}, t.command(protocol.Stop))
	sdk.AddTool(s, &sdk.Tool{Name: "enqueue", Description: "Add a song to the end of the play queue. The music stops when the queue runs out, so queue enough."}, t.enqueue)
	sdk.AddTool(s, &sdk.Tool{Name: "clear_up_next", Description: "Take every song still to come out of the play queue; the current one keeps playing."}, t.command(protocol.Dequeue))
	sdk.AddTool(s, &sdk.Tool{Name: "seek", Description: "Move to a place in the song (to) or by some seconds (by)."}, t.seek)
	sdk.AddTool(s, &sdk.Tool{Name: "set_volume", Description: "Set the volume in percent."}, t.setVolume)
	sdk.AddTool(s, &sdk.Tool{Name: "set_shuffle", Description: "Turn shuffle on or off."}, t.setShuffle)
	sdk.AddTool(s, &sdk.Tool{Name: "set_loop", Description: "Repeat the playing song each time it ends, or stop repeating it. Playing another song, next included, or stopping the music turns it off. To loop a song that isn't playing, play it first."}, t.setLoop)
	sdk.AddTool(s, &sdk.Tool{Name: "mute", Description: "Silence the music without losing the volume, or bring it back. Changing the volume also unmutes."}, t.mute)
	return s, log.Disconnected
}

func (t *tools) listSongs(_ context.Context, _ *sdk.CallToolRequest, in queryIn) (*sdk.CallToolResult, Songs, error) {
	tracks, err := t.lib.Load()
	if err != nil {
		return nil, Songs{}, err
	}
	if in.Sort != "" && !slices.Contains(library.SortOrders, in.Sort) {
		return nil, Songs{}, fmt.Errorf("sort is one of %s", strings.Join(library.SortOrders, ", "))
	}
	stats := t.lib.Stats()
	found := library.Filter(tracks, stats, library.Query{
		Text: in.Query, Tags: in.Tags, AnyTags: in.AnyTags, NotTags: in.NotTags, Genres: in.Genres, Moods: in.Moods,
		Instrumental: in.Instrumental, BPMMin: in.BPMMin, BPMMax: in.BPMMax, EnergyMin: in.EnergyMin, EnergyMax: in.EnergyMax,
		BrightnessMin: in.BrightnessMin, BrightnessMax: in.BrightnessMax, LRAMax: in.LRAMax, Mode: in.Mode, Key: in.Key,
		YearMin: in.YearMin, YearMax: in.YearMax, Liked: in.Liked, SkippedWithinDays: in.SkippedWithinDays,
		PlayedWithinDays: in.PlayedWithinDays, NotPlayedWithinDays: in.NotPlayedWithinDays, Sort: in.Sort, Limit: in.Limit,
	})
	out := Songs{Songs: []Song{}}
	for _, tr := range found {
		out.Songs = append(out.Songs, detailed(tr, stats))
	}
	return nil, out, nil
}

func (t *tools) likeSong(_ context.Context, _ *sdk.CallToolRequest, in likeIn) (*sdk.CallToolResult, Song, error) {
	return t.change(in.Song, func(tr *library.Track) error {
		tr.Liked = in.Liked
		return nil
	})
}

func (t *tools) describeSong(_ context.Context, _ *sdk.CallToolRequest, in describeIn) (*sdk.CallToolResult, Song, error) {
	return t.change(in.Song, func(tr *library.Track) error { return library.SetDescription(tr, in.Description) })
}

func (t *tools) tagSongs(_ context.Context, _ *sdk.CallToolRequest, in tagIn) (*sdk.CallToolResult, Songs, error) {
	if len(in.Songs) == 0 || len(in.Add)+len(in.Remove) == 0 {
		return nil, Songs{}, errors.New("tag_songs needs songs and tags to add or remove")
	}
	return t.changeAll(in.Songs, func(tr *library.Track) error {
		var err error
		tr.Tags, err = library.Retag(tr.Tags, in.Add, in.Remove)
		return err
	})
}

func (t *tools) shelveSongs(_ context.Context, _ *sdk.CallToolRequest, in shelveIn) (*sdk.CallToolResult, Songs, error) {
	if len(in.Songs) == 0 {
		return nil, Songs{}, errors.New("shelve_songs needs songs")
	}
	return t.changeAll(in.Songs, func(tr *library.Track) error { return library.SetShelf(tr, in.Shelf) })
}

// changeAll resolves every song before it changes any, so a bad name changes nothing.
func (t *tools) changeAll(refs []string, change func(*library.Track) error) (*sdk.CallToolResult, Songs, error) {
	var ids []string
	for _, ref := range refs {
		tr, err := t.find(ref)
		if err != nil {
			return nil, Songs{}, err
		}
		ids = append(ids, tr.ID)
	}
	out := Songs{Songs: []Song{}}
	stats := t.lib.Stats()
	for _, id := range ids {
		tr, err := t.lib.UpdateTrack(id, change)
		if err != nil {
			return nil, Songs{}, err
		}
		out.Songs = append(out.Songs, detailed(t.withNumber(tr), stats))
	}
	t.changed()
	return nil, out, nil
}

func (t *tools) getLyrics(ctx context.Context, _ *sdk.CallToolRequest, in lyricsIn) (*sdk.CallToolResult, Lyrics, error) {
	tr, err := t.find(in.Song)
	if err != nil {
		return nil, Lyrics{}, err
	}
	song, err := lyrics.ForTrack(ctx, t.lib, t.lyrics, tr, in.Refresh)
	if err != nil {
		return nil, Lyrics{}, fmt.Errorf("looking up the lyrics of %s: %w", tr.Name(), err)
	}
	out := Lyrics{Song: tr.Name()}
	switch {
	case in.Synced && song.Synced != "":
		out.Lyrics, out.Timed = strings.TrimSpace(song.Synced), true
	case song.Text() != "":
		out.Lyrics = song.Text()
	default:
		return nil, Lyrics{}, fmt.Errorf("no lyrics found for %s", tr.Name())
	}
	return nil, out, nil
}

func (t *tools) listTags(_ context.Context, _ *sdk.CallToolRequest, _ noIn) (*sdk.CallToolResult, Tags, error) {
	tracks, err := t.lib.Load()
	if err != nil {
		return nil, Tags{}, err
	}
	counts := map[string]int{}
	for _, tr := range tracks {
		for _, tag := range tr.Tags {
			counts[tag]++
		}
	}
	out := Tags{Tags: []TagCount{}}
	for tag, n := range counts {
		out.Tags = append(out.Tags, TagCount{Tag: tag, Songs: n})
	}
	slices.SortFunc(out.Tags, func(a, b TagCount) int {
		if a.Songs != b.Songs {
			return b.Songs - a.Songs
		}
		return strings.Compare(a.Tag, b.Tag)
	})
	return nil, out, nil
}

// change applies a change to one song and returns it with its details.
func (t *tools) change(ref string, fn func(*library.Track) error) (*sdk.CallToolResult, Song, error) {
	tr, err := t.find(ref)
	if err != nil {
		return nil, Song{}, err
	}
	if tr, err = t.lib.UpdateTrack(tr.ID, fn); err != nil {
		return nil, Song{}, err
	}
	t.changed()
	return nil, detailed(t.withNumber(tr), t.lib.Stats()), nil
}

// addSong blocks until the file is saved, telling the agent every few seconds that yt-dlp
// is still at it.
func (t *tools) addSong(ctx context.Context, req *sdk.CallToolRequest, in requestIn) (*sdk.CallToolResult, Song, error) {
	if strings.TrimSpace(in.Request) == "" {
		return nil, Song{}, errors.New("request needs search words or a link")
	}
	done := make(chan struct{})
	defer close(done)
	if token := req.Params.GetProgressToken(); token != nil {
		go func() {
			start := time.Now()
			tick := time.NewTicker(progressEvery)
			defer tick.Stop()
			for {
				select {
				case <-done:
					return
				case <-tick.C:
					req.Session.NotifyProgress(ctx, &sdk.ProgressNotificationParams{
						ProgressToken: token,
						Progress:      time.Since(start).Seconds(),
						Message:       "still finding " + in.Request,
					})
				}
			}
		}()
	}
	track, err := t.fetcher.Fetch(ctx, in.Request)
	if err != nil {
		return nil, Song{}, err
	}
	t.changed()
	return nil, t.numbered(track), nil
}

func (t *tools) similarSongs(ctx context.Context, _ *sdk.CallToolRequest, in similarIn) (*sdk.CallToolResult, SimilarSongs, error) {
	seed, err := t.find(in.Song)
	if err != nil {
		return nil, SimilarSongs{}, err
	}
	tracks, err := t.lib.Load()
	if err != nil {
		return nil, SimilarSongs{}, err
	}
	found, err := t.similar.Similar(ctx, seed, tracks, min(in.Limit, fetch.MaxSimilar))
	if err != nil {
		return nil, SimilarSongs{}, err
	}
	out := SimilarSongs{Seed: seed.Name(), Songs: make([]SimilarSong, len(found))}
	for i, c := range found {
		out.Songs[i] = SimilarSong{Artist: c.Artist, Title: c.Title, Reason: c.Reason,
			InLibrary: c.LibraryID != "", ID: c.LibraryID, Fetch: c.Fetch}
	}
	return nil, out, nil
}

func (t *tools) importFiles(ctx context.Context, _ *sdk.CallToolRequest, in pathIn) (*sdk.CallToolResult, FileImport, error) {
	path, ok := fetch.LocalPath(in.Path)
	if !ok {
		return nil, FileImport{}, fmt.Errorf("nothing at %s", in.Path)
	}
	out := FileImport{Added: []Song{}, Already: []Song{}, Skipped: []FileFailed{}}
	err := t.fetcher.Import(ctx, path, func(i fetch.Imported) {
		switch {
		case i.Err != nil:
			out.Skipped = append(out.Skipped, FileFailed{Path: i.Path, Error: i.Err.Error()})
		case i.Added:
			out.Added = append(out.Added, song(i.Track))
		default:
			out.Already = append(out.Already, song(i.Track))
		}
	})
	if err != nil {
		return nil, FileImport{}, err
	}
	t.changed()
	for i := range out.Added {
		out.Added[i] = t.numbered(library.Track{ID: out.Added[i].ID, Artist: out.Added[i].Artist, Title: out.Added[i].Title, Duration: out.Added[i].Duration})
	}
	return nil, out, nil
}

func (t *tools) renameSong(_ context.Context, _ *sdk.CallToolRequest, in renameSongIn) (*sdk.CallToolResult, Song, error) {
	track, err := t.find(in.Song)
	if err != nil {
		return nil, Song{}, err
	}
	renamed, err := t.lib.Rename(track, strings.TrimSpace(in.Artist), strings.TrimSpace(in.Title))
	if err != nil {
		return nil, Song{}, err
	}
	t.changed()
	return nil, t.numbered(renamed), nil
}

func (t *tools) deleteSong(_ context.Context, _ *sdk.CallToolRequest, in songIn) (*sdk.CallToolResult, Deleted, error) {
	track, err := t.find(in.Song)
	if err != nil {
		return nil, Deleted{}, err
	}
	if err := t.lib.Delete(track); err != nil {
		return nil, Deleted{}, err
	}
	t.changed()
	return nil, Deleted{Deleted: track.Name()}, nil
}

func (t *tools) listPlaylists(_ context.Context, _ *sdk.CallToolRequest, _ noIn) (*sdk.CallToolResult, Playlists, error) {
	playlists, err := t.lib.Playlists()
	if err != nil {
		return nil, Playlists{}, err
	}
	tracks, err := t.lib.Load()
	if err != nil {
		return nil, Playlists{}, err
	}
	out := Playlists{Playlists: []PlaylistSummary{}}
	for _, p := range playlists {
		out.Playlists = append(out.Playlists, PlaylistSummary{Name: p.Name, Songs: len(p.Songs(tracks))})
	}
	return nil, out, nil
}

func (t *tools) showPlaylist(_ context.Context, _ *sdk.CallToolRequest, in nameIn) (*sdk.CallToolResult, Playlist, error) {
	p, err := t.lib.Playlist(in.Name)
	if err != nil {
		return nil, Playlist{}, err
	}
	return t.playlist(p)
}

func (t *tools) createPlaylist(_ context.Context, _ *sdk.CallToolRequest, in createIn) (*sdk.CallToolResult, Playlist, error) {
	var ids []string
	for _, ref := range in.Songs {
		track, err := t.find(ref)
		if err != nil {
			return nil, Playlist{}, err
		}
		ids = append(ids, track.ID)
	}
	p, err := t.lib.CreatePlaylist(in.Name)
	if err != nil {
		return nil, Playlist{}, err
	}
	for _, id := range ids {
		if p, _, err = t.lib.AddToPlaylist(p, id); err != nil {
			return nil, Playlist{}, err
		}
	}
	t.changed()
	return nil, t.playlistOrEmpty(p), nil
}

func (t *tools) addToPlaylist(_ context.Context, _ *sdk.CallToolRequest, in playlistSongIn) (*sdk.CallToolResult, Playlist, error) {
	p, track, err := t.playlistAndSong(in.Name, in.Song)
	if err != nil {
		return nil, Playlist{}, err
	}
	if p, _, err = t.lib.AddToPlaylist(p, track.ID); err != nil {
		return nil, Playlist{}, err
	}
	t.changed()
	return nil, t.playlistOrEmpty(p), nil
}

func (t *tools) removeFromPlaylist(_ context.Context, _ *sdk.CallToolRequest, in playlistSongIn) (*sdk.CallToolResult, Playlist, error) {
	p, track, err := t.playlistAndSong(in.Name, in.Song)
	if err != nil {
		return nil, Playlist{}, err
	}
	if p, err = t.lib.RemoveFromPlaylist(p, track.ID); err != nil {
		return nil, Playlist{}, err
	}
	t.changed()
	return nil, t.playlistOrEmpty(p), nil
}

func (t *tools) renamePlaylist(_ context.Context, _ *sdk.CallToolRequest, in renamePlaylistIn) (*sdk.CallToolResult, Playlist, error) {
	p, err := t.lib.Playlist(in.Name)
	if err != nil {
		return nil, Playlist{}, err
	}
	renamed, err := t.lib.RenamePlaylist(p, in.NewName)
	if err != nil {
		return nil, Playlist{}, err
	}
	t.player.Do(protocol.Request{Cmd: protocol.Reload}, false)
	return nil, t.playlistOrEmpty(renamed), nil
}

func (t *tools) deletePlaylist(_ context.Context, _ *sdk.CallToolRequest, in nameIn) (*sdk.CallToolResult, Deleted, error) {
	p, err := t.lib.Playlist(in.Name)
	if err != nil {
		return nil, Deleted{}, err
	}
	if err := t.lib.DeletePlaylist(p); err != nil {
		return nil, Deleted{}, err
	}
	t.changed()
	return nil, Deleted{Deleted: p.Name}, nil
}

func (t *tools) importFromLeaf(_ context.Context, _ *sdk.CallToolRequest, _ noIn) (*sdk.CallToolResult, Imported, error) {
	copied, skipped, err := t.lib.Import(t.leaf)
	if err != nil {
		return nil, Imported{}, err
	}
	t.changed()
	return nil, Imported{Copied: copied, Skipped: skipped}, nil
}

// nowPlaying never starts a server: with none, nothing is playing.
func (t *tools) nowPlaying(_ context.Context, _ *sdk.CallToolRequest, _ noIn) (*sdk.CallToolResult, NowPlaying, error) {
	reply, err := t.player.Do(protocol.Request{Cmd: protocol.GetState, From: library.ByAgent}, false)
	if errors.Is(err, client.ErrNoServer) {
		return nil, NowPlaying{State: protocol.Stopped}, nil
	}
	if err != nil {
		return nil, NowPlaying{}, err
	}
	out := nowPlaying(*reply.State)
	if out.Song != nil {
		if tr, err := t.lib.Get(out.Song.ID); err == nil {
			info := detailed(t.withNumber(tr), t.lib.Stats())
			out.Info = &info
		}
	}
	return nil, out, nil
}

func (t *tools) play(_ context.Context, _ *sdk.CallToolRequest, in playIn) (*sdk.CallToolResult, protocol.State, error) {
	req := protocol.Request{Cmd: protocol.Resume}
	if in.Playlist != "" {
		p, err := t.lib.Playlist(in.Playlist)
		if err != nil {
			return nil, protocol.State{}, err
		}
		req = protocol.Request{Cmd: protocol.PlayList, Source: p.Name}
	}
	if in.View != "" {
		v, ok := library.ParseView("@" + strings.TrimPrefix(in.View, "@"))
		if !ok {
			return nil, protocol.State{}, fmt.Errorf("view %q: use liked, recent, top, shelf:<name>, artist:<name>, genre:<name>, tag:<name> or decade:<1980>", in.View)
		}
		req = protocol.Request{Cmd: protocol.PlayList, Source: v.Source()}
	}
	if in.Song != "" {
		track, err := t.find(in.Song)
		if err != nil {
			return nil, protocol.State{}, err
		}
		if req.Cmd == protocol.PlayList {
			req.ID = track.ID
		} else {
			req = protocol.Request{Cmd: protocol.Play, ID: track.ID}
		}
	}
	return t.send(req)
}

func (t *tools) command(cmd string) sdk.ToolHandlerFor[noIn, protocol.State] {
	return func(context.Context, *sdk.CallToolRequest, noIn) (*sdk.CallToolResult, protocol.State, error) {
		return t.send(protocol.Request{Cmd: cmd})
	}
}

func (t *tools) enqueue(_ context.Context, _ *sdk.CallToolRequest, in songIn) (*sdk.CallToolResult, protocol.State, error) {
	track, err := t.find(in.Song)
	if err != nil {
		return nil, protocol.State{}, err
	}
	return t.send(protocol.Request{Cmd: protocol.Enqueue, ID: track.ID})
}

func (t *tools) seek(_ context.Context, _ *sdk.CallToolRequest, in seekIn) (*sdk.CallToolResult, protocol.State, error) {
	req := protocol.Request{Cmd: protocol.Seek, By: in.By}
	if in.To != "" {
		to, err := protocol.ParseTime(in.To)
		if err != nil {
			return nil, protocol.State{}, err
		}
		req.To, req.By = protocol.Float(to), nil
	}
	if req.To == nil && req.By == nil {
		return nil, protocol.State{}, errors.New("seek needs to or by")
	}
	return t.send(req)
}

func (t *tools) setVolume(_ context.Context, _ *sdk.CallToolRequest, in volumeIn) (*sdk.CallToolResult, protocol.State, error) {
	return t.send(protocol.Request{Cmd: protocol.Volume, To: protocol.Float(in.Percent / 100)})
}

func (t *tools) mute(_ context.Context, _ *sdk.CallToolRequest, in shuffleIn) (*sdk.CallToolResult, protocol.State, error) {
	return t.send(protocol.Request{Cmd: protocol.Mute, On: protocol.Bool(in.On)})
}

func (t *tools) setShuffle(_ context.Context, _ *sdk.CallToolRequest, in shuffleIn) (*sdk.CallToolResult, protocol.State, error) {
	return t.send(protocol.Request{Cmd: protocol.Shuffle, On: protocol.Bool(in.On)})
}

func (t *tools) setLoop(_ context.Context, _ *sdk.CallToolRequest, in shuffleIn) (*sdk.CallToolResult, protocol.State, error) {
	return t.send(protocol.Request{Cmd: protocol.Loop, On: protocol.Bool(in.On)})
}

// send asks the server, starting it when none is running, so an agent can start music.
func (t *tools) send(req protocol.Request) (*sdk.CallToolResult, protocol.State, error) {
	req.From = library.ByAgent
	reply, err := t.player.Do(req, true)
	if err != nil {
		return nil, protocol.State{}, err
	}
	return nil, *reply.State, nil
}

// changed tells a running server the library changed; with none running there is nobody to tell.
func (t *tools) changed() {
	t.player.Do(protocol.Request{Cmd: protocol.Reload, From: library.ByAgent}, false)
}

// find resolves a song reference the way the CLI does. A reference matching several songs
// is an error listing them, so the agent can narrow it.
func (t *tools) find(ref string) (library.Track, error) {
	tracks, err := t.lib.Load()
	if err != nil {
		return library.Track{}, err
	}
	track, err := library.One(tracks, ref)
	var amb *library.AmbiguousError
	if errors.As(err, &amb) {
		var b strings.Builder
		fmt.Fprintf(&b, "%q matches %d songs; name one:", ref, len(amb.Matches))
		for _, m := range amb.Matches[:min(len(amb.Matches), maxMatches)] {
			fmt.Fprintf(&b, "\n%d. %s", m.N, m.Name())
		}
		return library.Track{}, errors.New(b.String())
	}
	return track, err
}

func (t *tools) playlistAndSong(name, ref string) (library.Playlist, library.Track, error) {
	p, err := t.lib.Playlist(name)
	if err != nil {
		return p, library.Track{}, err
	}
	track, err := t.find(ref)
	return p, track, err
}

func (t *tools) playlist(p library.Playlist) (*sdk.CallToolResult, Playlist, error) {
	tracks, err := t.lib.Load()
	if err != nil {
		return nil, Playlist{}, err
	}
	return nil, Playlist{Name: p.Name, Songs: songs(p.Songs(tracks))}, nil
}

func (t *tools) playlistOrEmpty(p library.Playlist) Playlist {
	_, out, err := t.playlist(p)
	if err != nil {
		return Playlist{Name: p.Name, Songs: []Song{}}
	}
	return out
}

// numbered gives a song its list number, which only the whole library knows.
func (t *tools) numbered(track library.Track) Song { return song(t.withNumber(track)) }

func (t *tools) withNumber(track library.Track) library.Track {
	if tracks, err := t.lib.Load(); err == nil {
		for _, other := range tracks {
			if other.ID == track.ID {
				track.N, track.On = other.N, other.On
			}
		}
	}
	return track
}

// detailed is a song with everything known about it, for an agent choosing what to play.
func detailed(t library.Track, stats map[string]library.Stat) Song {
	s := song(t)
	s.Album, s.Year, s.Genres, s.Moods, s.Tags, s.Description, s.Shelf, s.Liked, s.Sound =
		t.Album, t.Year, t.Genres, t.Moods, t.Tags, t.Description, t.On, t.Liked, t.Analysis
	if st, ok := stats[t.ID]; ok {
		s.Listens = &st
	}
	return s
}

func songs(tracks []library.Track) []Song {
	out := make([]Song, len(tracks))
	for i, t := range tracks {
		out[i] = song(t)
	}
	return out
}

func song(t library.Track) Song {
	return Song{N: t.N, ID: t.ID, Artist: t.Artist, Title: t.Title, Duration: t.Duration}
}
