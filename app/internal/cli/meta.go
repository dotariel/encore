package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"encore/internal/enrich"
	"encore/internal/library"
	"encore/internal/lyrics"
	"encore/internal/tui"
)

// listQuery reads list's arguments: words are the text to match, flags are filters.
func listQuery(args []string) (library.Query, bool, error) {
	var q library.Query
	var words []string
	long := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			words = append(words, a)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		takes := func() (string, error) {
			if hasValue {
				return value, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("--%s needs a value", name)
			}
			i++
			return args[i], nil
		}
		var err error
		var v string
		switch name {
		case "long":
			long = true
		case "instrumental":
			q.Instrumental = boolPtr(true)
		case "vocals":
			q.Instrumental = boolPtr(false)
		case "liked":
			q.Liked = boolPtr(true)
		case "disliked":
			q.Liked = boolPtr(false)
		case "tag", "any-tag", "not-tag", "genre", "mood", "mode", "key", "sort":
			if v, err = takes(); err == nil {
				switch name {
				case "tag":
					q.Tags = append(q.Tags, v)
				case "any-tag":
					q.AnyTags = append(q.AnyTags, v)
				case "not-tag":
					q.NotTags = append(q.NotTags, v)
				case "genre":
					q.Genres = append(q.Genres, v)
				case "mood":
					q.Moods = append(q.Moods, v)
				case "mode":
					q.Mode = v
				case "key":
					q.Key = v
				case "sort":
					q.Sort = v
				}
			}
		case "bpm", "energy", "brightness", "year":
			if v, err = takes(); err == nil {
				var lo, hi *float64
				if lo, hi, err = span(v); err == nil {
					switch name {
					case "bpm":
						q.BPMMin, q.BPMMax = lo, hi
					case "energy":
						q.EnergyMin, q.EnergyMax = lo, hi
					case "brightness":
						q.BrightnessMin, q.BrightnessMax = lo, hi
					case "year":
						if lo != nil {
							q.YearMin = int(*lo)
						}
						if hi != nil {
							q.YearMax = int(*hi)
						}
					}
				}
			}
		case "lra-max":
			if v, err = takes(); err == nil {
				var n float64
				if n, err = strconv.ParseFloat(v, 64); err == nil {
					q.LRAMax = &n
				}
			}
		case "not-skipped", "played", "not-played", "limit":
			if v, err = takes(); err == nil {
				var n int
				if n, err = strconv.Atoi(v); err == nil {
					switch name {
					case "not-skipped":
						q.SkippedWithinDays = n
					case "played":
						q.PlayedWithinDays = n
					case "not-played":
						q.NotPlayedWithinDays = n
					case "limit":
						q.Limit = n
					}
				}
			}
		default:
			return q, false, fmt.Errorf("list takes no --%s", name)
		}
		if err != nil {
			return q, false, fmt.Errorf("--%s: %w", name, err)
		}
	}
	q.Text = strings.Join(words, " ")
	if q.Limit == 0 {
		q.Limit = 1 << 30
	}
	return q, long, nil
}

// span reads "70-110", "70-" or "-110" (and a single number as both ends).
func span(v string) (lo, hi *float64, err error) {
	a, b, isRange := strings.Cut(v, "-")
	parse := func(s string) (*float64, error) {
		if s == "" {
			return nil, nil
		}
		n, err := strconv.ParseFloat(s, 64)
		return &n, err
	}
	if lo, err = parse(a); err != nil {
		return nil, nil, fmt.Errorf("%q is not a range like 70-110", v)
	}
	if !isRange {
		return lo, lo, nil
	}
	if hi, err = parse(b); err != nil {
		return nil, nil, fmt.Errorf("%q is not a range like 70-110", v)
	}
	return lo, hi, nil
}

func boolPtr(v bool) *bool { return &v }

// details is one line of what a song sounds like and what it is for, for list --long.
func details(t library.Track, s library.Stat) string {
	var parts []string
	if f := t.Analysis; f != nil && f.V > 0 {
		if f.BPM > 0 {
			parts = append(parts, fmt.Sprintf("%d bpm", f.BPM))
		}
		parts = append(parts, fmt.Sprintf("energy %.2f", f.Energy))
		if f.Key != "" {
			parts = append(parts, f.Key+" "+f.Mode)
		}
	}
	if v, ok := t.IsInstrumental(); ok && v {
		parts = append(parts, "instrumental")
	}
	if t.Year > 0 {
		parts = append(parts, strconv.Itoa(t.Year))
	}
	if len(t.Genres) > 0 {
		parts = append(parts, strings.Join(t.Genres[:min(3, len(t.Genres))], ", "))
	}
	if len(t.Moods) > 0 {
		parts = append(parts, strings.Join(t.Moods, ", "))
	}
	if on := cmp.Or(t.On, t.Shelf); on != "" {
		parts = append(parts, "shelf: "+on)
	}
	if len(t.Tags) > 0 {
		parts = append(parts, "#"+strings.Join(t.Tags, " #"))
	}
	if t.Liked != nil {
		parts = append(parts, map[bool]string{true: "♥ liked", false: "disliked"}[*t.Liked])
	}
	if s.Plays > 0 {
		parts = append(parts, fmt.Sprintf("%d plays, %d skips", s.Plays, s.Skips))
	}
	return strings.Join(parts, " · ")
}

