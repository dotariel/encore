package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"encore/internal/client"
	"encore/internal/fetch"
	"encore/internal/library"
	"encore/internal/lyrics"
	"encore/internal/protocol"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	seekStep     = 5
	longSeekStep = 30
	volumeStep   = 0.1
	// tickInterval is fast enough for the visualizer to move smoothly.
	tickInterval = 50 * time.Millisecond
	// A message fades in, holds, then fades out of the status line.
	statusFadeIn  = 200 * time.Millisecond
	statusHold    = 3 * time.Second
	statusFadeOut = 800 * time.Millisecond
)

// Server is the playback server, through internal/client. With start set, a request
// starts the server when none is running.
type Server interface {
	Do(req protocol.Request, start bool) (protocol.Reply, error)
}

type Fetcher interface {
	Fetch(ctx context.Context, input string) (library.Track, error)
	Import(ctx context.Context, path string, each func(fetch.Imported)) error
}

// LyricsFetcher asks LRCLIB about a song; lyrics.Fetcher does.
type LyricsFetcher interface {
	Lookup(ctx context.Context, artist, title string, duration float64) (lyrics.Answer, error)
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
	settingsOpen
	editingSetting
	tagging
	songInfo
	queueOpen
	agentsOpen
	similarOpen
	shelving
)

type (
	tickMsg  struct{}
	frameMsg struct {
		asked int
		reply protocol.Reply
		err   error
	}
	fetchedMsg struct {
		input string
		track library.Track
		err   error
	}
	importedMsg struct {
		copied, skipped int
		err             error
	}
	importedFilesMsg struct {
		folder               string
		added, kept, skipped int
		err                  error
	}
	lyricsMsg struct {
		id     string
		answer lyrics.Answer
		err    error
	}
)

type Model struct {
	lib     *library.Library
	leaf    *library.Library
	server  Server
	fetcher Fetcher
	lyrics  LyricsFetcher

	tracks    []library.Track
	source    []library.Track
	visible   []library.Track
	playlists []library.Playlist
	playlist  *library.Playlist
	view      *library.View
	picker    picker
	// rows are the visible songs as drawn, with the shelves' headings and without the songs
	// of folded shelves; cursor and offset index them.
	rows   []listRow
	cursor int
	offset int
	// boxed is the ID of the song the info box or the add-to-playlist picker is about.
	boxed  string
	width  int
	height int

	mode    mode
	input   textinput.Model
	filter  string
	pending library.Track

	// state is the server's, as of the last reply; samples are the audio it last sent.
	state   protocol.State
	samples []float64
	// heard is the ID of the last song seen playing, kept through a stop so the cursor can
	// follow the music from it.
	heard string
	// serverGone is set when the server stops answering, until a playback key starts one.
	serverGone bool
	// framing is set while a frame request is on its way. asked counts every other request,
	// so a frame reply that left the server before one of them is dropped instead of rolling
	// back what it changed.
	framing bool
	asked   int
	// settings and playing (the playing song's details) are what the view draws from, so
	// drawing reads no file.
	settings library.Settings
	playing  library.Track
	// songFor is the song the outline and lines below belong to.
	songFor  string
	outline  []byte
	lines    lyrics.Lines
	finding  map[string]bool
	captions bool
	fetching []string
	status   string
	// statusShown is the message the fade belongs to, statusAt when it appeared and
	// statusFade how visible it is, from 0 to 1.
	statusShown string
	statusAt    time.Time
	statusFade  float64
	// statusStays is the message alert showed; while it is the status, it does not fade.
	statusStays string
	levels      []float64
	peaks       []float64
	title       string
	theme       theme
	// themeBefore is the theme to put back when the picker is cancelled.
	themeBefore theme
	themeCursor int
	st          styles
	viz         visualizer
	// settingCursor and settingSet belong to the settings modal and its text prompt.
	settingCursor int
	settingSet    func(*library.Settings, string)
	// afterTag is the mode the tag prompt returns to: the song info box when it opened it.
	afterTag mode
	// listHidden gives the stage the whole width; b toggles it.
	listHidden bool
	// queueCursor picks an up-next song in the queue modal.
	queueCursor int
	// agentOffset is how far into the agent log the player has read.
	agentOffset int64
	// similar finds songs like one for S; the checklist shows what it found for similarSeed.
	similar       SimilarFinder
	similarSeed   library.Track
	similarFound  []fetch.Candidate
	similarTicked []bool
	similarCursor int
}

