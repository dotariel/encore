package cli

import (
	"fmt"
	"strconv"
	"strings"

	"leaf-audio/internal/library"
)

func runPlaylist(lib, leaf *library.Library, args []string, stdio IO) int {
	if len(args) == 0 || args[0] == "list" || args[0] == "ls" {
		return fail(stdio, listPlaylists(lib, stdio))
	}
	sub, rest := args[0], args[1:]
	yes := false
	if sub == "delete" || sub == "rm" {
		rest, yes = withoutYes(rest)
	}
	need := map[string]int{"new": 1, "show": 1, "play": 1, "delete": 1, "rm": 1, "add": 2, "remove": 2, "rename": 2, "mv": 2}
	n, known := need[sub]
	if !known {
		return usageError(stdio, "unknown playlist command "+sub)
	}
	if len(rest) < n {
		return usageError(stdio, "playlist "+sub+" needs "+map[int]string{1: "a name", 2: "a name and one more argument"}[n])
	}
	if n == 1 {
		name := strings.Join(rest, " ")
		switch sub {
		case "new":
			return fail(stdio, newPlaylist(lib, name, stdio))
		case "show":
			return fail(stdio, showPlaylist(lib, name, stdio))
		case "play":
			return fail(stdio, runTUI(lib, leaf, startAt{playlist: name}))
		default:
			return fail(stdio, deletePlaylist(lib, name, yes, stdio))
		}
	}
	name, more := rest[0], strings.Join(rest[1:], " ")
	switch sub {
	case "add":
		return fail(stdio, addToPlaylist(lib, name, more, stdio))
	case "remove":
		return fail(stdio, removeFromPlaylist(lib, name, more, stdio))
	default:
		return fail(stdio, renamePlaylist(lib, name, more, stdio))
	}
}

func withoutYes(args []string) ([]string, bool) {
	var rest []string
	yes := false
	for _, a := range args {
		if a == "-y" || a == "--yes" {
			yes = true
		} else {
			rest = append(rest, a)
		}
	}
	return rest, yes
}

func listPlaylists(lib *library.Library, stdio IO) error {
	playlists, err := lib.Playlists()
	if err != nil {
		return err
	}
	if len(playlists) == 0 {
		fmt.Fprintln(stdio.Out, `No playlists. Make one with: leaf-audio playlist new "Name"`)
		return nil
	}
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	for _, p := range playlists {
		fmt.Fprintf(stdio.Out, "%s  (%d songs)\n", p.Name, len(p.Songs(tracks)))
	}
	return nil
}

func newPlaylist(lib *library.Library, name string, stdio IO) error {
	p, err := lib.CreatePlaylist(name)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Created %s\n", p.Name)
	return nil
}

func showPlaylist(lib *library.Library, name string, stdio IO) error {
	p, err := lib.Playlist(name)
	if err != nil {
		return err
	}
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	songs := p.Songs(tracks)
	fmt.Fprintf(stdio.Out, "%s\n\n", p.Name)
	if len(songs) == 0 {
		fmt.Fprintln(stdio.Out, "No songs.")
		return nil
	}
	printTracks(stdio.Out, songs)
	return nil
}

func addToPlaylist(lib *library.Library, name, query string, stdio IO) error {
	p, err := lib.Playlist(name)
	if err != nil {
		return err
	}
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	t, err := library.One(tracks, query)
	if err != nil {
		return err
	}
	_, added, err := lib.AddToPlaylist(p, t.ID)
	if err != nil {
		return err
	}
	if !added {
		fmt.Fprintf(stdio.Out, "%s is already in %s\n", t.Name(), p.Name)
		return nil
	}
	fmt.Fprintf(stdio.Out, "Added %s to %s\n", t.Name(), p.Name)
	return nil
}

// removeFromPlaylist takes a position in the playlist first, since that is the number show prints.
func removeFromPlaylist(lib *library.Library, name, query string, stdio IO) error {
	p, err := lib.Playlist(name)
	if err != nil {
		return err
	}
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	songs := p.Songs(tracks)
	var t library.Track
	if n, convErr := strconv.Atoi(query); convErr == nil && n >= 1 && n <= len(songs) {
		t = songs[n-1]
	} else if t, err = library.One(songs, query); err != nil {
		return err
	}
	if _, err := lib.RemoveFromPlaylist(p, t.ID); err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Removed %s from %s\n", t.Name(), p.Name)
	return nil
}

func renamePlaylist(lib *library.Library, name, newName string, stdio IO) error {
	p, err := lib.Playlist(name)
	if err != nil {
		return err
	}
	renamed, err := lib.RenamePlaylist(p, newName)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Renamed %s to %s\n", p.Name, renamed.Name)
	return nil
}

func deletePlaylist(lib *library.Library, name string, yes bool, stdio IO) error {
	p, err := lib.Playlist(name)
	if err != nil {
		return err
	}
	if !yes && !confirm(stdio, "Delete the playlist "+p.Name+"? Its songs stay in the library.") {
		fmt.Fprintln(stdio.Out, "Kept it.")
		return nil
	}
	if err := lib.DeletePlaylist(p); err != nil {
		return err
	}
	fmt.Fprintf(stdio.Out, "Deleted the playlist %s\n", p.Name)
	return nil
}
