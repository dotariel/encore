// Package cover fetches a song's cover art: its YouTube thumbnail, cut to a square.
package cover

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"regexp"
)

// ErrNone means YouTube has no thumbnail for the song.
var ErrNone = errors.New("no cover")

var (
	youTubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	localID   = regexp.MustCompile(`^L[0-9a-f]{10}$`)
)

// HasOne reports whether a song can have a cover: it came from YouTube, so its ID is a
// video's. Songs imported from files have IDs of "L" and ten hex digits.
func HasOne(id string) bool { return youTubeID.MatchString(id) && !localID.MatchString(id) }

// URL is where YouTube keeps a video's 480x360 thumbnail.
func URL(id string) string { return "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg" }

// Fetch downloads a song's thumbnail and returns it as a square JPEG.
func Fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNone
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching a cover: %s", resp.Status)
	}
	img, err := jpeg.Decode(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("reading a cover: %w", err)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, Square(img), &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Square cuts the middle square out of a thumbnail. YouTube letterboxes wide video into a
// 4:3 frame, so the square is three quarters of the height, which leaves the bars out.
func Square(img image.Image) image.Image {
	b := img.Bounds()
	side := min(b.Dx(), b.Dy()*3/4)
	x, y := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	for dy := 0; dy < side; dy++ {
		for dx := 0; dx < side; dx++ {
			dst.Set(dx, dy, img.At(x+dx, y+dy))
		}
	}
	return dst
}
