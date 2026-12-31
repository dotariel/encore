package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEachSettingsUpdateKeepsTheOthersAndStaysOutOfTheSongs(t *testing.T) {
	l := NewLibrary(t.TempDir())

	volume := 0.3

	l.UpdateSettings(func(s *Settings) { s.Theme = "periwinkle" })
	l.UpdateSettings(func(s *Settings) { s.Volume = &volume })
	tracks, _ := l.Load()

	got := l.Settings()
	if got.Theme != "periwinkle" || got.Volume == nil || *got.Volume != 0.3 || len(tracks) != 0 {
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
		if got := l.Settings(); got.Theme != "" || got.Volume != nil {
			t.Errorf("%s: settings = %+v, want defaults", tc.name, got)
		}
	}
}