func listFiltered(lib *library.Library, args []string, out io.Writer) error {
	q, long, err := listQuery(args)
	if err != nil {
		return err
	}
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	stats := lib.Stats()
	shown := library.Filter(tracks, stats, q)
	if len(shown) == 0 {
		fmt.Fprintln(out, "No songs.")
		return nil
	}
	var total int64
	for _, t := range shown {
		printTracks(out, []library.Track{t})
		if long {
			if d := details(t, stats[t.ID]); d != "" {
				fmt.Fprintf(out, "     %s\n", d)
			}
		}
		total += t.Size
	}
	fmt.Fprintf(out, "\n%d songs, %.1f MB\n", len(shown), float64(total)/1e6)
	return nil
}

// changeSong applies fn to one song named the CLI's way and prints the result.
func changeSong(lib *library.Library, query string, fn func(*library.Track) error, out io.Writer) error {
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	t, err := library.One(tracks, query)
	if err != nil {
		return err
	}
	if t, err = lib.UpdateTrack(t.ID, fn); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\n", t.Name())
	if d := details(t, library.Stat{}); d != "" {
		fmt.Fprintf(out, "  %s\n", d)
	}
	return nil
}

// tagCommand reads "encore tag <song...> +add -remove": the song is every word before the
// first +tag or -tag.
func tagCommand(lib *library.Library, args []string, out io.Writer) error {
	var song, add, remove []string
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "+") && len(a) > 1:
			add = append(add, a[1:])
		case strings.HasPrefix(a, "-") && len(a) > 1 && len(song) > 0:
			remove = append(remove, a[1:])
		default:
			song = append(song, a)
		}
	}
	if len(song) == 0 || len(add)+len(remove) == 0 {
		return errors.New("tag needs a song and +tags to add or -tags to remove")
	}
	return changeSong(lib, strings.Join(song, " "), func(t *library.Track) error {
		var err error
		t.Tags, err = library.Retag(t.Tags, add, remove)
		return err
	}, out)
}

// enrichCommand turns the background lookups on or off, or runs them once now.
func enrichCommand(lib *library.Library, args []string, stdio IO) error {
	all := false
	for _, a := range args {
		switch a {
		case "--on", "--off":
			on := a == "--on"
			if err := lib.UpdateSettings(func(s *library.Settings) { s.Enrich = &on }); err != nil {
				return err
			}
			fmt.Fprintf(stdio.Out, "Looking up genres and moods in the background: %s.\n", map[bool]string{true: "on", false: "off"}[on])
			return nil
		case "--all":
			all = true
		default:
			return fmt.Errorf("enrich takes --all, --on or --off, not %s", a)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	e := newEnricher(lib.Settings())
	done := 0
	for _, t := range tracks {
		if !all && !enrich.Due(t, timeNow()) {
			continue
		}
		saved, err := e.Save(ctx, lib, t)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			fmt.Fprintf(stdio.Out, "%3d. %s: %v\n", t.N, t.Name(), err)
			continue
		}
		done++
		fmt.Fprintf(stdio.Out, "%3d. %s  %s\n", t.N, t.Name(), details(saved, library.Stat{}))
	}
	fmt.Fprintf(stdio.Out, "Looked up %d songs.\n", done)
	return nil
}

// lyricsLooker is swapped in tests, which never reach LRCLIB.
var lyricsLooker lyrics.Looker = lyrics.NewFetcher()

// lyricsCommand prints a song's lyrics, looking them up on LRCLIB when it never has been:
// the words alone, or with --synced the LRC text with timings.
func lyricsCommand(lib *library.Library, args []string, out io.Writer) error {
	synced, refresh := false, false
	var words []string
	for _, a := range args {
		switch a {
		case "--synced":
			synced = true
		case "--refresh":
			refresh = true
		default:
			words = append(words, a)
		}
	}
	if len(words) == 0 {
		return errors.New("lyrics needs a song number, id or text")
	}
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	t, err := library.One(tracks, strings.Join(words, " "))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	song, err := lyrics.ForTrack(ctx, lib, lyricsLooker, t, refresh)
	if err != nil {
		return fmt.Errorf("looking up the lyrics of %s: %w", t.Name(), err)
	}
	switch {
	case synced && song.Synced != "":
		fmt.Fprintln(out, strings.TrimSpace(song.Synced))
	case synced && song.Plain != "":
		return fmt.Errorf("%s has lyrics without timings only; leave out --synced to see them", t.Name())
	case song.Text() != "":
		fmt.Fprintln(out, song.Text())
	default:
		return fmt.Errorf("no lyrics found for %s", t.Name())
	}
	return nil
}

// agentsCommand lists agent sessions, newest first, or with log every call, oldest first.
func agentsCommand(lib *library.Library, log bool, out io.Writer) error {
	events, _ := lib.AgentEvents(0)
	if len(events) == 0 {
		fmt.Fprintln(out, "No agent has connected yet. Connect Claude Code with: claude mcp add --scope user encore -- encore mcp")
		return nil
	}
	now := timeNow()
	if log {
		for _, e := range events {
			what := e.Summary
			switch {
			case e.Kind == library.AgentConnect:
				what = "connected from " + e.Folder
			case e.Kind == library.AgentDisconnect:
				what = "left"
			case e.Error != "":
				what = e.Tool + " failed: " + e.Error
			}
			who := e.Client
			if tag := e.Tag(); tag != "" {
				who += " " + tag
			}
			fmt.Fprintf(out, "%s  %-21s %s\n", e.At.Local().Format("Jan 2 15:04:05"), who, what)
		}
		return nil
	}
	for _, s := range library.AgentSessions(events) {
		fmt.Fprintln(out, tui.AgentLine(s, now))
		calls := s.Calls
		for _, c := range calls[max(len(calls)-3, 0):] {
			what := c.Summary
			if c.Error != "" {
				what = c.Tool + " failed: " + c.Error
			}
			fmt.Fprintf(out, "    %s\n", what)
		}
	}
	return nil
}
