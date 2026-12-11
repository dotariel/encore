// Package lyrics finds synced lyrics on LRCLIB and reads them, so the stage can show the
// line being sung.
package lyrics

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Line struct {
	At   float64
	Text string
}

// Lines are in time order.
type Lines []Line

var (
	stamp  = regexp.MustCompile(`\[(\d+):(\d+(?:\.\d+)?)\]`)
	offset = regexp.MustCompile(`(?i)^\[offset:\s*([+-]?\d+)\]`)
	// noise names an upload rather than the song, inside brackets in a YouTube title.
	noise    = regexp.MustCompile(`(?i)\b(official|video|audio|lyrics?|visualizer|hd|4k|remaster(ed)?|feat|ft)\b`)
	brackets = regexp.MustCompile(`\s*[\(\[]([^\)\]]*)[\)\]]`)
	featured = regexp.MustCompile(`(?i)\s+(feat\.?|ft\.?|featuring)\s.*$`)
	others   = regexp.MustCompile(`(?i)\s*(,|&|\sx\s|\sfeat\.?\s|\sft\.?\s|\sfeaturing\s).*$`)
)

// Parse reads LRC text. A line may carry several timestamps; [offset:+ms] moves them all
// later; metadata tags and untimed lines are skipped.
func Parse(lrc string) Lines {
	var lines Lines
	shift := 0.0
	for _, raw := range strings.Split(lrc, "\n") {
		raw = strings.TrimSpace(raw)
		if m := offset.FindStringSubmatch(raw); m != nil {
			ms, _ := strconv.Atoi(m[1])
			shift = float64(ms) / 1000
			continue
		}
		stamps := stamp.FindAllStringSubmatchIndex(raw, -1)
		if len(stamps) == 0 || stamps[0][0] != 0 {
			continue
		}
		text := strings.TrimSpace(raw[stamps[len(stamps)-1][1]:])
		for _, s := range stamps {
			minutes, _ := strconv.Atoi(raw[s[2]:s[3]])
			seconds, _ := strconv.ParseFloat(raw[s[4]:s[5]], 64)
			lines = append(lines, Line{At: float64(minutes*60) + seconds, Text: text})
		}
	}
	for i := range lines {
		lines[i].At += shift
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].At < lines[j].At })
	return lines
}

// At is the line being sung at seconds: the last one that has started, blank before the first.
func (l Lines) At(seconds float64) string {
	i := sort.Search(len(l), func(i int) bool { return l[i].At > seconds })
	if i == 0 {
		return ""
	}
	return l[i-1].Text
}

// Clean strips what YouTube adds to names and LRCLIB does not know: upload labels in
// brackets, featured artists, and the " - Topic" of auto-generated channels. Only the first
// of several artists is kept.
func Clean(artist, title string) (string, string) {
	title = brackets.ReplaceAllStringFunc(title, func(part string) string {
		if noise.MatchString(part) {
			return ""
		}
		return part
	})
	title = featured.ReplaceAllString(title, "")
	artist = strings.TrimSuffix(strings.TrimSpace(artist), " - Topic")
	artist = others.ReplaceAllString(artist, "")
	return strings.TrimSpace(artist), strings.TrimSpace(title)
}
