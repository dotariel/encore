package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"

	"tapedeck/internal/fetch"
	"tapedeck/internal/library"
	"tapedeck/internal/player"
	"tapedeck/internal/tui"

	tea "github.com/charmbracelet/bubbletea"
)

const usage = `tapedeck: find songs with yt-dlp, keep them, play them.

Usage:
  tapedeck                          open the player
  tapedeck play <n|id|text>         open the player on a song
  tapedeck list [text]              list songs, optionally only those matching text
  tapedeck add <words|link>         find a song and save it (YouTube, YouTube Music,
                                      SoundCloud, Bandcamp or a Spotify song link)
  tapedeck delete <n|id|text> [-y]  delete a song
  tapedeck rename <n|id|text> "Artist - Title"
  tapedeck import                   copy the songs leaf play saved into this library

Playlists (quote a name with spaces when more follows it):
  tapedeck playlist                 list playlists
  tapedeck playlist new <name>
  tapedeck playlist show <name>
  tapedeck playlist play <name>     open the player on a playlist
  tapedeck playlist add <name> <n|id|text>
  tapedeck playlist remove <name> <position|text>
  tapedeck playlist rename <name> <new name>
  tapedeck playlist delete <name> [-y]

The library is ~/Music/tapedeck (TAPEDECK_LIBRARY). leaf's cache, read by import,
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

// runTUI is swapped in tests, which cannot open an audio device or a terminal.
var runTUI = func(lib, leaf *library.Library, start startAt) error {
	p, err := player.New()
	if err != nil {
		return err
	}
	m := tui.New(lib, leaf, p, fetch.NewFetcher(lib))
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
	if dir := os.Getenv("TAPEDECK_LIBRARY"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Music", "tapedeck")
	moveOldLibrary(filepath.Join(home, "Music", "leaf-audio"), dir)
	return dir
}

// moveOldLibrary carries over the library kept under the player's former name,
// leaf-audio. A failed move leaves the old folder where it was.
func moveOldLibrary(old, dir string) {
	if _, err := os.Stat(dir); err == nil {
		return
	}
	_ = os.Rename(old, dir)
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
		return fail(stdio, list(lib, strings.Join(rest, " "), stdio.Out))
	case "add", "a":
		if len(rest) == 0 {
			return usageError(stdio, "add needs words or a link")
		}
		return fail(stdio, add(lib, strings.Join(rest, " "), stdio))
	case "delete", "rm", "d":
		query, yes := withoutYes(rest)
		if len(query) == 0 {
			return usageError(stdio, "delete needs a song number, id or text")
		}
		return fail(stdio, remove(lib, strings.Join(query, " "), yes, stdio))
	case "rename", "mv":
		if len(rest) < 2 {
			return usageError(stdio, `rename needs a song and "Artist - Title"`)
		}
		return fail(stdio, rename(lib, rest[0], strings.Join(rest[1:], " "), stdio.Out))
	case "playlist", "playlists", "pl":
		return runPlaylist(lib, leaf, rest, stdio)
	case "import":
		return fail(stdio, importLeaf(lib, leaf, stdio.Out))
	case "help", "-h", "--help":
		fmt.Fprintln(stdio.Out, usage)
		return 0
	}
	return usageError(stdio, "unknown command "+cmd)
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

func list(lib *library.Library, filter string, out io.Writer) error {
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	shown := tracks
	if filter != "" {
		shown = library.Find(tracks, filter)
	}
	if len(shown) == 0 {
		fmt.Fprintln(out, "No songs.")
		return nil
	}
	printTracks(out, shown)
	var total int64
	for _, t := range shown {
		total += t.Size
	}
	fmt.Fprintf(out, "\n%d songs, %.1f MB\n", len(shown), float64(total)/1e6)
	return nil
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
