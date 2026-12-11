package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"encore/internal/library"
)

// audioExts are the files a folder import picks up; a single file of any other kind is
// still tried, since ffmpeg reads more than these.
var audioExts = map[string]bool{
	".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".wav": true, ".ogg": true,
	".oga": true, ".opus": true, ".aif": true, ".aiff": true, ".wma": true, ".mp4": true,
}

var (
	// trackNumber is the "01 ", "1. " or "01 - " an album file name starts with.
	trackNumber = regexp.MustCompile(`^\d{1,3}\s*[.\-_]?\s+`)
	// escaped is a backslash before a character, as a terminal writes a dropped file's path.
	escaped = regexp.MustCompile(`\\(.)`)
)

// LocalPath reads input as a path on disk: quotes and backslash escapes from a dropped file
// are removed, ~ is the home directory, and a file:// prefix is dropped. ok is false when
// nothing exists there, so the input is words or a link.
func LocalPath(input string) (path string, ok bool) {
	p := strings.TrimSpace(input)
	if len(p) >= 2 && (p[0] == '\'' || p[0] == '"') && p[len(p)-1] == p[0] {
		p = p[1 : len(p)-1]
	} else {
		p = escaped.ReplaceAllString(p, "$1")
	}
	p = strings.TrimPrefix(p, "file://")
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	// Plain words could name a file in the working directory too, so a relative path must
	// look like one: a separator or an audio extension.
	if p == "" || !(filepath.IsAbs(p) || strings.ContainsRune(p, filepath.Separator) || audioExts[strings.ToLower(filepath.Ext(p))]) {
		return "", false
	}
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return filepath.Clean(p), true
}

// Imported is what happened to one file of an import.
type Imported struct {
	Path  string
	Track library.Track
	// Added is false when the library already held the same file.
	Added bool
	Err   error
}

// Import adds a file, or every audio file under a folder, calling each as it goes. Files
// already in the library, by their contents, are not added again.
func (f *Fetcher) Import(ctx context.Context, path string, each func(Imported)) error {
	if err := checkLocalTools(); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		t, added, err := f.importFile(ctx, path)
		each(Imported{Path: path, Track: t, Added: added, Err: err})
		return nil
	}
	var files []string
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && audioExts[strings.ToLower(filepath.Ext(p))] && !strings.HasPrefix(d.Name(), ".") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no audio files in %s", path)
	}
	sort.Strings(files)
	for _, file := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t, added, err := f.importFile(ctx, file)
		each(Imported{Path: file, Track: t, Added: added, Err: err})
	}
	return nil
}

// checkLocalTools needs ffmpeg and its ffprobe, which come in one package.
func checkLocalTools() error {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := lookPath(tool); err != nil {
			return &MissingError{Tools: []string{"ffmpeg"}}
		}
	}
	return nil
}

// importFile copies one file into the library as <id>.m4a, converting it unless it is AAC
// already, and analyzes it. Its ID comes from its contents, so the same file is not added twice.
func (f *Fetcher) importFile(ctx context.Context, path string) (library.Track, bool, error) {
	id, err := fileID(path)
	if err != nil {
		return library.Track{}, false, err
	}
	if t, err := f.Library.Get(id); err == nil {
		return t, false, nil
	}
	probe, err := probeFile(ctx, path)
	if err != nil {
		return library.Track{}, false, err
	}
	work, err := os.MkdirTemp("", "encore-")
	if err != nil {
		return library.Track{}, false, err
	}
	defer os.RemoveAll(work)
	audio := filepath.Join(work, "copy.m4a")
	if probe.codec == "aac" && strings.EqualFold(filepath.Ext(path), ".m4a") {
		err = copyInto(path, audio)
	} else {
		audio, err = convert(ctx, path, work)
	}
	if err != nil {
		return library.Track{}, false, err
	}
	artist, title := probe.artist, probe.title
	if title == "" {
		artist, title = nameFromFile(path)
	}
	track := library.Track{ID: id, Artist: artist, Title: title, Duration: probe.duration, Album: probe.album, Year: probe.year}
	if probe.genre != "" {
		track.Genres = []string{probe.genre}
	}
	t, err := f.Library.Add(track, audio)
	if err != nil {
		return t, false, err
	}
	if res, err := f.Analyze(ctx, f.Library.AudioPath(id)); err == nil && f.Library.SaveAnalysis(id, res.Gain, res.Outline, res.Features) == nil {
		t.Gain = &res.Gain
	}
	return t, true, nil
}

// fileID is "L" and the first ten hex digits of the file's SHA-256: eleven characters, the
// length of a YouTube ID, and the same for the same file wherever it is.
func fileID(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", fmt.Errorf("reading %s: %w", path, err)
	}
	return "L" + hex.EncodeToString(h.Sum(nil))[:10], nil
}

type probed struct {
	codec, artist, title, album, genre string
	year                               int
	duration                           float64
}

func probeFile(ctx context.Context, path string) (probed, error) {
	stdout, stderr, err := runCommand(ctx, "ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=codec_name:format=duration:format_tags=artist,album_artist,title,album,date,genre",
		"-of", "json", path)
	if err != nil {
		return probed{}, fmt.Errorf("ffprobe could not read %s: %s", filepath.Base(path), lastLine(stderr))
	}
	var out struct {
		Streams []struct {
			CodecName string `json:"codec_name"`
		} `json:"streams"`
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(stdout, &out); err != nil {
		return probed{}, fmt.Errorf("reading ffprobe's answer for %s: %w", filepath.Base(path), err)
	}
	if len(out.Streams) == 0 {
		return probed{}, fmt.Errorf("%s has no audio", filepath.Base(path))
	}
	p := probed{codec: out.Streams[0].CodecName}
	p.duration, _ = strconv.ParseFloat(out.Format.Duration, 64)
	tags := map[string]string{}
	for k, v := range out.Format.Tags {
		tags[strings.ToLower(k)] = strings.TrimSpace(v)
	}
	p.title, p.artist = tags["title"], firstNonEmpty(tags["artist"], tags["album_artist"])
	p.album, p.genre = tags["album"], strings.ToLower(tags["genre"])
	if d := tags["date"]; len(d) >= 4 {
		p.year, _ = strconv.Atoi(d[:4])
	}
	return p, nil
}

// nameFromFile reads "Artist - Title" from a file name, without a leading track number;
// a name with no " - " is all title.
func nameFromFile(path string) (artist, title string) {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	stem = trackNumber.ReplaceAllString(strings.TrimSpace(stem), "")
	if a, t, ok := strings.Cut(stem, " - "); ok {
		return strings.TrimSpace(a), strings.TrimSpace(t)
	}
	return "", stem
}

func copyInto(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
