package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"encore/internal/enrich"
	"encore/internal/library"
	"encore/internal/server"
	"encore/internal/tui"
)

// newEnricher and timeNow are swapped in tests, which never reach the network.
var (
	newEnricher = func(s library.Settings) server.Enricher {
		contact, _ := s.ContactValue()
		key, _ := s.LastfmKeyValue()
		return enrich.New(enrich.Options{Version: Version(), Contact: contact, LastfmKey: key})
	}
	timeNow = time.Now
)

var configKeys = []string{"level", "captions", "visualizer", "theme", "enrich", "contact", "lastfm_key", "idle_minutes", "media_keys"}

func onOff(v bool) string { return map[bool]string{true: "on", false: "off"}[v] }

// configValue is a setting as encore config shows it.
func configValue(s library.Settings, key string) string {
	switch key {
	case "level":
		return onOff(s.LevelOn())
	case "captions":
		return onOff(s.CaptionsOn())
	case "visualizer":
		return tui.VisualizerName(s.Visualizer)
	case "theme":
		return tui.ThemeName(s.Theme)
	case "enrich":
		return onOff(s.EnrichOn())
	case "contact":
		v, env := s.ContactValue()
		return shown(v, env, "ENCORE_CONTACT", false)
	case "lastfm_key":
		v, env := s.LastfmKeyValue()
		return shown(v, env, "ENCORE_LASTFM_KEY", true)
	case "media_keys":
		return onOff(s.MediaKeysOn())
	case "idle_minutes":
		if s.Idle() == 0 {
			return "never"
		}
		return strconv.Itoa(s.Idle())
	}
	return ""
}

func shown(v string, fromEnv bool, env string, secret bool) string {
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

func config(lib *library.Library, args []string, out io.Writer) error {
	if len(args) == 0 {
		s := lib.Settings()
		for _, k := range configKeys {
			fmt.Fprintf(out, "%-13s %s\n", k, configValue(s, k))
		}
		return nil
	}
	key := args[0]
	if !slices.Contains(configKeys, key) {
		return fmt.Errorf("no setting %q; settings are %s", key, strings.Join(configKeys, ", "))
	}
	if len(args) < 2 {
		fmt.Fprintln(out, configValue(lib.Settings(), key))
		return nil
	}
	value := strings.Join(args[1:], " ")
	var change func(*library.Settings)
	onoff := func(set func(*library.Settings, bool)) error {
		if value != "on" && value != "off" {
			return fmt.Errorf("%s takes on or off", key)
		}
		on := value == "on"
		change = func(s *library.Settings) { set(s, on) }
		return nil
	}
	var err error
	switch key {
	case "level":
		err = onoff(func(s *library.Settings, v bool) { s.Level = &v })
	case "captions":
		err = onoff(func(s *library.Settings, v bool) { s.Captions = &v })
	case "enrich":
		err = onoff(func(s *library.Settings, v bool) { s.Enrich = &v })
	case "media_keys":
		err = onoff(func(s *library.Settings, v bool) { s.MediaKeys = &v })
	case "visualizer":
		if !slices.Contains(tui.VisualizerNames(), value) {
			return fmt.Errorf("visualizer is one of %s", strings.Join(tui.VisualizerNames(), ", "))
		}
		change = func(s *library.Settings) { s.Visualizer = value }
	case "theme":
		if !slices.Contains(tui.ThemeNames(), value) {
			err := fmt.Errorf("theme is one of %s", strings.Join(tui.ThemeNames(), ", "))
			return errors.Join(append([]error{err}, tui.ThemeProblems()...)...)
		}
		change = func(s *library.Settings) { s.Theme = value }
	case "contact":
		if len(value) > 100 {
			return fmt.Errorf("contact takes at most 100 characters")
		}
		change = func(s *library.Settings) { s.Contact = strings.TrimSpace(value) }
	case "lastfm_key":
		change = func(s *library.Settings) { s.LastfmKey = strings.TrimSpace(value) }
	case "idle_minutes":
		n, convErr := strconv.Atoi(value)
		if value == "never" {
			n, convErr = 0, nil
		}
		if convErr != nil || !slices.Contains(library.IdleChoices, n) {
			return fmt.Errorf("idle_minutes is one of 10, 30, 60, 120 or never")
		}
		change = func(s *library.Settings) { s.IdleMinutes = &n }
	}
	if err != nil {
		return err
	}
	if err := lib.UpdateSettings(change); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s %s\n", key, configValue(lib.Settings(), key))
	return nil
}
