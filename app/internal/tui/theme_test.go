package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestThemePickerPreviewsThenKeepsTheChoice(t *testing.T) {
	m, _, f := beforeEach(t)

	press(m, "T", "j")
	previewing, picker := m.theme.name, m.View()
	press(m, "enter")
	reopened := New(m.lib, m.leaf, m.server, f, &fakeLyrics{})

	if previewing != "encore-light" || !strings.Contains(picker, "deepspan") || !strings.Contains(picker, "Theme") {
		t.Errorf("previewing %q; picker:\n%s", previewing, picker)
	}
	if m.mode != normal || m.status != "Theme: encore-light" || reopened.theme.name != "encore-light" {
		t.Errorf("mode %v status %q reopened with %q", m.mode, m.status, reopened.theme.name)
	}
}

func TestEscInTheThemePickerPutsTheOldThemeBack(t *testing.T) {
	m, _, _ := beforeEach(t)

	press(m, "T", "j", "j", "esc")

	if m.theme.name != "encore" || m.mode != normal || m.lib.Settings().Theme != "" {
		t.Errorf("theme %q mode %v settings %+v", m.theme.name, m.mode, m.lib.Settings())
	}
}

func TestUnknownThemeNamesAreTheDefault(t *testing.T) {
	if themeNamed("nope").name != "encore" || themeNamed("deepspan").bg != "#090b12" {
		t.Errorf("unknown = %s, deepspan bg = %s", themeNamed("nope").name, themeNamed("deepspan").bg)
	}
}

func TestStackThemeIsTheBrandPaletteOnDarkestGrayAfterTheEncoreThemes(t *testing.T) {
	s := themeNamed("stack")

	if s.name != "stack" || s.bg != "#1C1C1C" || s.fg != "#F4F4F4" || s.muted != "#8C8C8C" || s.amber != "#FFDB45" {
		t.Errorf("stack theme = %+v", s)
	}
	if s.key != "#33B270" || s.gradientFrom != "#33B270" || s.gradientTo != "#008E4A" {
		t.Errorf("stack green: key %s, gradient %s to %s", s.key, s.gradientFrom, s.gradientTo)
	}
	if names := ThemeNames(); names[0] != "encore" || names[2] != "stack" {
		t.Errorf("theme order = %v, want encore first and stack third", names)
	}
}

func TestStackMarksTheWaveformPeaksAndSongInPurpleAndKeepsKeysAndSeekBarGreen(t *testing.T) {
	const green, purple = lipgloss.Color("#33B270"), lipgloss.Color("#8180D0")
	s := newStyles(themeNamed("stack"))

	for name, st := range map[string]lipgloss.Style{"wave": s.wave, "peak": s.peak, "note": s.note, "tag": s.tag} {
		if st.GetForeground() != purple {
			t.Errorf("%s = %v, want %v", name, st.GetForeground(), purple)
		}
	}
	if s.key.GetForeground() != green || s.accent.GetForeground() != green {
		t.Errorf("key %v, accent %v, want both %v", s.key.GetForeground(), s.accent.GetForeground(), green)
	}
}

func TestStackDrawsTheSecondAccentAroundThePlayingSong(t *testing.T) {
	m, _, _ := beforeEach(t)
	original := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(original)
	lipgloss.SetColorProfile(termenv.TrueColor)
	m.theme, m.st = themeNamed("stack"), newStyles(themeNamed("stack"))
	const purple = "\x1b[38;2;129;128;208m"

	press(m, "enter", "j", "e")
	m.playing.Tags = []string{"focus"}
	m.viz = vizWave
	view := m.View()

	for _, mark := range []string{"Turn your agents", "♪ ", "#focus", "up next", "level", "⠤"} {
		if !strings.Contains(view, purple+mark) {
			t.Errorf("%q is not drawn in the second accent", mark)
		}
	}
	if box := strings.Join(m.queueBox(), "\n"); !strings.Contains(box, purple+"♪ ") {
		t.Error("the queue box's note is not drawn in the second accent")
	}
	if bars := spectrumBars([]float64{0}, []float64{0.5}, 4, m.st); !strings.Contains(strings.Join(bars, "\n"), purple+"▁") {
		t.Error("the peak cap is not drawn in the second accent")
	}
}

func TestStackDrawsBothSeekBarsInGreen(t *testing.T) {
	m, _, _ := beforeEach(t)
	original := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(original)
	lipgloss.SetColorProfile(termenv.TrueColor)
	m.st = newStyles(themeNamed("stack"))
	const green = "\x1b[38;2;51;178;112m"

	press(m, "enter")
	m.state.Position = m.state.Song.Duration / 2
	m.outline = nil
	flat := m.progress(20)[0]
	m.outline, m.songFor = []byte{255}, m.playingID()
	outlined := m.progress(20)[0]

	if !strings.HasPrefix(flat, green+"━") || !strings.HasPrefix(outlined, green+"█") {
		t.Errorf("flat bar %q, outlined bar %q", flat, outlined)
	}
}

func TestAThemeWithNoSecondAccentMarksInItsOwnColors(t *testing.T) {
	s := newStyles(themeNamed("deck-dark"))

	if s.wave.GetForeground() != s.accent.GetForeground() || s.peak.GetForeground() != s.status.GetForeground() {
		t.Errorf("wave %v, peak %v", s.wave.GetForeground(), s.peak.GetForeground())
	}
	if s.note.GetForeground() != s.key.GetForeground() || s.tag.GetForeground() != s.faint.GetForeground() {
		t.Errorf("note %v, tag %v", s.note.GetForeground(), s.tag.GetForeground())
	}
}

func TestFillPaintsTheBackgroundPastEveryResetAndToTheWidth(t *testing.T) {
	s := styles{paint: "<bg>"}

	got := s.fill("a\x1b[0mb", 5)

	if want := "<bg>a\x1b[0m<bg>b   \x1b[0m"; got != want {
		t.Errorf("fill = %q, want %q", got, want)
	}
	if plain := (styles{}).fill("ab", 5); plain != "ab" {
		t.Errorf("terminal theme fill = %q, want it untouched", plain)
	}
}

func TestBlendMixesHexColors(t *testing.T) {
	testCases := []struct {
		a, b string
		t    float64
		want string
	}{
		{"#000000", "#ffffff", 0, "#000000"},
		{"#000000", "#ffffff", 1, "#ffffff"},
		{"#000000", "#ff8040", 0.5, "#804020"},
	}

	for _, tc := range testCases {
		if got := blend(tc.a, tc.b, tc.t); got != tc.want {
			t.Errorf("blend(%s, %s, %v) = %s, want %s", tc.a, tc.b, tc.t, got, tc.want)
		}
	}
}

func TestGreyedStylesColorEveryBarAlikeInTheMutedGrey(t *testing.T) {
	s := newStyles(themeNamed("deck-dark"))
	g := s.greyed()

	if g.bar(0, 5).GetForeground() != g.bar(4, 5).GetForeground() || g.bar(0, 5).GetForeground() != s.dim.GetForeground() {
		t.Errorf("greyed bars %v and %v, want both %v", g.bar(0, 5).GetForeground(), g.bar(4, 5).GetForeground(), s.dim.GetForeground())
	}
	if s.bar(0, 5).GetForeground() == s.bar(4, 5).GetForeground() {
		t.Error("the normal bars lost their gradient")
	}
	if g.wave.GetForeground() != s.dim.GetForeground() || g.peak.GetForeground() != s.faint.GetForeground() {
		t.Error("the waveform and peak caps keep their color while muted")
	}
}
