package tui

import (
	"fmt"

	"encore/internal/protocol"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// queueRows is how many coming songs the queue box lists at once.
const queueRows = 12

// queueKey handles the queue box: j and k pick a coming song, or above them the playing one
// (cursor -1), J and K move it later or earlier, x removes it, E clears every coming song, S
// finds songs like the picked one.
func (m *Model) queueKey(msg tea.KeyMsg) tea.Cmd {
	upNext := m.state.Queue.UpNext
	top := 0
	if m.playingID() != "" {
		top = -1
	}
	onComing := m.queueCursor >= 0 && m.queueCursor < len(upNext)
	switch msg.String() {
	case "esc", "u", "q":
		m.mode = normal
	case "j", "down":
		m.queueCursor = min(m.queueCursor+1, max(len(upNext)-1, 0))
	case "k", "up":
		m.queueCursor = max(m.queueCursor-1, top)
	case "S":
		id := m.playingID()
		if onComing {
			id = upNext[m.queueCursor].ID
		}
		return m.findSimilar(m.trackByID(id))
	case "J", "K":
		if onComing {
			by := map[string]float64{"J": 1, "K": -1}[msg.String()]
			song := upNext[m.queueCursor]
			if m.request(protocol.Request{Cmd: protocol.Move, ID: song.ID, By: &by}, false) == nil {
				m.queueCursor += int(by)
			}
		}
	case "x", "delete":
		if onComing {
			song := upNext[m.queueCursor]
			if m.request(protocol.Request{Cmd: protocol.Dequeue, ID: song.ID}, false) == nil {
				m.status = "Took " + song.Title + " out of the queue"
			}
		}
	case "E":
		if m.request(protocol.Request{Cmd: protocol.Dequeue}, false) == nil {
			m.status = "Cleared what was coming in the queue"
		}
	}
	m.queueCursor = max(min(m.queueCursor, len(m.state.Queue.UpNext)-1), top)
	return nil
}

// queueBox shows the play queue: what is playing, then every song still to come.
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
		playing := "Playing"
		if m.state.Loop {
			playing += ", on loop"
		}
		body = append(body, m.st.dim.Render(playing),
			m.edge(m.queueCursor == -1)+m.st.note.Render("♪ ")+m.st.bright.Render(ansi.Truncate(name(m.state.Song.Artist, m.state.Song.Title), width-4, "…")), "")
	} else {
		body = append(body, m.st.dim.Render("Nothing playing"), "")
	}
	upNext := m.state.Queue.UpNext
	coming := fmt.Sprintf("Up next (%d)", len(upNext))
	if m.state.Shuffle {
		coming += ", shuffled"
	}
	body = append(body, m.st.dim.Render(coming))
	if len(upNext) == 0 {
		end := "nothing more: the music stops after this"
		if m.state.Loop {
			end = "nothing more: this song repeats until . turns loop off"
		}
		body = append(body, "  "+m.st.faint.Render(end),
			"  "+m.st.faint.Render("e adds a song, P plays the whole list"))
	}
	start := max(0, min(m.queueCursor-queueRows/2, len(upNext)-queueRows))
	for i := start; i < min(len(upNext), start+queueRows); i++ {
		s := upNext[i]
		row := fmt.Sprintf("%d. %s", i+1, name(s.Artist, s.Title))
		body = append(body, m.edge(i == m.queueCursor)+m.st.text.Render(ansi.Truncate(row, width-2, "…")))
	}
	if more := len(upNext) - (start + queueRows); more > 0 {
		body = append(body, "  "+m.st.faint.Render(fmt.Sprintf("and %d more", more)))
	}
	hint := m.keyHints([][2]string{{"J/K", "move"}, {"x", "remove"}, {"E", "clear"}, {"S", "similar"}, {"esc", "close"}})
	return m.box("Queue", body, hint)
}
