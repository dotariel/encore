package tui

import (
	"strings"
	"testing"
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
	if s.key != "#33B270" || s.gradientFrom != "#33B270" || s.gradientTo != "#4341BC" {
		t.Errorf("stack green to purple: key %s, gradient %s to %s", s.key, s.gradientFrom, s.gradientTo)
	}
	if names := ThemeNames(); names[0] != "encore" || names[2] != "stack" {
		t.Errorf("theme order = %v, want encore first and stack third", names)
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
	if g.accent.GetForeground() != s.dim.GetForeground() || g.peak.GetForeground() != s.faint.GetForeground() {
		t.Error("the waveform and peak caps keep their color while muted")
	}
}
