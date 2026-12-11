package tui

import (
	"testing"

	"tapedeck/internal/library"
)

func TestTCyclesThemesAndRemembersTheChoice(t *testing.T) {
	m, p, f := beforeEach(t)

	press(m, "T")
	reopened := New(m.lib, m.leaf, p, f)

	if m.theme.name != "deck-light" || m.status != "Theme: deck-light" {
		t.Errorf("theme %q status %q, want deck-light", m.theme.name, m.status)
	}
	if reopened.theme.name != "deck-light" || m.lib.Settings() != (library.Settings{Theme: "deck-light"}) {
		t.Errorf("reopened with %q, settings %+v", reopened.theme.name, m.lib.Settings())
	}
}

func TestThemesWrapAroundAndUnknownNamesAreTheDefault(t *testing.T) {
	last := themes[len(themes)-1]

	if last.next().name != "deck-dark" || themeNamed("nope").name != "deck-dark" || themeNamed("deepspan").bg != "#090b12" {
		t.Errorf("next of %s = %s, unknown = %s", last.name, last.next().name, themeNamed("nope").name)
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