// New builds the model. leaf is leaf's own cache, the source for import.
// New builds the model and shows what the server is playing, if anything: its queue's
// playlist and filter, with the cursor on the song.
func New(lib, leaf *library.Library, srv Server, f Fetcher, lf LyricsFetcher) *Model {
	input := textinput.New()
	input.CharLimit = 500
	m := &Model{lib: lib, leaf: leaf, server: srv, fetcher: f, lyrics: lf, input: input, height: 24, width: 80, finding: map[string]bool{}}
	settings := lib.Settings()
	m.useTheme(themeNamed(settings.Theme))
	m.captions = settings.CaptionsOn()
	m.viz = vizNamed(settings.Visualizer)
	m.listHidden = settings.HideList
	if info, err := os.Stat(lib.AgentLogPath()); err == nil {
		m.agentOffset = info.Size()
	}
	m.reload()
	m.request(protocol.Request{Cmd: protocol.GetState}, true)
	m.reattach()
	return m
}

func (m *Model) reattach() {
	if m.playingID() == "" {
		return
	}
	m.selectID(m.playingID())
}

// Notify shows msg in the status line until the next key or message.
func (m *Model) Notify(msg string) { m.alert(msg) }

// alert shows msg in the status line until the next key or message instead of letting it fade, so an
// error or a warning isn't missed by someone looking away.
func (m *Model) alert(msg string) { m.status, m.statusStays = msg, msg }

func (m *Model) PlayFirst(query string) error {
	t, err := library.One(m.tracks, query)
	if err != nil {
		return err
	}
	m.selectID(t.ID)
	return m.play(t)
}

func (m *Model) Init() tea.Cmd {
	return tick()
}

