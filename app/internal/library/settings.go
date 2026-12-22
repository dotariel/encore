package library

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const settingsFile = "settings.json"

// Settings are the player's choices kept between runs. Several processes write them, so
// each changes only its own fields through UpdateSettings.
type Settings struct {
	Theme      string   `json:"theme,omitempty"`
	Volume     *float64 `json:"volume,omitempty"`
	Visualizer string   `json:"visualizer,omitempty"`
	// HideList hides the player's song list, giving the stage the whole width.
	HideList bool `json:"hide_list,omitempty"`
	// OpenShelves are the shelves whose songs the player's list shows; the rest are folded.
	OpenShelves []string `json:"open_shelves,omitempty"`
	// Level and Captions are on unless set false; Enrich is off unless set true, since it
	// sends song names to outside services.
	Level    *bool `json:"level,omitempty"`
	Captions *bool `json:"captions,omitempty"`
	Enrich   *bool `json:"enrich,omitempty"`
	// Contact goes in MusicBrainz requests; LastfmKey turns on Last.fm lookups.
	Contact   string `json:"contact,omitempty"`
	LastfmKey string `json:"lastfm_key,omitempty"`
	// IdleMinutes is how long a stopped server with no client waits before exiting; 0 is never.
	IdleMinutes *int `json:"idle_minutes,omitempty"`
	// MediaKeys gives the system's media keys and Now Playing display to the server; on
	// unless set false.
	MediaKeys *bool `json:"media_keys,omitempty"`
}

// DefaultIdleMinutes is used until the person picks another.
const DefaultIdleMinutes = 30

// IdleChoices are the values the settings offer, 0 meaning never.
var IdleChoices = []int{10, 30, 60, 120, 0}

func (s Settings) LevelOn() bool { return s.Level == nil || *s.Level }

func (s Settings) CaptionsOn() bool { return s.Captions == nil || *s.Captions }

func (s Settings) EnrichOn() bool { return s.Enrich != nil && *s.Enrich }

func (s Settings) MediaKeysOn() bool { return s.MediaKeys == nil || *s.MediaKeys }

func (s Settings) Idle() int {
	if s.IdleMinutes == nil {
		return DefaultIdleMinutes
	}
	return *s.IdleMinutes
}

// ContactValue is ENCORE_CONTACT when set, else the saved contact.
func (s Settings) ContactValue() (value string, fromEnv bool) {
	if v := os.Getenv("ENCORE_CONTACT"); v != "" {
		return v, true
	}
	return s.Contact, false
}

// LastfmKeyValue is ENCORE_LASTFM_KEY when set, else the saved key.
func (s Settings) LastfmKeyValue() (value string, fromEnv bool) {
	if v := os.Getenv("ENCORE_LASTFM_KEY"); v != "" {
		return v, true
	}
	return s.LastfmKey, false
}

// Settings reads the saved settings; a missing or unreadable file is the defaults.
func (l *Library) Settings() Settings {
	var s Settings
	data, err := os.ReadFile(filepath.Join(l.Dir, settingsFile))
	if err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

// UpdateSettings reads the saved settings, applies change and writes them back, readable
// only by the person since they may hold an API key.
func (l *Library) UpdateSettings(change func(*Settings)) error {
	return l.locked(func() error {
		s := l.Settings()
		change(&s)
		data, err := json.Marshal(s)
		if err != nil {
			return err
		}
		path := filepath.Join(l.Dir, settingsFile)
		if err := writeAtomic(path, data); err != nil {
			return err
		}
		return os.Chmod(path, 0o600)
	})
}
