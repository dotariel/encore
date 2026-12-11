package cover

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOnlySongsFromYouTubeHaveCovers(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"hgQInx5xH5E", true}, {"Q_mQxKviRJM", true}, {"L1c56d657c2", false},
		{"1234567890", false}, {"soundcloud-123456789", false},
	}

	for _, c := range cases {
		if got := HasOne(c.id); got != c.want {
			t.Errorf("HasOne(%q) = %v, want %v", c.id, got, c.want)
		}
	}
}

func TestACoverIsTheLetterboxedThumbnailsMiddleSquare(t *testing.T) {
	thumb := image.NewRGBA(image.Rect(0, 0, 480, 360))
	for y := 45; y < 315; y++ {
		for x := 0; x < 480; x++ {
			thumb.Set(x, y, color.RGBA{R: 200, A: 255})
		}
	}
	var body bytes.Buffer
	jpeg.Encode(&body, thumb, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Write(body.Bytes())
	}))
	defer srv.Close()

	got, err := Fetch(context.Background(), srv.Client(), srv.URL+"/thumb")
	_, missing := Fetch(context.Background(), srv.Client(), srv.URL+"/missing")

	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 270 || b.Dy() != 270 {
		t.Errorf("cover is %v, want 270x270", b)
	}
	for _, p := range []image.Point{{2, 2}, {267, 267}} {
		if r, _, _, _ := img.At(p.X, p.Y).RGBA(); r>>8 < 150 {
			t.Errorf("corner %v is from the letterbox bars", p)
		}
	}
	if !errors.Is(missing, ErrNone) {
		t.Errorf("a missing thumbnail gives %v, want ErrNone", missing)
	}
}
