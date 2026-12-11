package tui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"tapedeck/internal/library"
	"tapedeck/internal/player"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	seekStep     = 5
	longSeekStep = 30
	volumeStep   = 0.1
	// tickInterval is fast enough for the visualizer to move smoothly.
	tickInterval = 50 * time.Millisecond
)

type Player interface {
	Play(path string, duration float64) error
	TogglePause()
	Seek(delta float64) error
	ChangeVolume(delta float64) float64
	Volume() float64
	Stop()
	State() player.State
	Position() float64
	Samples(count int) []float64
	Done() <-chan struct{}
}

type Fetcher interface {
	Fetch(ctx context.Context, input string) (library.Track, error)
}

type mode int

const (
	normal mode = iota
	filtering
	adding
	renaming
	confirmDelete
	picking
	naming
	renamingPlaylist
	confirmDeletePlaylist
	helping
	choosingTheme
)

type (
	tickMsg    struct{}
	doneMsg    struct{}
	fetchedMsg struct {
		input string
		track library.Track
		err   error
	}
	importedMsg struct {
		copied, skipped int
		err             error
	}
)

type Model struct {
	lib     *library.Library
	leaf    *library.Library
	player  Player
	fetcher Fetcher

	tracks    []library.Track
	source    []library.Track
	visible   []library.Track
	playlists []library.Playlist
	playlist  *library.Playlist
	picker    picker
	cursor    int
	offset    int
	width     int
	height    int

	mode    mode
	input   textinput.Model
	filter  string
	pending library.Track

	playing  library.Track
	shuffle  bool
	fetching []string
	status   string
	levels   []float64
	peaks    []float64
	title    string
	theme    theme
	// themeBefore is the theme to put back when the picker is cancelled.
	themeBefore theme
	themeCursor int
	st          styles
	viz         visualizer
}

// New builds the model. leaf is leaf's own cache, the source for import.
func New(lib, leaf *library.Library, p Player, f Fetcher) *Model {
	input := textinput.New()
	input.CharLimit = 500
	m := &Model{lib: lib, leaf: leaf, player: p, fetcher: f, input: input, height: 24, width: 80}
	m.useTheme(themeNamed(lib.Settings().Theme))
	m.reload()
	return m
}

func (m *Model) PlayFirst(query string) error {
	t, err := library.One(m.tracks, query)
	if err != nil {
		return err
	}
	m.selectID(t.ID)
	return m.play(t)
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(tick(), m.waitDone())
}

func tick() tea.Cmd {
	return tea.Tick(tickInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *Model) waitDone() tea.Cmd {
	done := m.player.Done()
	return func() tea.Msg {
		<-done
		return doneMsg{}
	}
}

func (m *Model) reload() {
	tracks, err := m.lib.Load()
	if err != nil {
		m.status = err.Error()
	}
	m.tracks = tracks
	m.loadPlaylists()
	m.applyFilter()
}

func (m *Model) applyFilter() {
	selected := m.selected().ID
	if m.filter == "" {
		m.visible = m.source
	} else {
		m.visible = matching(m.source, m.filter)
	}
	m.cursor = 0
	if selected != "" {
		m.selectID(selected)
	}
	m.clamp()
}

func (m *Model) selectID(id string) {
	for i, t := range m.visible {
		if t.ID == id {
			m.cursor = i
			m.clamp()
			return
		}
	}
}

func (m *Model) selected() library.Track {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return library.Track{}
	}
	return m.visible[m.cursor]
}

func (m *Model) listHeight() int {
	return max(m.height-2, 1)
}

// pageSize is how many songs the list shows: two lines each, under a heading.
func (m *Model) pageSize() int {
	return max((m.listHeight()-2)/2, 1)
}

func (m *Model) clamp() {
	m.cursor = min(max(m.cursor, 0), max(len(m.visible)-1, 0))
	h := m.pageSize()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	m.offset = max(min(m.offset, len(m.visible)-h), 0)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.Width = max(msg.Width-20, 10)
		m.clamp()
		return m, nil
	case tickMsg:
		m.listen()
		return m, tea.Batch(tick(), m.windowTitle())
	case doneMsg:
		m.advance(1)
		return m, m.waitDone()
	case fetchedMsg:
		return m, m.fetched(msg)
	case importedMsg:
		if msg.err != nil {
			m.status = "Import failed: " + msg.err.Error()
		} else {
			m.status = fmt.Sprintf("Imported %d songs from leaf, %d already here", msg.copied, msg.skipped)
		}
		m.reload()
		return m, nil
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *Model) useTheme(t theme) {
	m.theme, m.st = t, newStyles(t)
}

