package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"encore/internal/library"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// VisualizerNames are the visualizers, in the order v steps through them.
func VisualizerNames() []string { return vizNames[:] }

// VisualizerName is a saved visualizer's name, the waveform when none or an unknown one is saved.
func VisualizerName(saved string) string { return vizNames[vizNamed(saved)] }

func vizNamed(saved string) visualizer {
	for i, n := range vizNames {
		if n == saved {
			return visualizer(i)
		}
	}
	return vizWave
}

// ThemeNames are the themes, in the picker's order.
func ThemeNames() []string {
	themes, _ := loadThemes()
	var out []string
	for _, t := range themes {
		out = append(out, t.name)
	}
	return out
}

// ThemeProblems says why any of the person's theme files were left out.
func ThemeProblems() []error {
	_, problems := loadThemes()
	return problems
}

// ThemeName is a saved theme's name, the default when none or an unknown one is saved.
func ThemeName(saved string) string { return themeNamed(saved).name }

type settingRow struct {
	group, label, explain string
	value                 func(m *Model, s library.Settings) string
	change                func(m *Model) tea.Cmd
}

var settingRows = []settingRow{
	{"Playback", "Loudness leveling", "Plays every song at about the same level (-14 LUFS). Takes effect from the next song.",
		func(_ *Model, s library.Settings) string { return onOff(s.LevelOn()) },
		func(m *Model) tea.Cmd {
			on := !m.lib.Settings().LevelOn()
			return m.saveSetting(func(s *library.Settings) { s.Level = &on }, "Leveling "+onOff(on)+", from the next song")
		}},
	{"Playback", "Captions", "Shows the line being sung under the visualizer, from LRCLIB.",
		func(m *Model, _ library.Settings) string { return onOff(m.captions) },
		func(m *Model) tea.Cmd { m.toggleCaptions(); return nil }},
	{"Playback", "Visualizer", "Waveform, spectrum or none. v steps through them too.",
		func(m *Model, _ library.Settings) string { return vizNames[m.viz] },
		func(m *Model) tea.Cmd { m.stepVisualizer(); return nil }},
	{"Playback", "Song list", "Hide it to give the stage the whole width. b shows and hides it too.",
		func(m *Model, _ library.Settings) string {
			return map[bool]string{true: "hidden", false: "shown"}[m.listHidden]
		},
		func(m *Model) tea.Cmd { m.setListHidden(!m.listHidden); return nil }},
	{"Playback", "Theme", "Opens the theme picker.",
		func(m *Model, _ library.Settings) string { return m.theme.name },
		func(m *Model) tea.Cmd { m.openThemes(); return nil }},
	{"Song info", "Look up genres and moods", "Sends each song's artist, title and length to MusicBrainz and LRCLIB, and Last.fm if keyed, while nothing plays.",
		func(_ *Model, s library.Settings) string { return onOff(s.EnrichOn()) },
		func(m *Model) tea.Cmd {
			on := !m.lib.Settings().EnrichOn()
			return m.saveSetting(func(s *library.Settings) { s.Enrich = &on }, "Looking up genres and moods: "+onOff(on))
		}},
	{"Song info", "Contact for MusicBrainz", "MusicBrainz asks for a contact in each request. Optional; sent as you type it.",
		func(_ *Model, s library.Settings) string {
			v, env := s.ContactValue()
			return shownValue(v, env, "ENCORE_CONTACT", false)
		},
		func(m *Model) tea.Cmd {
			if _, env := m.lib.Settings().ContactValue(); env {
				m.status = "Set by ENCORE_CONTACT; change it there"
				return nil
			}
			return m.promptSetting("Contact: ", m.lib.Settings().Contact, func(s *library.Settings, v string) { s.Contact = v })
		}},
	{"Song info", "Last.fm API key", "Adds Last.fm's mood tags to the lookups. Saved readable only by you; empty clears it.",
		func(_ *Model, s library.Settings) string {
			v, env := s.LastfmKeyValue()
			return shownValue(v, env, "ENCORE_LASTFM_KEY", true)
		},
		func(m *Model) tea.Cmd {
			if _, env := m.lib.Settings().LastfmKeyValue(); env {
				m.status = "Set by ENCORE_LASTFM_KEY; change it there"
				return nil
			}
			return m.promptSetting("Last.fm API key: ", "", func(s *library.Settings, v string) { s.LastfmKey = v })
		}},
	{"Server", "Exit when idle after", "How long the background server waits, with nothing playing and nobody connected, before it exits.",
		func(_ *Model, s library.Settings) string { return idleLabel(s.Idle()) },
		func(m *Model) tea.Cmd {
			i := slices.Index(library.IdleChoices, m.lib.Settings().Idle())
			next := library.IdleChoices[(i+1)%len(library.IdleChoices)]
			return m.saveSetting(func(s *library.Settings) { s.IdleMinutes = &next }, "Server exits when idle after "+idleLabel(next))
		}},
	{"Server", "Media keys", "Play/pause, next and previous keys, headphone buttons and Control Center's Now Playing drive encore while its server runs (macOS).",
		func(_ *Model, s library.Settings) string { return onOff(s.MediaKeysOn()) },
		func(m *Model) tea.Cmd {
			on := !m.lib.Settings().MediaKeysOn()
			return m.saveSetting(func(s *library.Settings) { s.MediaKeys = &on }, "Media keys: "+onOff(on))
		}},
}

func onOff(v bool) string { return map[bool]string{true: "on", false: "off"}[v] }

