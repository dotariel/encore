// Package mcp serves encore's library and playback as MCP tools over stdio. Library tools
// work on the files; playback tools go through the playback server.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"encore/internal/client"
	"encore/internal/fetch"
	"encore/internal/library"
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

type tools struct {
	lib, leaf *library.Library
	fetcher   Fetcher
	player    Player
}

type Song struct {
	N        int     `json:"n"`
	ID       string  `json:"id"`
	Artist   string  `json:"artist"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
}

type Songs struct {
	Songs []Song `json:"songs"`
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
		Query string `json:"query,omitempty" jsonschema:"text to match against Artist - Title; all songs when empty"`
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
		Song     string `json:"song,omitempty" jsonschema:"the song to play; with no song and no playlist, play resumes"`
		Playlist string `json:"playlist,omitempty" jsonschema:"the playlist to play from its first song, or the one the song plays in"`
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
	noIn struct{}
)

// Instructions tell an agent how to play music for a person while it works on something else.
const Instructions = `encore plays music for the person while you work: you are their DJ.
- Call now_playing before changing anything, so you know what is on and what is queued.
- Pick from the library first: list_songs, show_playlist. Use add_song only when they ask for something it lacks.
- Keep changes small and say what you changed in one line: "Skipped to Da Funk", "Volume down to 30%".
- To play something after the current song, use enqueue rather than play.
- The music keeps playing after your session ends. Use stop or pause only when asked.
- Songs are named by list number, ID or text. A name matching several songs comes back as an error listing
  them: pick one or ask, never guess.`

// NewServer builds the MCP server with every tool.
func NewServer(lib, leaf *library.Library, f Fetcher, p Player, version string) *sdk.Server {
	t := &tools{lib: lib, leaf: leaf, fetcher: f, player: p}
	s := sdk.NewServer(&sdk.Implementation{Name: "encore", Version: version}, &sdk.ServerOptions{Instructions: Instructions})
	read := &sdk.ToolAnnotations{ReadOnlyHint: true}
	destructive := &sdk.ToolAnnotations{DestructiveHint: protocol.Bool(true)}

	sdk.AddTool(s, &sdk.Tool{Name: "list_songs", Description: "List the songs in the library, numbered, optionally only those matching text.", Annotations: read}, t.listSongs)
	sdk.AddTool(s, &sdk.Tool{Name: "add_song", Description: "Find a song with yt-dlp and save it to the library. Returns once the file is saved; can take a minute.", Annotations: &sdk.ToolAnnotations{OpenWorldHint: protocol.Bool(true)}}, t.addSong)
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

	sdk.AddTool(s, &sdk.Tool{Name: "now_playing", Description: "What is playing: the song, position, volume, shuffle, the queue it plays from and the songs up next.", Annotations: read}, t.nowPlaying)
	sdk.AddTool(s, &sdk.Tool{Name: "play", Description: "Play a song (in All songs, or in the playlist given), or a playlist from its first song. With neither, resume."}, t.play)
	sdk.AddTool(s, &sdk.Tool{Name: "pause", Description: "Pause the music."}, t.command(protocol.Pause))
	sdk.AddTool(s, &sdk.Tool{Name: "resume", Description: "Resume the music, or start the library from the top when nothing was queued."}, t.command(protocol.Resume))
	sdk.AddTool(s, &sdk.Tool{Name: "next", Description: "Play the next song in the queue."}, t.command(protocol.Next))
	sdk.AddTool(s, &sdk.Tool{Name: "previous", Description: "Play the previous song in the queue."}, t.command(protocol.Previous))
	sdk.AddTool(s, &sdk.Tool{Name: "stop", Description: "Stop the music. The queue stays for resume."}, t.command(protocol.Stop))
	sdk.AddTool(s, &sdk.Tool{Name: "enqueue", Description: "Play a song next, after the one playing and before the queue goes on. Several queue up in order."}, t.enqueue)
	sdk.AddTool(s, &sdk.Tool{Name: "clear_up_next", Description: "Empty the songs queued to play next."}, t.command(protocol.Dequeue))
	sdk.AddTool(s, &sdk.Tool{Name: "seek", Description: "Move to a place in the song (to) or by some seconds (by)."}, t.seek)
	sdk.AddTool(s, &sdk.Tool{Name: "set_volume", Description: "Set the volume in percent."}, t.setVolume)
	sdk.AddTool(s, &sdk.Tool{Name: "set_shuffle", Description: "Turn shuffle on or off."}, t.setShuffle)
	return s
}

func (t *tools) listSongs(_ context.Context, _ *sdk.CallToolRequest, in queryIn) (*sdk.CallToolResult, Songs, error) {
	tracks, err := t.lib.Load()
	if err != nil {
		return nil, Songs{}, err
	}
	if in.Query != "" {
		tracks = library.Find(tracks, in.Query)
	}
	return nil, Songs{Songs: songs(tracks)}, nil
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
	reload := protocol.Request{Cmd: protocol.Reload}
	if st, err := t.player.Do(protocol.Request{Cmd: protocol.GetState}, false); err == nil && strings.EqualFold(st.State.Queue.Source, p.Name) {
		reload.Source = renamed.Name
	}
	t.player.Do(reload, false)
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
func (t *tools) nowPlaying(_ context.Context, _ *sdk.CallToolRequest, _ noIn) (*sdk.CallToolResult, protocol.State, error) {
	reply, err := t.player.Do(protocol.Request{Cmd: protocol.GetState}, false)
	if errors.Is(err, client.ErrNoServer) {
		return nil, protocol.State{State: protocol.Stopped}, nil
	}
	if err != nil {
		return nil, protocol.State{}, err
	}
	return nil, *reply.State, nil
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
	if in.Song != "" {
		track, err := t.find(in.Song)
		if err != nil {
			return nil, protocol.State{}, err
		}
		req = protocol.Request{Cmd: protocol.Play, ID: track.ID, Source: req.Source}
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

func (t *tools) setShuffle(_ context.Context, _ *sdk.CallToolRequest, in shuffleIn) (*sdk.CallToolResult, protocol.State, error) {
	return t.send(protocol.Request{Cmd: protocol.Shuffle, On: protocol.Bool(in.On)})
}

// send asks the server, starting it when none is running, so an agent can start music.
func (t *tools) send(req protocol.Request) (*sdk.CallToolResult, protocol.State, error) {
	reply, err := t.player.Do(req, true)
	if err != nil {
		return nil, protocol.State{}, err
	}
	return nil, *reply.State, nil
}

// changed tells a running server the library changed; with none running there is nobody to tell.
func (t *tools) changed() {
	t.player.Do(protocol.Request{Cmd: protocol.Reload}, false)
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
func (t *tools) numbered(track library.Track) Song {
	if tracks, err := t.lib.Load(); err == nil {
		for _, other := range tracks {
			if other.ID == track.ID {
				track.N = other.N
			}
		}
	}
	return song(track)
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
