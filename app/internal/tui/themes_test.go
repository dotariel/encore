package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The person's own themes are not read by tests unless a test says so.
func TestMain(m *testing.M) {
	os.Setenv("ENCORE_THEMES", filepath.Join(os.TempDir(), "encore-no-themes"))
	os.Exit(m.Run())
}

const ownTheme = `{"bg":"#000000","fg":"#ffffff","muted":"#888888","key":"#ff0000","accent":"#00ff00","violet":"#0000ff","amber":"#ffff00"}`

func writeThemes(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ENCORE_THEMES", dir)
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuiltinThemesKeepTheirColors(t *testing.T) {
	want := []theme{
		newTheme("encore", "#0F0C09", "#F4EEE6", "#A89B8C", "#F59E0B", "#F59E0B", "#FDE68A", "#FDE68A"),
		newTheme("encore-light", "#FAF7F2", "#1C1714", "#6B5F52", "#B45309", "#D97706", "#B45309", "#92400E"),
		newTheme("dark", "#1a1b1e", "#e6e7ea", "#8a8f99", "#8b9cf7", "#4aa8f0", "#c987e0", "#e5b447"),
		newTheme("light", "#fcfcfb", "#1f2328", "#6b7078", "#4b57d6", "#0b66c3", "#8a3fb0", "#8f5f00"),
		newTheme("cb-dark", "#1a1b1e", "#e6e7ea", "#8a8f99", "#8a93a6", "#2fd0e0", "#d28bd0", "#f4e225"),
		newTheme("cb-light", "#fcfcfb", "#1f2328", "#6b7078", "#5a6270", "#1b636a", "#8a3a8c", "#9b6a08"),
		newTheme("periwinkle", "#090b12", "#eaebf4", "#969db6", "#a5b4fc", "#60a5fa", "#a78bfa", "#d29922"),
		newTheme("synthwave", "#1a1033", "#f4eefc", "#9a86c2", "#ff7edb", "#ff4fa3", "#36e2f6", "#fede5d"),
		newTheme("tape-amber", "#17110a", "#f5e6c8", "#a08a68", "#ffb347", "#e8590c", "#ffc14d", "#fff0c2"),
		newTheme("catppuccin-mocha", "#1e1e2e", "#cdd6f4", "#a6adc8", "#b4befe", "#89b4fa", "#cba6f7", "#fab387"),
		newTheme("tokyo-night", "#1a1b26", "#c0caf5", "#737aa2", "#7aa2f7", "#7dcfff", "#bb9af7", "#ff9e64"),
		{
			name: "terminal", muted: "244", faint: "240", line: "237",
			key: "4", accent: "6", violet: "5", amber: "3",
			reflection:   [reflectionRows]string{"238", "236", "234"},
			gradientFrom: "#d6d6d6", gradientTo: "#9c88a8",
		},
	}

	for _, w := range want {
		if got := themeNamed(w.name); got != w {
			t.Errorf("%s = %+v, want %+v", w.name, got, w)
		}
	}
	if names := ThemeNames(); len(names) != len(want) {
		t.Errorf("themes = %v, want %d of them", names, len(want))
	}
}

func TestOwnThemesJoinBeforeTerminalAndReplaceBuiltinsInPlace(t *testing.T) {
	builtin := ThemeNames()
	writeThemes(t, map[string]string{"mine.json": ownTheme, "dark.json": ownTheme, "notes.txt": "x"})

	names := ThemeNames()

	want := slices.Insert(slices.Clone(builtin), len(builtin)-1, "mine")
	if !slices.Equal(names, want) || themeNamed("dark").key != "#ff0000" {
		t.Errorf("themes = %v, want %v; dark key %s", names, want, themeNamed("dark").key)
	}
}

func TestBrokenThemeIsLeftOutAndSaysWhy(t *testing.T) {
	testCases := []struct{ content, want string }{
		{"{", "unexpected EOF"},
		{strings.Replace(ownTheme, `"key"`, `"keys"`, 1), "unknown field"},
		{strings.Replace(ownTheme, "#ff0000", "red", 1), `key is "red"`},
		{strings.Replace(ownTheme, `"fg":"#ffffff",`, "", 1), "both bg and fg"},
		{`{"muted":"244"}`, `faint is ""`},
		{strings.Replace(ownTheme, "{", `{"reflection":["1"],`, 1), "reflection needs 3"},
	}

	for _, tc := range testCases {
		writeThemes(t, map[string]string{"dark.json": tc.content})

		themes, problems := loadThemes()

		if len(problems) != 1 || !strings.Contains(problems[0].Error(), "dark.json") || !strings.Contains(problems[0].Error(), tc.want) {
			t.Errorf("%s: problems %v, want %q", tc.content, problems, tc.want)
		}
		if themeIn(themes, "dark").key != "#8b9cf7" {
			t.Errorf("%s: the built-in dark was not kept", tc.content)
		}
	}
}

func TestPickerListsOwnThemes(t *testing.T) {
	writeThemes(t, map[string]string{"mine.json": ownTheme})
	m, _, _ := beforeEach(t)

	press(m, "T")

	if box := strings.Join(m.themeBox(), "\n"); !strings.Contains(box, "mine") {
		t.Errorf("picker:\n%s", box)
	}
}
