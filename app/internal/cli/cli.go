package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"encore/internal/fetch"
	"encore/internal/library"
	"encore/internal/lyrics"
	"encore/internal/protocol"
	"encore/internal/tui"

	tea "github.com/charmbracelet/bubbletea"
)

const usage = `encore: turn your agents into your DJ. A music player your agents run while they work, with its own library.

Usage:
  encore                          open the player
  encore play <n|id|text>         open the player on a song
  encore list [text]              list songs, optionally only those matching text
  encore add <words|link>         find a song and save it (YouTube, YouTube Music,
                                      SoundCloud, Bandcamp or a Spotify song link)
  encore add <file|folder>...     import audio from disk (mp3, flac, wav, m4a, ...)
  encore delete <n|id|text> [-y]  delete a song
  encore rename <n|id|text> "Artist - Title"
  encore import                   copy the songs leaf play saved into this library
  encore analyze [--all]          measure loudness and outline of songs not yet analyzed

Song info (what agents pick by):
  encore list [text] --tag focus --instrumental --bpm 70-110 --energy 0.4-0.7 --not-skipped 7 --long
                                    filters: --tag --any-tag --not-tag --genre --mood --instrumental
                                    --vocals --bpm --energy --brightness --lra-max --mode --key --year
                                    --liked --disliked --not-skipped --played --not-played --sort --limit
  encore tag <n|id|text> +focus -party
  encore like|dislike [--off] <n|id|text>
  encore describe <n|id|text> "starts quiet, huge chorus at 1:10"
  encore shelf <n|id|text> "Modern rock"
                                    the group it shows under in the player; "" lets encore guess
  encore lyrics <n|id|text> [--synced] [--refresh]
                                    the words, from LRCLIB (cached beside the song)
  encore enrich [--all|--on|--off]  look up genres and moods online (off in the background until --on)
  encore similar <n|id|text>      songs like this one from YouTube, with how to add each
  encore config [name [value]]      every setting: level captions visualizer theme enrich contact
                                    lastfm_key idle_minutes media_keys

Playlists (quote a name with spaces when more follows it):
  encore playlist                 list playlists
  encore playlist new <name>
  encore playlist show <name>
  encore playlist play <name>     open the player on a playlist
  encore playlist add <name> <n|id|text>
  encore playlist remove <name> <position|text>
  encore playlist rename <name> <new name>
  encore playlist delete <name> [-y]

Playback (the music plays in a background server; q in the player leaves it playing):
  encore pause | resume | toggle | next | prev | stop
  encore status [--json]          what is playing, for a status bar
  encore volume <30|+10|-10>      percent
  encore mute [on|off]              silence it, keeping the volume; no argument toggles
  encore loop [on|off]            repeat the playing song; no argument toggles
  encore seek <+15|-15|1:30>
  encore enqueue <n|id|text>      add a song to the end of the play queue
  encore server stop | status

Agents:
  encore mcp                      an MCP server on stdio: claude mcp add encore -- encore mcp
  encore agents [--log]           which agents connected and what they did

The library is ~/.encore/library (ENCORE_LIBRARY). leaf's cache, read by import,
is ~/Library/Caches/leaf/audio (LEAF_AUDIO_DIR).`

type startAt struct {
	song     string
	playlist string
}

