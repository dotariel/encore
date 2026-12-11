package tui

import (
	"fmt"

	"encore/internal/library"
	"encore/internal/protocol"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// queueShown is how many of the queue's own songs the modal lists after up next.
const queueShown = 8

// queueKey handles the queue modal: j and k pick an up-next song, x removes it, E clears
// them all.
func (m *Model) queueKey(msg tea.KeyMsg) tea.Cmd {
	upNext := m.state.Queue.UpNext
	switch msg.String() {
	case "esc", "u", "q":
		m.mode = normal
	case "j", "down":
		m.queueCursor = min(m.queueCursor+1, max(len(upNext)-1, 0))
	case "k", "up":
		m.queueCursor = max(m.queueCursor-1, 0)
	case "x", "delete":
		if m.queueCursor < len(upNext) {
			song := upNext[m.queueCursor]
			if m.request(protocol.Request{Cmd: protocol.Dequeue, ID: song.ID}, false) == nil {
				m.status = "Took " + song.Title + " out of up next"
			}
		}
	case "E":
		if m.request(protocol.Request{Cmd: protocol.Dequeue}, false) == nil {
			m.status = "Cleared up next"
		}
	}
	m.queueCursor = min(m.queueCursor, max(len(m.state.Queue.UpNext)-1, 0))
	return nil
}

// queueBox shows what is playing, the songs queued to play next, and the songs that follow
// from the list the music plays from.
func (m *Model) queueBox() []string {
	const width = 56
	name := func(artist, title string) string {
		if artist == "" {
			return title
		}
		return artist + " - " + title
	}
	var body []string
	if id := m.playingID(); id != "" {
		body = append(body, m.st.dim.Render("Playing"),
			"  "+m.st.key.Render("♪ ")+m.st.bright.Render(ansi.Truncate(name(m.state.Song.Artist, m.state.Song.Title), width-4, "…")), "")
	} else {
		body = append(body, m.st.dim.Render("Nothing playing"), "")
	}
	upNext := m.state.Queue.UpNext
	body = append(body, m.st.dim.Render(fmt.Sprintf("Up next (%d)", len(upNext))))
	if len(upNext) == 0 {
		body = append(body, "  "+m.st.faint.Render("nothing queued: e on a song in the list queues it"))
	}
	for i, s := range upNext {
		row := fmt.Sprintf("%d. %s", i+1, name(s.Artist, s.Title))
		body = append(body, m.edge(i == m.queueCursor)+m.st.text.Render(ansi.Truncate(row, width-2, "…")))
	}
	body = append(body, "")
	source := m.state.Queue.Source
	if v, ok := library.ParseView(source); ok {
		source = v.Name()
	} else if source == "" {
		source = "All songs"
	}
	if m.state.Queue.Filter != "" {
		source += "  /" + m.state.Queue.Filter
	}
	if m.state.Shuffle {
		body = append(body, m.st.dim.Render("Then shuffling from "+source))
	} else {
		then := m.queueNext(queueShown)
		body = append(body, m.st.dim.Render("Then from "+source))
		if len(then) == 0 {
			body = append(body, "  "+m.st.faint.Render("nothing more"))
		}
		for _, t := range then {
			body = append(body, "  "+m.st.faint.Render(ansi.Truncate(t.Name(), width-2, "…")))
		}
	}
	hint := m.keyHints([][2]string{{"x", "remove"}, {"E", "clear"}, {"esc", "close"}})
	return m.box("Queue", body, hint)
}

// queueNext lists the songs that follow the playing one in the list it plays from, wrapping
// round as the server does.
func (m *Model) queueNext(n int) []library.Track {
	q := m.state.Queue
	if q.Length == 0 || q.Index < 0 {
		return nil
	}
	songs := m.tracks
	if q.Source != "" {
		p, err := m.lib.Playlist(q.Source)
		if err != nil {
			return nil
		}
		songs = p.Songs(m.tracks)
	}
	if q.Filter != "" {
		songs = library.Match(songs, q.Filter)
	}
	if len(songs) == 0 {
		return nil
	}
	var out []library.Track
	for i := 1; i <= min(n, len(songs)-1); i++ {
		out = append(out, songs[(q.Index+i)%len(songs)])
	}
	return out
}
