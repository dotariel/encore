package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"encore/internal/library"
	"encore/internal/lyrics"

	tea "github.com/charmbracelet/bubbletea"
)

// infoKey handles the song info modal: f and F like and dislike the song it shows, and t
// edits its tags in the box, coming back to it after.
func (m *Model) infoKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "m", "q":
		m.mode = normal
	case "f":
		m.like(true)
	case "F":
		m.like(false)
	case "t":
		cmd := m.startTagging()
		m.afterTag = songInfo
		return cmd
	}
	return nil
}

// infoBox shows everything encore knows about the selected song.
func (m *Model) infoBox(now time.Time) []string {
	t := m.selected()
	if fresh, err := m.lib.Get(t.ID); err == nil {
		fresh.N, fresh.Size, fresh.On = t.N, t.Size, t.On
		t = fresh
	}
	none := m.st.faint.Render("—")
	row := func(label, value string) string {
		if value == "" {
			value = none
		}
		return m.st.dim.Render(padRight(label, 10)) + m.st.text.Render(value)
	}
	head := t.Artist
	if t.Album != "" {
		head += " · " + t.Album
	}
	if t.Year > 0 {
		head += fmt.Sprintf(" (%d)", t.Year)
	}
	body := []string{m.st.bright.Render(t.Title), m.st.dim.Render(head), ""}
	body = append(body,
		row("Sound", soundLine(t.Analysis)),
		row("Words", m.wordsLine(t)),
		row("Genres", strings.Join(t.Genres, ", ")),
		row("Moods", strings.Join(t.Moods, ", ")),
		row("Shelf", shelfLine(t)),
		row("Tags", tagsLine(t.Tags)),
		row("Liked", likedLine(t.Liked)),
		row("Listens", listensLine(m.lib.Stats()[t.ID], now)),
		row("Note", t.Description),
		"",
		row("File", fileLine(t)),
	)
	hint := m.keyHints([][2]string{{"f", "like"}, {"F", "dislike"}, {"t", "tags"}, {"esc", "close"}})
	if m.mode == tagging {
		hint = m.input.View()
	}
	return m.box("Song info", body, hint)
}

func soundLine(f *library.Features) string {
	if f == nil || f.V == 0 {
		return "not measured yet"
	}
	var parts []string
	if f.BPM > 0 {
		sure := "unsure"
		if f.BPMConfidence >= 0.5 {
			sure = "sure"
		}
		parts = append(parts, fmt.Sprintf("%d bpm (%s)", f.BPM, sure))
	}
	parts = append(parts, fmt.Sprintf("energy %.2f", f.Energy), fmt.Sprintf("brightness %.2f", f.Brightness))
	if f.Key != "" {
		parts = append(parts, f.Key+" "+f.Mode)
	}
	parts = append(parts, fmt.Sprintf("intro %.0fs", f.Intro), fmt.Sprintf("range %.1f LU", f.LRA))
	return strings.Join(parts, " · ")
}

func (m *Model) wordsLine(t library.Track) string {
	words := "not known"
	if v, ok := t.IsInstrumental(); ok {
		words = map[bool]string{true: "instrumental", false: "has words"}[v]
	}
	s := lyrics.Cached(m.lib, t.ID)
	switch {
	case s.Synced != "":
		return words + " · timed lyrics"
	case s.Plain != "":
		return words + " · lyrics without timings"
	case s.Known:
		return words + " · no lyrics found"
	}
	return words + " · lyrics not looked up"
}

func tagsLine(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	return tagList(tags)
}

func likedLine(liked *bool) string {
	switch {
	case liked == nil:
		return ""
	case *liked:
		return "♥ liked"
	}
	return "disliked: agents won't pick it"
}

func listensLine(s library.Stat, now time.Time) string {
	if s.Plays == 0 {
		return "never played"
	}
	line := fmt.Sprintf("%d plays · %d full · %d skips", s.Plays, s.Full, s.Skips)
	if s.LastPlayed != nil {
		line += " · last " + ago(now.Sub(*s.LastPlayed))
	}
	if s.ByAgent > 0 {
		line += fmt.Sprintf(" · %d by an agent", s.ByAgent)
	}
	return line
}

// ago says how long ago, in the largest whole unit.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(math.Floor(d.Hours()/24)))
}

func fileLine(t library.Track) string {
	parts := []string{FormatDuration(t.Duration), fmt.Sprintf("%.1f MB", float64(t.Size)/1e6)}
	if t.Gain != nil {
		parts = append(parts, fmt.Sprintf("leveled %+.1f dB", *t.Gain))
	}
	parts = append(parts, t.ID)
	if t.Enriched != "" {
		parts = append(parts, "looked up "+t.Enriched)
	}
	return strings.Join(parts, " · ")
}