// listen measures the spectrum of what is playing for the next frame.
func (m *Model) listen() {
	if m.viz != vizSpectrum {
		return
	}
	bars := (min(min(m.stageWidth()-8, maxStageWidth), maxBarsWidth) + 1) / 2
	m.levels = bandLevels(m.player.Samples(spectrumSamples), bars)
	m.peaks = fallPeaks(m.peaks, m.levels)
}

// windowTitle names the playing song in the terminal's title bar when it changes.
func (m *Model) windowTitle() tea.Cmd {
	title := "tapedeck"
	if m.playing.ID != "" && m.player.State() != player.Stopped {
		title = "♪ " + m.playing.Title
	}
	if title == m.title {
		return nil
	}
	m.title = title
	return tea.SetWindowTitle(title)
}

func (m *Model) key(msg tea.KeyMsg) tea.Cmd {
	if msg.Type == tea.KeyCtrlC {
		m.player.Stop()
		return tea.Quit
	}
	switch m.mode {
	case filtering:
		return m.filterKey(msg)
	case adding, renaming:
		return m.promptKey(msg)
	case confirmDelete:
		m.mode = normal
		if msg.String() == "y" {
			m.delete(m.pending)
		} else {
			m.status = "Kept " + m.pending.Name()
		}
		return nil
	case picking:
		return m.pickerKey(msg)
	case naming, renamingPlaylist:
		return m.playlistPromptKey(msg)
	case confirmDeletePlaylist:
		return m.confirmDeletePlaylistKey(msg)
	case helping:
		return m.helpKey(msg)
	case choosingTheme:
		return m.themeKey(msg)
	}
	// Keys typed faster than a frame arrive as one message; each is its own command.
	if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste {
		var cmds []tea.Cmd
		for _, r := range msg.Runes {
			cmds = append(cmds, m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}))
		}
		return tea.Batch(cmds...)
	}
	return m.normalKey(msg)
}

func (m *Model) normalKey(msg tea.KeyMsg) tea.Cmd {
	m.status = ""
	switch msg.String() {
	case "q":
		m.player.Stop()
		return tea.Quit
	case "j", "down":
		m.cursor++
	case "k", "up":
		m.cursor--
	case "g", "home":
		m.cursor = 0
	case "G", "end":
		m.cursor = len(m.visible) - 1
	case "ctrl+d", "pgdown":
		m.cursor += m.pageSize() / 2
	case "ctrl+u", "pgup":
		m.cursor -= m.pageSize() / 2
	case "enter":
		if t := m.selected(); t.ID != "" {
			m.report(m.play(t))
		}
	case " ":
		m.player.TogglePause()
	case "left", "h":
		m.report(m.player.Seek(-seekStep))
	case "right", "l":
		m.report(m.player.Seek(seekStep))
	case "H":
		m.report(m.player.Seek(-longSeekStep))
	case "L":
		m.report(m.player.Seek(longSeekStep))
	case "+", "=":
		m.player.ChangeVolume(volumeStep)
	case "-":
		m.player.ChangeVolume(-volumeStep)
	case "n":
		m.advance(1)
	case "p":
		m.advance(-1)
	case "s":
		m.shuffle = !m.shuffle
	case "T":
		m.openThemes()
	case "v":
		m.viz = (m.viz + 1) % visualizer(len(vizNames))
		m.status = "Visualizer: " + vizNames[m.viz]
		m.listen()
		m.clamp()
	case "/":
		m.mode = filtering
		m.input.Prompt = "/"
		m.input.SetValue(m.filter)
		m.input.CursorEnd()
		return m.input.Focus()
	case "esc":
		m.filter = ""
		m.applyFilter()
	case "a":
		m.mode = adding
		m.input.Prompt = "Add (words or link): "
		m.input.SetValue("")
		return m.input.Focus()
	case "r":
		t := m.selected()
		if t.ID == "" {
			return nil
		}
		m.pending = t
		m.mode = renaming
		m.input.Prompt = "Rename (Artist - Title): "
		m.input.SetValue(t.Name())
		m.input.CursorEnd()
		return m.input.Focus()
	case "d", "delete":
		t := m.selected()
		if t.ID == "" {
			return nil
		}
		m.pending = t
		m.mode = confirmDelete
		m.status = "Delete " + t.Name() + " from the library? y/n"
		if len(m.playlists) > 0 {
			m.status = "Delete " + t.Name() + " from the library and every playlist? y/n"
		}
	case "i":
		m.status = "Importing from leaf…"
		return m.importLeaf()
	case "R":
		m.reload()
		m.status = fmt.Sprintf("%d songs", len(m.tracks))
	case "?":
		m.mode = helping
	case "tab":
		m.openPicker(pickSource)
	case "o":
		if m.selected().ID != "" {
			m.openPicker(pickAddTo)
		}
	case "x", "J", "K":
		return m.playlistEditKey(msg.String())
	}
	m.clamp()
	return nil
}