func idleLabel(minutes int) string {
	if minutes == 0 {
		return "never"
	}
	return strconv.Itoa(minutes) + " min"
}

func shownValue(v string, fromEnv bool, env string, secret bool) string {
	switch {
	case v == "":
		return "(none)"
	case secret && len(v) > 4:
		v = "••••" + v[len(v)-4:]
	case secret:
		v = "••••"
	}
	if fromEnv {
		v += " (from " + env + ")"
	}
	return v
}

func (m *Model) saveSetting(change func(*library.Settings), status string) tea.Cmd {
	if err := m.updateSettings(change); err != nil {
		m.alert("Couldn't save: " + err.Error())
		return nil
	}
	m.status = status
	return nil
}

// promptSetting asks for a text setting on the bottom line; enter saves it, esc keeps the old one.
func (m *Model) promptSetting(prompt, value string, set func(*library.Settings, string)) tea.Cmd {
	m.settingSet = set
	m.mode = editingSetting
	m.input.Prompt = prompt
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *Model) settingPromptKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.input.Blur()
		m.mode = settingsOpen
		return nil
	case tea.KeyEnter:
		value := strings.TrimSpace(m.input.Value())
		set := m.settingSet
		m.input.Blur()
		m.mode = settingsOpen
		return m.saveSetting(func(s *library.Settings) { set(s, value) }, "Saved")
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

func (m *Model) settingsKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", ",", "q":
		m.mode = normal
	case "j", "down":
		m.settingCursor = min(m.settingCursor+1, len(settingRows)-1)
	case "k", "up":
		m.settingCursor = max(m.settingCursor-1, 0)
	case "enter", " ":
		return settingRows[m.settingCursor].change(m)
	}
	return nil
}

// explainWidth is where a setting's explanation wraps.
const explainWidth = 56

func (m *Model) settingsBox() []string {
	s := m.settings
	var body []string
	group := ""
	for i, r := range settingRows {
		if r.group != group {
			if group != "" {
				body = append(body, "")
			}
			group = r.group
			body = append(body, m.st.bright.Render(group))
		}
		label := m.st.text.Render(padRight(r.label, 30))
		if i == m.settingCursor {
			label = m.st.bright.Render(padRight(r.label, 30))
		}
		body = append(body, m.edge(i == m.settingCursor)+label+m.st.key.Render(r.value(m, s)))
	}
	body = append(body, "")
	// The box keeps the size of the longest explanation, whichever row is selected.
	tallest := 0
	for _, r := range settingRows {
		tallest = max(tallest, len(wrap(r.explain, explainWidth)))
	}
	explain := wrap(settingRows[m.settingCursor].explain, explainWidth)
	for i := range tallest {
		line := ""
		if i < len(explain) {
			line = explain[i]
		}
		body = append(body, m.st.dim.Render(padRight(line, explainWidth)))
	}
	hint := m.keyHints([][2]string{{"enter", "change"}, {"esc", "close"}})
	if m.mode == editingSetting {
		hint = m.input.View()
	}
	return m.box("Settings", body, hint)
}

func wrap(text string, width int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(text) {
		if line != "" && len([]rune(line))+1+len([]rune(w)) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func (m *Model) startTagging() tea.Cmd {
	t := m.selected()
	if t.ID == "" {
		return nil
	}
	m.pending, m.afterTag = t, normal
	m.mode = tagging
	m.input.Prompt = "Tags for " + t.Title + " (+add -remove not:avoid): "
	m.input.SetValue("")
	return m.input.Focus()
}

func (m *Model) leaveTagging() {
	m.leavePrompt()
	m.mode, m.afterTag = m.afterTag, normal
}

// tagPromptKey reads "+focus -party" for the selected song.
func (m *Model) tagPromptKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.leaveTagging()
		return nil
	case tea.KeyEnter:
		value := m.input.Value()
		m.leaveTagging()
		var add, remove []string
		for _, w := range strings.Fields(value) {
			if strings.HasPrefix(w, "-") {
				remove = append(remove, w[1:])
			} else {
				add = append(add, w)
			}
		}
		t, err := m.lib.UpdateTrack(m.pending.ID, func(t *library.Track) error {
			var err error
			t.Tags, err = library.Retag(t.Tags, add, remove)
			return err
		})
		if err != nil {
			m.alert("Couldn't tag: " + err.Error())
			return nil
		}
		m.status = fmt.Sprintf("%s: %s", t.Name(), tagList(t.Tags))
		m.reload()
		m.changed()
		return nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return cmd
}

func tagList(tags []string) string {
	if len(tags) == 0 {
		return "no tags"
	}
	return "#" + strings.Join(tags, " #")
}

// like sets the selected song's like, or clears it when it already says the same.
func (m *Model) like(liked bool) {
	t := m.selected()
	if t.ID == "" {
		return
	}
	updated, err := m.lib.UpdateTrack(t.ID, func(t *library.Track) error {
		if t.Liked != nil && *t.Liked == liked {
			t.Liked = nil
		} else {
			t.Liked = &liked
		}
		return nil
	})
	if err != nil {
		m.alert("Couldn't save: " + err.Error())
		return
	}
	switch {
	case updated.Liked == nil:
		m.status = "Cleared " + t.Name()
	case *updated.Liked:
		m.status = "Liked " + t.Name()
	default:
		m.status = "Disliked " + t.Name() + ": agents won't pick it"
	}
	m.reload()
	m.changed()
}

func shortTags(tags []string, width int) string {
	return ansi.Truncate(tagList(tags), width, "…")
}
