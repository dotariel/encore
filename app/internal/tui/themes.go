package tui

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// builtinThemes are the themes compiled in; themes/README.md describes the format.
//
//go:embed themes/*.json
var builtinThemes embed.FS

// themeFile is a theme as written; its name is the file's.
type themeFile struct {
	BG           string   `json:"bg"`
	FG           string   `json:"fg"`
	Muted        string   `json:"muted"`
	Faint        string   `json:"faint"`
	Line         string   `json:"line"`
	Key          string   `json:"key"`
	Accent       string   `json:"accent"`
	Violet       string   `json:"violet"`
	Amber        string   `json:"amber"`
	Reflection   []string `json:"reflection"`
	GradientFrom string   `json:"gradient_from"`
	GradientTo   string   `json:"gradient_to"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ThemeDir is where the person's own themes are read from.
func ThemeDir() string {
	if dir := os.Getenv("ENCORE_THEMES"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".encore", "themes")
}

// loadThemes are the built-in themes and the person's, in the picker's order: encore's two,
// the other built-ins, the person's own, then terminal. A theme of the person's named like a
// built-in takes its place. A file that cannot be used is left out and reported.
func loadThemes() ([]theme, []error) {
	builtin, err := fs.Sub(builtinThemes, "themes")
	if err != nil {
		panic(err)
	}
	themes, problems := readThemes(builtin)
	if len(problems) > 0 {
		panic(errors.Join(problems...))
	}
	rank := func(t theme) int {
		switch t.name {
		case "encore":
			return 0
		case "encore-light":
			return 1
		case "terminal":
			return 3
		}
		return 2
	}
	slices.SortStableFunc(themes, func(a, b theme) int { return cmp.Compare(rank(a), rank(b)) })
	own, problems := readThemes(os.DirFS(ThemeDir()))
	for _, t := range own {
		if i := slices.IndexFunc(themes, func(b theme) bool { return b.name == t.name }); i >= 0 {
			themes[i] = t
			continue
		}
		// Before terminal, which stays last.
		themes = slices.Insert(themes, len(themes)-1, t)
	}
	return themes, problems
}

// readThemes reads every .json file at the top of dir, by name. A missing dir has none.
func readThemes(dir fs.FS) ([]theme, []error) {
	entries, err := fs.ReadDir(dir, ".")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{fmt.Errorf("reading themes: %w", err)}
	}
	var themes []theme
	var problems []error
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || name == "" || e.IsDir() {
			continue
		}
		data, err := fs.ReadFile(dir, e.Name())
		if err == nil {
			var t theme
			if t, err = parseTheme(name, data); err == nil {
				themes = append(themes, t)
				continue
			}
		}
		problems = append(problems, fmt.Errorf("theme %s: %w", e.Name(), err))
	}
	return themes, problems
}

// parseTheme checks a theme file and fills in the shades it leaves out.
func parseTheme(name string, data []byte) (theme, error) {
	var f themeFile
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return theme{}, err
	}
	if (f.BG == "") != (f.FG == "") {
		return theme{}, errors.New("set both bg and fg, or neither")
	}
	// Shades are mixed only between #rrggbb colors, and only toward a background.
	derive := hexColor.MatchString(f.BG)
	for _, c := range []string{f.Muted, f.Accent, f.Violet} {
		derive = derive && hexColor.MatchString(c)
	}
	t := theme{
		name: name, bg: f.BG, fg: f.FG, muted: f.Muted, key: f.Key, accent: f.Accent, violet: f.Violet, amber: f.Amber,
	}
	if derive {
		t = newTheme(name, f.BG, f.FG, f.Muted, f.Key, f.Accent, f.Violet, f.Amber)
	} else {
		t.gradientFrom, t.gradientTo = f.Accent, f.Violet
	}
	t.faint, t.line = cmp.Or(f.Faint, t.faint), cmp.Or(f.Line, t.line)
	t.gradientFrom, t.gradientTo = cmp.Or(f.GradientFrom, t.gradientFrom), cmp.Or(f.GradientTo, t.gradientTo)
	if f.Reflection != nil {
		if len(f.Reflection) != reflectionRows {
			return theme{}, fmt.Errorf("reflection needs %d colors", reflectionRows)
		}
		copy(t.reflection[:], f.Reflection)
	}
	type field struct {
		name, value string
		hex         bool
	}
	fields := []field{
		{"muted", t.muted, false}, {"faint", t.faint, false}, {"line", t.line, false},
		{"key", t.key, false}, {"accent", t.accent, false}, {"violet", t.violet, false}, {"amber", t.amber, false},
		{"gradient_from", t.gradientFrom, true}, {"gradient_to", t.gradientTo, true},
	}
	for i, c := range t.reflection {
		fields = append(fields, field{fmt.Sprintf("reflection[%d]", i), c, false})
	}
	if t.bg != "" {
		fields = append(fields, field{"bg", t.bg, true}, field{"fg", t.fg, true})
	}
	for _, c := range fields {
		if n, err := strconv.Atoi(c.value); hexColor.MatchString(c.value) || (!c.hex && err == nil && n >= 0 && n <= 255) {
			continue
		}
		want := "#rrggbb or an ANSI color from 0 to 255"
		if c.hex {
			want = "#rrggbb"
		}
		return theme{}, fmt.Errorf("%s is %q, want %s", c.name, c.value, want)
	}
	return t, nil
}

// themeIn is the theme by that name, or the first, encore.
func themeIn(themes []theme, name string) theme {
	for _, t := range themes {
		if t.name == name {
			return t
		}
	}
	return themes[0]
}

func themeNamed(name string) theme {
	themes, _ := loadThemes()
	return themeIn(themes, name)
}