func (m *Model) filterKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.filter = ""
		m.leavePrompt()
		m.applyFilter()
		return nil
	case tea.KeyEnter:
		m.leavePrompt()
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.filter = m.input.Value()
	m.applyFilter()
	return cmd
}

func (m *Model) promptKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.leavePrompt()
		return nil
	case tea.KeyEnter:
		value := strings.TrimSpace(m.input.Value())
		was := m.mode
		m.leavePrompt()
		if value == "" {
			return nil
		}
		if was == adding {
			return m.add(value)
		}
		m.rename(m.pending, value)
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

func (m *Model) leavePrompt() {
	m.mode = normal
	m.input.Blur()
}

func (m *Model) add(input string) tea.Cmd {
	m.fetching = append(m.fetching, input)
	m.status = "Finding " + input + "…"
	fetcher := m.fetcher
	return func() tea.Msg {
		t, err := fetcher.Fetch(context.Background(), input)
		return fetchedMsg{input: input, track: t, err: err}
	}
}

func (m *Model) fetched(msg fetchedMsg) tea.Cmd {
	for i, f := range m.fetching {
		if f == msg.input {
			m.fetching = append(m.fetching[:i], m.fetching[i+1:]...)
			break
		}
	}
	if msg.err != nil {
		m.status = "Couldn't add " + msg.input + ": " + msg.err.Error()
		return nil
	}
	m.reload()
	m.filter = ""
	m.applyFilter()
	m.selectID(msg.track.ID)
	m.status = "Added " + msg.track.Name()
	if t, err := m.lib.Get(msg.track.ID); err == nil {
		m.report(m.play(t))
	}
	return nil
}

func (m *Model) rename(t library.Track, value string) {
	artist, title, found := strings.Cut(value, " - ")
	if !found {
		artist, title = "", value
	}
	renamed, err := m.lib.Rename(t, artist, title)
	if err != nil {
		m.status = "Couldn't rename: " + err.Error()
		return
	}
	if m.playing.ID == renamed.ID {
		m.playing = renamed
	}
	m.reload()
	m.selectID(renamed.ID)
	m.status = "Renamed to " + renamed.Name()
}

func (m *Model) delete(t library.Track) {
	if m.playing.ID == t.ID {
		m.player.Stop()
		m.playing = library.Track{}
	}
	if err := m.lib.Delete(t); err != nil {
		m.status = "Couldn't delete: " + err.Error()
		return
	}
	cursor := m.cursor
	m.reload()
	m.cursor = cursor
	m.clamp()
	m.status = "Deleted " + t.Name()
}

func (m *Model) importLeaf() tea.Cmd {
	lib, leaf := m.lib, m.leaf
	return func() tea.Msg {
		copied, skipped, err := lib.Import(leaf)
		return importedMsg{copied, skipped, err}
	}
}

func (m *Model) play(t library.Track) error {
	if err := m.player.Play(t.Path, t.Duration); err != nil {
		m.playing = library.Track{}
		return fmt.Errorf("couldn't play %s: %w", t.Name(), err)
	}
	m.playing = t
	return nil
}

// advance moves through the visible list when the playing track is in it, else the shown
// playlist or library.
func (m *Model) advance(step int) {
	list := m.visible
	if indexOf(list, m.playing.ID) < 0 {
		list = m.source
	}
	if indexOf(list, m.playing.ID) < 0 && m.playlist == nil {
		list = m.tracks
	}
	if len(list) == 0 {
		return
	}
	i := indexOf(list, m.playing.ID)
	switch {
	case m.shuffle && len(list) > 1:
		next := rand.IntN(len(list) - 1)
		if next >= i && i >= 0 {
			next++
		}
		i = next
	case i < 0:
		i = 0
	default:
		i = (i + step + len(list)) % len(list)
	}
	m.selectID(list[i].ID)
	m.report(m.play(list[i]))
}

func indexOf(list []library.Track, id string) int {
	for i, t := range list {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func (m *Model) report(err error) {
	if err != nil {
		m.status = err.Error()
	}
}

// matching filters on text alone; a typed digit narrowing to one list number would surprise.
func matching(tracks []library.Track, filter string) []library.Track {
	q := strings.ToLower(strings.TrimSpace(filter))
	var out []library.Track
	for _, t := range tracks {
		if strings.Contains(strings.ToLower(t.Artist+" "+t.Title), q) {
			out = append(out, t)
		}
	}
	return out
}