type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// runTUI is swapped in tests, which cannot open a terminal or start a server.
var runTUI = func(lib, leaf *library.Library, start startAt) error {
	c := newClient(lib)
	defer c.Close()
	m := tui.New(lib, leaf, c, fetch.NewFetcher(lib), lyrics.NewFetcher())
	m.UseSimilar(newSimilar(lib))
	if c.ServerVersion != "" && c.ServerVersion != Version() {
		m.Notify("The server is from another build of encore (" + c.ServerVersion + "); Q stops it, and it restarts on the next key.")
	}
	var err error
	switch {
	case start.playlist != "":
		err = m.PlayPlaylist(start.playlist)
	case start.song != "":
		err = m.PlayFirst(start.song)
	}
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func LibraryDir() string {
	if dir := os.Getenv("ENCORE_LIBRARY"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".encore", "library")
	moveOldLibrary(dir, serverRunning, filepath.Join(home, "Music", "encore"),
		filepath.Join(home, "Music", "tapedeck"), filepath.Join(home, "Music", "leaf-audio"))
	return dir
}

// moveOldLibrary carries over the library from where earlier versions kept it, the first
// that exists. It waits while a server runs, since that server keeps using the old folder,
// and a failed move leaves the old folder where it was.
func moveOldLibrary(dir string, serverUp func() bool, olds ...string) {
	if _, err := os.Stat(dir); err == nil {
		return
	}
	for _, old := range olds {
		if _, err := os.Stat(old); err != nil {
			continue
		}
		if serverUp() || os.MkdirAll(filepath.Dir(dir), 0o755) != nil {
			return
		}
		if os.Rename(old, dir) == nil {
			return
		}
	}
}

// serverRunning reports whether a server answers on the socket.
func serverRunning() bool {
	conn, err := net.DialTimeout("unix", protocol.SocketPath(), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// LeafCacheDir mirrors where leaf keeps the songs it plays.
func LeafCacheDir() string {
	if dir := os.Getenv("LEAF_AUDIO_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Caches", "leaf", "audio")
	}
	if cache := os.Getenv("XDG_CACHE_HOME"); cache != "" {
		return filepath.Join(cache, "leaf", "audio")
	}
	return filepath.Join(home, ".cache", "leaf", "audio")
}

func Run(args []string, stdio IO) int {
	lib := library.NewLibrary(LibraryDir())
	leaf := library.NewLibrary(LeafCacheDir())
	if len(args) == 0 {
		return fail(stdio, runTUI(lib, leaf, startAt{}))
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "play":
		return fail(stdio, runTUI(lib, leaf, startAt{song: strings.Join(rest, " ")}))
	case "list", "ls", "l":
		return fail(stdio, listFiltered(lib, rest, stdio.Out))
	case "tag":
		return afterChange(lib, fail(stdio, tagCommand(lib, rest, stdio.Out)))
	case "like", "dislike":
		off := len(rest) > 0 && rest[0] == "--off"
		if off {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return usageError(stdio, cmd+" needs a song")
		}
		var liked *bool
		if !off {
			liked = boolPtr(cmd == "like")
		}
		return afterChange(lib, fail(stdio, changeSong(lib, strings.Join(rest, " "), func(t *library.Track) error {
			t.Liked = liked
			return nil
		}, stdio.Out)))
	case "describe":
		if len(rest) < 2 {
			return usageError(stdio, `describe needs a song and "a description"`)
		}
		return afterChange(lib, fail(stdio, changeSong(lib, rest[0], func(t *library.Track) error {
			return library.SetDescription(t, strings.Join(rest[1:], " "))
		}, stdio.Out)))
	case "shelf":
		if len(rest) != 2 {
			return usageError(stdio, `shelf needs a song and a "shelf name" ("" lets encore guess)`)
		}
		return afterChange(lib, fail(stdio, changeSong(lib, rest[0], func(t *library.Track) error {
			return library.SetShelf(t, rest[1])
		}, stdio.Out)))
	case "agents":
		return fail(stdio, agentsCommand(lib, len(rest) > 0 && rest[0] == "--log", stdio.Out))
	case "lyrics":
		return fail(stdio, lyricsCommand(lib, rest, stdio.Out))
	case "similar":
		return fail(stdio, similarCommand(lib, strings.Join(rest, " "), stdio.Out))
	case "enrich":
		return afterChange(lib, fail(stdio, enrichCommand(lib, rest, stdio)))
	case "config":
		return fail(stdio, config(lib, rest, stdio.Out))
	case "add", "a":
		if len(rest) == 0 {
			return usageError(stdio, "add needs words or a link")
		}
		if paths, ok := localPaths(rest); ok {
			return afterChange(lib, fail(stdio, importPaths(lib, paths, stdio)))
		}
		return afterChange(lib, fail(stdio, add(lib, strings.Join(rest, " "), stdio)))
	case "delete", "rm", "d":
		query, yes := withoutYes(rest)
		if len(query) == 0 {
			return usageError(stdio, "delete needs a song number, id or text")
		}
		return afterChange(lib, fail(stdio, remove(lib, strings.Join(query, " "), yes, stdio)))
	case "rename", "mv":
		if len(rest) < 2 {
			return usageError(stdio, `rename needs a song and "Artist - Title"`)
		}
		return afterChange(lib, fail(stdio, rename(lib, rest[0], strings.Join(rest[1:], " "), stdio.Out)))
	case "playlist", "playlists", "pl":
		return afterChange(lib, runPlaylist(lib, leaf, rest, stdio))
	case "import":
		return afterChange(lib, fail(stdio, importLeaf(lib, leaf, stdio.Out)))
	case "version", "--version", "-v":
		fmt.Fprintln(stdio.Out, "encore", Version())
		return 0
	case "help", "-h", "--help":
		fmt.Fprintln(stdio.Out, usage)
		return 0
	case "server":
		return runServer(lib, rest, stdio)
	case "mcp":
		return fail(stdio, serveMCP(lib, leaf))
	case "analyze":
		return afterChange(lib, fail(stdio, analyzeLibrary(lib, len(rest) > 0 && rest[0] == "--all", stdio)))
	case "enqueue", "next-up":
		if len(rest) == 0 {
			return usageError(stdio, "enqueue needs a song number, id or text")
		}
		return enqueue(lib, strings.Join(rest, " "), stdio)
	case "status":
		return status(lib, len(rest) > 0 && rest[0] == "--json", stdio)
	case "volume", "vol":
		if len(rest) != 1 {
			return usageError(stdio, "volume needs a percent")
		}
		req, err := volumeRequest(rest[0])
		if err != nil {
			return usageError(stdio, err.Error())
		}
		return control(lib, req, stdio)
	case "mute", "loop":
		req := protocol.Request{Cmd: map[string]string{"mute": protocol.Mute, "loop": protocol.Loop}[cmd]}
		switch {
		case len(rest) == 0:
		case rest[0] == "on" || rest[0] == "off":
			req.On = protocol.Bool(rest[0] == "on")
		default:
			return usageError(stdio, cmd+" takes on, off or nothing to toggle")
		}
		return control(lib, req, stdio)
	case "seek":
		if len(rest) != 1 {
			return usageError(stdio, "seek needs seconds or a time")
		}
		req, err := seekRequest(rest[0])
		if err != nil {
			return usageError(stdio, err.Error())
		}
		return control(lib, req, stdio)
	}
	if c, ok := playbackCommands[cmd]; ok {
		return control(lib, protocol.Request{Cmd: c}, stdio)
	}
	return usageError(stdio, "unknown command "+cmd)
}

// afterChange tells a running server about a command that may have changed the library,
// once it has succeeded, and passes its exit code on.
func afterChange(lib *library.Library, code int) int {
	if code == 0 {
		changed(lib)
	}
	return code
}

var playbackCommands = map[string]string{
	"pause": protocol.Pause, "resume": protocol.Resume, "toggle": protocol.Toggle,
	"next": protocol.Next, "prev": protocol.Previous, "previous": protocol.Previous, "stop": protocol.Stop,
}

func usageError(stdio IO, msg string) int {
	fmt.Fprintf(stdio.Err, "%s\n\n%s\n", msg, usage)
	return 2
}

func fail(stdio IO, err error) int {
	if err == nil {
		return 0
	}
	var amb *library.AmbiguousError
	if errors.As(err, &amb) {
		fmt.Fprintf(stdio.Err, "%v; be more specific:\n", err)
		printTracks(stdio.Err, amb.Matches)
		return 1
	}
	fmt.Fprintln(stdio.Err, err)
	return 1
}

func printTracks(w io.Writer, tracks []library.Track) {
	for _, t := range tracks {
		fmt.Fprintf(w, "%3d. %s  [%s, %.1f MB, %s]\n", t.N, t.Name(), tui.FormatDuration(t.Duration), float64(t.Size)/1e6, t.ID)
	}
}

func add(lib *library.Library, input string, stdio IO) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fmt.Fprintf(stdio.Err, "Finding %s…\n", input)
	t, err := fetch.NewFetcher(lib).Fetch(ctx, input)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Added %s (%s, %s)\n", t.Name(), tui.FormatDuration(t.Duration), t.ID)
	return nil
}

// localPaths reads add's arguments as files or folders on disk: all of them as one path, as
// an unquoted path with spaces arrives, or each as its own. ok is false for words or a link.
func localPaths(args []string) ([]string, bool) {
	if p, ok := fetch.LocalPath(strings.Join(args, " ")); ok {
		return []string{p}, true
	}
	var paths []string
	for _, a := range args {
		p, ok := fetch.LocalPath(a)
		if !ok {
			return nil, false
		}
		paths = append(paths, p)
	}
	return paths, true
}

// importPaths adds files and folders from disk, a line per file. It fails only when files
// failed and none was added.
func importPaths(lib *library.Library, paths []string, stdio IO) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	f := fetch.NewFetcher(lib)
	var added, kept, failed int
	for _, p := range paths {
		err := f.Import(ctx, p, func(i fetch.Imported) {
			switch {
			case i.Err != nil:
				failed++
				fmt.Fprintf(stdio.Out, "Skipped %s: %v\n", filepath.Base(i.Path), i.Err)
			case i.Added:
				added++
				fmt.Fprintf(stdio.Out, "Added %s (%s)\n", i.Track.Name(), tui.FormatDuration(i.Track.Duration))
			default:
				kept++
				fmt.Fprintf(stdio.Out, "Already here: %s\n", i.Track.Name())
			}
		})
		if err != nil {
			return err
		}
	}
	if added+kept+failed > 1 {
		fmt.Fprintf(stdio.Out, "\n%d added, %d already here, %d skipped\n", added, kept, failed)
	}
	if failed > 0 && added == 0 && kept == 0 {
		return fmt.Errorf("nothing imported")
	}
	return nil
}

func remove(lib *library.Library, query string, yes bool, stdio IO) error {
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	t, err := library.One(tracks, query)
	if err != nil {
		return err
	}
	if !yes && !confirm(stdio, "Delete "+t.Name()+"?") {
		fmt.Fprintln(stdio.Out, "Kept it.")
		return nil
	}
	if err := lib.Delete(t); err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Deleted %s (%s)\n", t.Name(), t.ID)
	return nil
}

func confirm(stdio IO, prompt string) bool {
	fmt.Fprintf(stdio.Out, "%s [y/N] ", prompt)
	answer, _ := bufio.NewReader(stdio.In).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func rename(lib *library.Library, query, name string, out io.Writer) error {
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	t, err := library.One(tracks, query)
	if err != nil {
		return err
	}
	artist, title, found := strings.Cut(name, " - ")
	if !found {
		artist, title = "", name
	}
	renamed, err := lib.Rename(t, artist, title)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Renamed %s to %s\n", t.Name(), renamed.Name())
	return nil
}

func importLeaf(lib, leaf *library.Library, out io.Writer) error {
	copied, skipped, err := lib.Import(leaf)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Imported %d songs from %s, %d already here\n", copied, leaf.Dir, skipped)
	return nil
}