func tick() tea.Cmd {
	return tea.Tick(tickInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

// request sends req and takes the state from the reply. A refused request's error goes to
// the status line and is returned.
func (m *Model) request(req protocol.Request, start bool) error {
	m.asked++
	reply, err := m.server.Do(req, start)
	m.take(reply, err)
	return err
}

// take applies a reply: its state, and whether the server is still there.
func (m *Model) take(reply protocol.Reply, err error) {
	if reply.State != nil {
		m.setState(*reply.State)
	}
	switch {
	case errors.Is(err, client.ErrNoServer):
		m.serverGone, m.state, m.samples = true, protocol.State{State: protocol.Stopped}, nil
	case err != nil:
		m.alert(err.Error())
	default:
		m.serverGone = false
	}
}

// setState takes a new state: the cursor follows a change of song unless the person moved it
// off the last one, and a change in the server's library count means someone else changed
// the library.
func (m *Model) setState(st protocol.State) {
	before, count, follow := m.playingID(), m.state.Library, m.onHeard()
	m.state = st
	if st.Library != count {
		m.reload()
		// The server may have just analyzed the song, so its outline is read again.
		m.songFor = ""
	}
	if id := m.playingID(); id != "" && id != before {
		m.findPlaying()
		m.heard = id
		if follow {
			m.selectID(id)
		}
	}
}

// onHeard reports whether the cursor is on the last song heard, or on the heading of the
// folded shelf that holds it.
func (m *Model) onHeard() bool {
	if m.heard == "" {
		return false
	}
	r := m.row()
	if r.shelf != "" {
		return !m.isOpen(r.shelf) && m.trackByID(m.heard).On == r.shelf
	}
	return r.track.ID == m.heard
}

// goToPlaying puts the cursor on the playing song, opening its shelf, or going to All songs
// when the list shown lacks it.
func (m *Model) goToPlaying() {
	t := m.trackByID(m.playingID())
	if t.ID == "" {
		m.status = "No song from the library is playing"
		return
	}
	m.showList()
	m.status = "On the playing song: " + t.Name()
	if !slices.ContainsFunc(m.visible, func(v library.Track) bool { return v.ID == t.ID }) {
		m.show(nil)
	}
	if m.shelved() && !m.isOpen(t.On) {
		m.foldShelfNamed(t.On)
	}
	m.selectID(t.ID)
}

// findPlaying keeps the playing song's details from the list the player read last.
func (m *Model) findPlaying() {
	id := m.playingID()
	m.playing = library.Track{}
	for _, t := range m.tracks {
		if t.ID == id {
			m.playing = t
			return
		}
	}
}

func (m *Model) playingID() string {
	if m.state.Song == nil || m.state.State == protocol.Stopped {
		return ""
	}
	return m.state.Song.ID
}

// changed tells a running server the library changed on disk; with none running there is
// nobody to tell.
func (m *Model) changed() {
	if !m.serverGone {
		m.request(protocol.Request{Cmd: protocol.Reload}, false)
	}
}

func (m *Model) reload() {
	tracks, err := m.lib.Load()
	if err != nil {
		m.alert(err.Error())
	}
	m.tracks = tracks
	m.settings = m.lib.Settings()
	m.findPlaying()
	m.loadPlaylists()
	m.applyFilter()
}

// updateSettings saves a change to the settings and keeps the view's copy of them current.
func (m *Model) updateSettings(change func(*library.Settings)) error {
	err := m.lib.UpdateSettings(change)
	m.settings = m.lib.Settings()
	return err
}

func (m *Model) applyFilter() {
	was := m.row()
	if m.filter == "" {
		m.visible = m.source
	} else {
		m.visible = library.Match(m.source, m.filter)
	}
	m.layRows()
	m.cursor = 0
	if was.shelf != "" {
		m.selectShelf(was.shelf)
	} else if was.track.ID != "" {
		m.selectID(was.track.ID)
	}
	m.clamp()
}

// selectID moves to a song, or to its shelf's heading when the shelf is folded, so a change
// of song never unfolds what the person folded.
func (m *Model) selectID(id string) {
	for i, r := range m.rows {
		if r.track.ID == id {
			m.cursor = i
			m.clamp()
			return
		}
	}
	for _, t := range m.visible {
		if t.ID == id {
			m.selectShelf(t.On)
			return
		}
	}
}

// selected is the song the song keys act on: the one an open box is about, else the playing
// song while the list is hidden, since the cursor is out of sight, else the cursor's, or an
// empty one on a shelf's heading. A box can't go by the cursor, which can move while it is open.
func (m *Model) selected() library.Track {
	info := m.mode == songInfo || m.mode == tagging && m.afterTag == songInfo
	switch {
	case info || m.picker.open && m.picker.purpose == pickAddTo:
		return m.trackByID(m.boxed)
	case m.listHidden:
		return m.trackByID(m.playingID())
	}
	return m.row().track
}

// listHeight is the rows the list or the picker gets: the window less the name, tagline and
// space above it and the key hints below.
func (m *Model) listHeight() int {
	return max(m.height-logoRows-1, 1)
}

// rowLines is how many lines the list has for its rows, under the heading.
func (m *Model) rowLines() int {
	return max(m.listHeight()-2, 2)
}

// pageSize is how many songs fit in the list.
func (m *Model) pageSize() int {
	return m.rowLines() / 2
}

// clamp keeps the cursor on a row and the row on screen, with no blank space under the last
// row while rows above are scrolled off.
func (m *Model) clamp() {
	m.cursor = min(max(m.cursor, 0), max(len(m.rows)-1, 0))
	m.offset = min(max(m.offset, 0), m.cursor)
	used := 0
	for i := m.cursor; i >= m.offset && i < len(m.rows); i-- {
		if used += m.rows[i].height(); used > m.rowLines() {
			m.offset = i + 1
			break
		}
	}
	below := 0
	for i := m.offset; i < len(m.rows); i++ {
		below += m.rows[i].height()
	}
	for m.offset > 0 && below+m.rows[m.offset-1].height() <= m.rowLines() {
		m.offset--
		below += m.rows[m.offset].height()
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.Width = max(msg.Width-20, 10)
		m.clamp()
		return m, nil
	case tickMsg:
		frame := m.frame()
		m.listen()
		m.watchAgents()
		m.ageStatus(time.Now())
		return m, tea.Batch(frame, tick(), m.windowTitle(), m.followSong())
	case frameMsg:
		m.framing = false
		if msg.asked == m.asked {
			m.samples = protocol.DecodeSamples(msg.reply.Samples)
			m.take(msg.reply, msg.err)
		}
		return m, nil
	case lyricsMsg:
		m.gotLyrics(msg)
		return m, nil
	case importedFilesMsg:
		m.fetching = slices.DeleteFunc(m.fetching, func(f string) bool { return f == msg.folder })
		if msg.err != nil {
			m.alert("Couldn't import " + filepath.Base(msg.folder) + ": " + msg.err.Error())
		} else {
			m.status = fmt.Sprintf("Imported %d songs from %s, %d already here, %d skipped", msg.added, filepath.Base(msg.folder), msg.kept, msg.skipped)
		}
		m.reload()
		m.changed()
		return m, nil
	case fetchedMsg:
		return m, m.fetched(msg)
	case similarMsg:
		m.gotSimilar(msg)
		return m, nil
	case importedMsg:
		if msg.err != nil {
			m.alert("Import failed: " + msg.err.Error())
		} else {
			m.status = fmt.Sprintf("Imported %d songs from leaf, %d already here", msg.copied, msg.skipped)
		}
		m.reload()
		m.changed()
		return m, nil
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *Model) useTheme(t theme) {
	m.theme, m.st = t, newStyles(t)
}

// followSong loads the playing song's outline and cached lyrics when the song changes,
// and starts looking its lyrics up when captions are on and it has never been looked up.
func (m *Model) followSong() tea.Cmd {
	id := m.playingID()
	if id == m.songFor {
		return nil
	}
	m.songFor, m.outline, m.lines = id, nil, nil
	if id == "" {
		return nil
	}
	m.outline = m.lib.Outline(id)
	if lrc, known := m.lib.Lyrics(id); known {
		m.lines = lyrics.Parse(lrc)
		return nil
	}
	if !m.captions || m.finding[id] {
		return nil
	}
	m.finding[id] = true
	song, fetcher := *m.state.Song, m.lyrics
	return func() tea.Msg {
		a, err := fetcher.Lookup(context.Background(), song.Artist, song.Title, song.Duration)
		return lyricsMsg{id: song.ID, answer: a, err: err}
	}
}

// gotLyrics caches an answer, found or not; a failed lookup is not cached, so the next
// play asks again. Captions show only synced lyrics.
func (m *Model) gotLyrics(msg lyricsMsg) {
	delete(m.finding, msg.id)
	if msg.err != nil {
		return
	}
	lyrics.Store(m.lib, msg.id, msg.answer)
	if msg.id == m.songFor {
		m.lines = lyrics.Parse(msg.answer.Synced)
	}
}

// frame asks the server for its state and the samples the visualizer draws, one at a time,
// as a command off the UI loop so moving through the list never waits on the server. It
// never starts a server: one that went away stays gone until a playback key.
func (m *Model) frame() tea.Cmd {
	if m.serverGone || m.framing {
		return nil
	}
	m.framing = true
	samples := map[visualizer]int{vizWave: waveSamples, vizSpectrum: spectrumSamples}[m.viz]
	req, srv, asked := protocol.Request{Cmd: protocol.Frame, Samples: samples}, m.server, m.asked
	return func() tea.Msg {
		reply, err := srv.Do(req, false)
		return frameMsg{asked: asked, reply: reply, err: err}
	}
}

// ageStatus fades the status line in when its message changes and, in the song list, out
// again after a few seconds. A prompt, a box, progress ending in "…" or an alert holds the
// message at its start, so it gets its full time once the song list is back.
func (m *Model) ageStatus(now time.Time) {
	if m.status != m.statusShown {
		m.statusShown, m.statusAt = m.status, now
	}
	age := now.Sub(m.statusAt)
	held := m.mode != normal || strings.HasSuffix(m.status, "…") || m.status == m.statusStays
	if held && age > statusFadeIn {
		m.statusAt, age = now.Add(-statusFadeIn), statusFadeIn
	}
	switch {
	case age < statusFadeIn:
		m.statusFade = float64(age) / float64(statusFadeIn)
	case age < statusFadeIn+statusHold:
		m.statusFade = 1
	case age < statusFadeIn+statusHold+statusFadeOut:
		m.statusFade = 1 - float64(age-statusFadeIn-statusHold)/float64(statusFadeOut)
	default:
		m.status, m.statusShown, m.statusFade = "", "", 0
	}
}

// setListHidden shows or hides the song list and remembers the choice.
func (m *Model) setListHidden(hidden bool) {
	m.listHidden = hidden
	m.updateSettings(func(s *library.Settings) { s.HideList = hidden })
	m.status = map[bool]string{true: "Song list hidden: b shows it", false: "Song list shown"}[hidden]
	m.listen()
}

// showList brings the list back for the keys that need it, such as the playlist picker.
func (m *Model) showList() {
	if m.listHidden {
		m.setListHidden(false)
	}
}

func (m *Model) toggleCaptions() {
	m.captions = !m.captions
	on := m.captions
	m.updateSettings(func(s *library.Settings) { s.Captions = &on })
	m.status = "Captions " + onOff(on)
	m.songFor = ""
}

func (m *Model) stepVisualizer() {
	m.viz = (m.viz + 1) % visualizer(len(vizNames))
	name := vizNames[m.viz]
	m.updateSettings(func(s *library.Settings) { s.Visualizer = name })
	m.status = "Visualizer: " + name
	m.listen()
	m.clamp()
}

// listen measures the spectrum of the latest samples for the next frame.
func (m *Model) listen() {
	if m.viz != vizSpectrum {
		return
	}
	bars := (min(min(m.stageWidth()-8, maxStageWidth), maxBarsWidth) + 1) / 2
	m.levels = bandLevels(m.samples, bars)
	m.peaks = fallPeaks(m.peaks, m.levels)
}

// windowTitle names the playing song in the terminal's title bar when it changes.
func (m *Model) windowTitle() tea.Cmd {
	title := "encore"
	if m.playingID() != "" {
		title = "♪ " + m.state.Song.Title
	}
	if title == m.title {
		return nil
	}
	m.title = title
	return tea.SetWindowTitle(title)
}

func (m *Model) key(msg tea.KeyMsg) tea.Cmd {
	if msg.Type == tea.KeyCtrlC {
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
	case settingsOpen:
		return m.settingsKey(msg)
	case editingSetting:
		return m.settingPromptKey(msg)
	case tagging:
		return m.tagPromptKey(msg)
	case songInfo:
		return m.infoKey(msg)
	case queueOpen:
		return m.queueKey(msg)
	case agentsOpen:
		return m.agentsKey(msg)
	case similarOpen:
		return m.similarKey(msg)
	case shelving:
		return m.shelfPromptKey(msg)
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
	m.status, m.statusShown = "", ""
	switch msg.String() {
	case "q":
		return tea.Quit
	case "Q":
		m.request(protocol.Request{Cmd: protocol.Quit}, false)
		return tea.Quit
	case "j", "down":
		m.cursor++
	case "k", "up":
		m.cursor--
	case "g", "home":
		m.cursor = 0
	case "G", "end":
		m.cursor = len(m.rows) - 1
	case "ctrl+d", "pgdown":
		m.cursor += m.pageSize() / 2
	case "ctrl+u", "pgup":
		m.cursor -= m.pageSize() / 2
	case "enter":
		if m.row().shelf != "" {
			m.foldShelf()
		} else if t := m.row().track; t.ID != "" {
			m.play(t)
		}
	case "z":
		m.foldShelf()
	case "Z":
		m.foldAll()
	case "O":
		return m.startShelving()
	case " ":
		m.request(protocol.Request{Cmd: protocol.Toggle}, true)
	case "left", "h":
		m.seek(-seekStep)
	case "right", "l":
		m.seek(seekStep)
	case "H":
		m.seek(-longSeekStep)
	case "L":
		m.seek(longSeekStep)
	case "+", "=":
		m.request(protocol.Request{Cmd: protocol.Volume, By: protocol.Float(volumeStep)}, true)
	case "-":
		m.request(protocol.Request{Cmd: protocol.Volume, By: protocol.Float(-volumeStep)}, true)
	case "M":
		if m.request(protocol.Request{Cmd: protocol.Mute}, true) == nil {
			m.status = map[bool]string{true: "Muted: M or a volume key brings it back", false: "Unmuted"}[m.state.Muted]
		}
	case "n":
		m.request(protocol.Request{Cmd: protocol.Next}, true)
	case "p":
		m.request(protocol.Request{Cmd: protocol.Previous}, true)
	case "s":
		m.request(protocol.Request{Cmd: protocol.Shuffle, On: protocol.Bool(!m.state.Shuffle)}, true)
	case ".":
		if m.request(protocol.Request{Cmd: protocol.Loop}, false) == nil {
			m.status = map[bool]string{true: "Looping this song: . again turns it off", false: "Loop off"}[m.state.Loop]
		}
	case "T":
		m.openThemes()
	case "c":
		m.toggleCaptions()
	case "N":
		on := !m.lib.Settings().LevelOn()
		m.updateSettings(func(s *library.Settings) { s.Level = &on })
		m.status = map[bool]string{true: "Leveling on, from the next song", false: "Leveling off, from the next song"}[on]
	case "e":
		if t := m.selected(); t.ID != "" && m.request(protocol.Request{Cmd: protocol.Enqueue, ID: t.ID}, true) == nil {
			m.status = fmt.Sprintf("Added %s to the queue (%d to come)", t.Name(), len(m.state.Queue.UpNext))
		}
	case "E":
		if m.request(protocol.Request{Cmd: protocol.Dequeue}, false) == nil {
			m.status = "Cleared what was coming in the queue"
		}
	case "P":
		m.playShown()
	case "v":
		m.stepVisualizer()
	case ",":
		m.mode = settingsOpen
	case "m":
		t := m.selected()
		if t.ID == "" {
			t = m.trackByID(m.playingID())
		}
		if t.ID != "" {
			m.mode, m.boxed = songInfo, t.ID
		}
	case "w":
		m.goToPlaying()
	case "f":
		m.like(true)
	case "F":
		m.like(false)
	case "t":
		return m.startTagging()
	case "/":
		m.showList()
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
		m.input.Prompt = "Add (words, link, or a file or folder): "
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
		m.showList()
		m.openPicker(pickSource)
	case "b":
		m.setListHidden(!m.listHidden)
	case "u":
		m.mode, m.queueCursor = queueOpen, 0
	case "A":
		m.mode = agentsOpen
	case "S":
		return m.findSimilar(m.selected())
	case "o":
		if t := m.selected(); t.ID != "" {
			m.boxed = t.ID
			m.showList()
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

// add finds words or a link, or takes a file from disk, and puts the song at the end of the
// queue; a folder imports every song in it without queuing any.
func (m *Model) add(input string) tea.Cmd {
	if path, ok := fetch.LocalPath(input); ok {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return m.importFolder(path)
		}
	}
	return m.fetch(input, input)
}

// fetch adds a song from input, called name on screen: a link says nothing to the person.
func (m *Model) fetch(name, input string) tea.Cmd {
	m.fetching = append(m.fetching, name)
	m.status = "Finding " + name + "…"
	fetcher := m.fetcher
	return func() tea.Msg {
		t, err := fetcher.Fetch(context.Background(), input)
		return fetchedMsg{input: name, track: t, err: err}
	}
}

func (m *Model) importFolder(path string) tea.Cmd {
	m.fetching = append(m.fetching, path)
	m.status = "Importing " + filepath.Base(path) + "…"
	fetcher := m.fetcher
	return func() tea.Msg {
		msg := importedFilesMsg{folder: path}
		msg.err = fetcher.Import(context.Background(), path, func(i fetch.Imported) {
			switch {
			case i.Err != nil:
				msg.skipped++
			case i.Added:
				msg.added++
			default:
				msg.kept++
			}
		})
		return msg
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
		m.alert("Couldn't add " + msg.input + ": " + msg.err.Error())
		return nil
	}
	m.reload()
	m.filter = ""
	m.applyFilter()
	m.selectID(msg.track.ID)
	m.changed()
	m.status = "Added " + msg.track.Name()
	if m.request(protocol.Request{Cmd: protocol.Enqueue, ID: msg.track.ID}, true) == nil {
		m.status = fmt.Sprintf("Added %s to the end of the queue (%d to come)", msg.track.Name(), len(m.state.Queue.UpNext))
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
		m.alert("Couldn't rename: " + err.Error())
		return
	}
	onIt := m.row().track.ID == t.ID
	m.reload()
	m.changed()
	if onIt {
		m.selectID(renamed.ID)
	}
	m.status = "Renamed to " + renamed.Name()
}

// delete removes t from the library; the server, told of it, moves past t if it was playing.
func (m *Model) delete(t library.Track) {
	if err := m.lib.Delete(t); err != nil {
		m.alert("Couldn't delete: " + err.Error())
		return
	}
	cursor, onIt := m.cursor, m.row().track.ID == t.ID
	m.reload()
	m.changed()
	if onIt {
		m.cursor = cursor
		m.clamp()
	}
	m.status = "Deleted " + t.Name()
}

func (m *Model) importLeaf() tea.Cmd {
	lib, leaf := m.lib, m.leaf
	return func() tea.Msg {
		copied, skipped, err := lib.Import(leaf)
		return importedMsg{copied, skipped, err}
	}
}

// play plays t now: it goes into the queue after the current song, and what was queued
// still follows it.
func (m *Model) play(t library.Track) error {
	return m.request(protocol.Request{Cmd: protocol.Play, ID: t.ID}, true)
}

// playShown makes the list as shown, this view, playlist or All songs narrowed by the
// filter, the whole queue, from its first song. On a shelf's heading it plays that shelf.
func (m *Model) playShown() {
	if r := m.row(); r.shelf != "" {
		source := library.View{Kind: library.Shelf, Value: r.shelf}.Source()
		if m.request(protocol.Request{Cmd: protocol.PlayList, Source: source}, true) == nil {
			m.status = fmt.Sprintf("Playing %s: %d songs queued", r.shelf, r.songs)
		}
		return
	}
	if len(m.visible) == 0 {
		m.status = "Nothing to play here"
		return
	}
	source := ""
	switch {
	case m.view != nil:
		source = m.view.Source()
	case m.playlist != nil:
		source = m.playlist.Name
	}
	if m.request(protocol.Request{Cmd: protocol.PlayList, Source: source, Filter: m.filter}, true) == nil {
		m.status = fmt.Sprintf("Playing %s: %d songs queued", m.shownName(), len(m.visible))
	}
}

// shownName names the list as shown, with its filter.
func (m *Model) shownName() string {
	if m.filter != "" {
		return m.sourceName() + " /" + m.filter
	}
	return m.sourceName()
}

func (m *Model) seek(by float64) {
	if m.playingID() != "" {
		m.request(protocol.Request{Cmd: protocol.Seek, By: protocol.Float(by)}, true)
	}
}
