package tui

import (
	"context"
	"fmt"

	"encore/internal/enrich"
	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// SimilarFinder looks up songs like one in the library; enrich.Finder does.
type SimilarFinder interface {
	Similar(ctx context.Context, seed library.Track, tracks []library.Track, limit int) ([]enrich.Candidate, error)
}

type similarMsg struct {
	seed  library.Track
	found []enrich.Candidate
	err   error
}

func (m *Model) UseSimilar(f SimilarFinder) { m.similar = f }

// findSimilar starts looking up songs like seed, off the update loop.
func (m *Model) findSimilar(seed library.Track) tea.Cmd {
	if seed.ID == "" {
		return nil
	}
	m.status = "Finding songs like " + seed.Name() + "…"
	finder, tracks := m.similar, m.tracks
	return func() tea.Msg {
		found, err := finder.Similar(context.Background(), seed, tracks, 0)
		return similarMsg{seed: seed, found: found, err: err}
	}
}

// gotSimilar opens the checklist over the song list or the queue box; anywhere else it would
// take over a box or prompt the person is in the middle of.
func (m *Model) gotSimilar(msg similarMsg) {
	switch {
	case msg.err != nil:
		m.alert("Couldn't find songs like " + msg.seed.Name() + ": " + msg.err.Error())
	case len(msg.found) == 0:
		m.alert("No songs like " + msg.seed.Name() + " turned up")
	case m.mode != normal && m.mode != queueOpen:
		m.alert("Songs like " + msg.seed.Name() + " are ready: press S again")
	default:
		m.mode, m.status = similarOpen, ""
		m.similarSeed, m.similarFound, m.similarCursor = msg.seed, msg.found, 0
		m.similarTicked = make([]bool, len(msg.found))
	}
}

// similarKey downloads with tea.Sequence, so the songs reach the queue in the checklist's
// order and yt-dlp runs once at a time.
func (m *Model) similarKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		m.mode = normal
	case "j", "down":
		m.similarCursor = min(m.similarCursor+1, len(m.similarFound)-1)
	case "k", "up":
		m.similarCursor = max(m.similarCursor-1, 0)
	case " ":
		if m.similarFound[m.similarCursor].LibraryID == "" {
			m.similarTicked[m.similarCursor] = !m.similarTicked[m.similarCursor]
		}
	case "a":
		for i, c := range m.similarFound {
			m.similarTicked[i] = c.LibraryID == ""
		}
	case "enter":
		m.mode = normal
		var cmds []tea.Cmd
		for i, c := range m.similarFound {
			if m.similarTicked[i] {
				cmds = append(cmds, m.add(c.Fetch))
			}
		}
		if len(cmds) == 0 {
			return nil
		}
		m.status = fmt.Sprintf("Downloading %d songs like %s…", len(cmds), m.similarSeed.Name())
		return tea.Sequence(cmds...)
	}
	return nil
}

func (m *Model) similarBox() []string {
	const width = 72
	rows := max(m.height-12, 3)
	found := m.similarFound
	inLibrary := 0
	for _, c := range found {
		if c.LibraryID != "" {
			inLibrary++
		}
	}
	summary := fmt.Sprintf("%d songs, %d in your library", len(found), inLibrary)
	if inLibrary == len(found) {
		summary = "All of these are in your library already"
	}
	body := []string{m.st.dim.Render(summary), ""}
	start := max(0, min(m.similarCursor-rows/2, len(found)-rows))
	for i := start; i < min(len(found), start+rows); i++ {
		c := found[i]
		mark, why := "[ ] ", c.Reason
		switch {
		case c.LibraryID != "":
			mark, why = "[·] ", "in library; "+c.Reason
		case m.similarTicked[i]:
			mark = "[x] "
		}
		row := m.st.key.Render(mark) + m.st.text.Render(c.Name()) + "  " + m.st.dim.Render(why)
		body = append(body, m.edge(i == m.similarCursor)+ansi.Truncate(row, width-2, "…"))
	}
	if more := len(found) - (start + rows); more > 0 {
		body = append(body, "  "+m.st.faint.Render(fmt.Sprintf("and %d more", more)))
	}
	hint := m.keyHints([][2]string{{"space", "tick"}, {"a", "tick all"}, {"enter", "download"}, {"esc", "cancel"}})
	return m.box(ansi.Truncate("Songs like "+m.similarSeed.Name(), width-4, "…"), body, hint)
}

func (m *Model) trackByID(id string) library.Track {
	for _, t := range m.tracks {
		if t.ID == id {
			return t
		}
	}
	return library.Track{}
}
