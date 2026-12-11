package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsRoundTripAndStayOutOfTheSongs(t *testing.T) {
	l := NewLibrary(t.TempDir())

	if err := l.SaveSettings(Settings{Theme: "deepspan"}); err != nil {
		t.Fatal(err)
	}
	tracks, _ := l.Load()

	if got := l.Settings(); got.Theme != "deepspan" || len(tracks) != 0 {
		t.Errorf("settings %+v, tracks %v", got, tracks)
	}
}

func TestUnreadableSettingsAreTheDefaults(t *testing.T) {
	testCases := []struct {
		name string
		file string
	}{
		{"missing", ""},
		{"corrupt", "{not json"},
	}

	for _, tc := range testCases {
		l := NewLibrary(t.TempDir())
		if tc.file != "" {
			os.WriteFile(filepath.Join(l.Dir, settingsFile), []byte(tc.file), 0o644)
		}
		if got := l.Settings(); got != (Settings{}) {
			t.Errorf("%s: settings = %+v, want defaults", tc.name, got)
		}
	}
}
