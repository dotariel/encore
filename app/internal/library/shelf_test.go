package library

import (
	"strings"
	"testing"
	"time"
)

func shelfTracks() []Track {
	return []Track{
		{ID: "a", Artist: "Abba", Shelf: "Pop"},
		{ID: "b", Artist: "abba"},
		{ID: "c", Artist: "Boards", Genres: []string{"ambient", "electronic"}, Shelf: "Ambient"},
		{ID: "d", Artist: "Chem", Genres: []string{"house", "electronic"}, Shelf: "House"},
		{ID: "e", Artist: "Daft", Genres: []string{"House", "electronic"}},
		{ID: "f", Artist: "Eno", Shelf: "ambient"},
		{ID: "g", Artist: "Fado", Genres: []string{"fado"}},
	}
}

func shelfNames(tracks []Track) string {
	var out []string
	for _, t := range tracks {
		out = append(out, t.ID+" "+t.On)
	}
	return strings.Join(out, ", ")
}

func TestUnplacedSongsGoWithTheirArtistThenTheirGenres(t *testing.T) {
	tracks := shelfTracks()

	shelve(tracks)

	want := "a Pop, b Pop, c Ambient, d House, e House, f Ambient, g Not shelved"
	if got := shelfNames(tracks); got != want {
		t.Errorf("shelves %s, want %s", got, want)
	}
}

func TestALibraryHasNoShelvesUntilASongIsPlaced(t *testing.T) {
	tracks := viewTracks(time.Now())

	shelve(tracks)

	if got := shelfNames(ByShelf(tracks)); got != "a , b , c , d " {
		t.Errorf("shelves %q, want none and library order", got)
	}
}

func TestByShelfGoesAToZWithTheUnshelvedLast(t *testing.T) {
	tracks := shelfTracks()
	tracks[0].Shelf = "Zouk"
	shelve(tracks)

	ordered := ByShelf(tracks)

	if got := viewIDs(ordered); got != "c,f,d,e,a,b,g" {
		t.Errorf("order %s", got)
	}
	if got := viewIDs(tracks); got != "a,b,c,d,e,f,g" {
		t.Errorf("ByShelf reordered its argument: %s", got)
	}
}

func TestAShelfIsAView(t *testing.T) {
	tracks := shelfTracks()
	shelve(tracks)

	v, ok := ParseView("@shelf:ambient")

	if got := viewIDs(v.Songs(tracks, nil, time.Now())); !ok || got != "c,f" || v.Name() != "Shelf · ambient" {
		t.Errorf("ok %v songs %s name %q", ok, got, v.Name())
	}
}

func TestSetShelfTidiesTheNameAndRefusesALongOne(t *testing.T) {
	var tr Track

	err := SetShelf(&tr, "  Modern   rock ")
	long := SetShelf(&tr, strings.Repeat("x", 41))

	if err != nil || long == nil || tr.Shelf != "Modern rock" {
		t.Errorf("err %v, long %v, shelf %q", err, long, tr.Shelf)
	}
}

func TestAGuessIsNeverSaved(t *testing.T) {
	lib := NewLibrary(t.TempDir())
	for _, tr := range []Track{{ID: "a", Artist: "Abba", Title: "Waterloo", Shelf: "Pop"}, {ID: "b", Artist: "Abba", Title: "Fernando"}} {
		if err := writeAtomic(lib.AudioPath(tr.ID), []byte("a")); err != nil {
			t.Fatal(err)
		}
		if err := lib.writeMeta(tr); err != nil {
			t.Fatal(err)
		}
	}
	tracks, err := lib.Load()
	if err != nil {
		t.Fatal(err)
	}
	b, err := One(tracks, "fernando")
	if err != nil {
		t.Fatal(err)
	}

	_, err = lib.Rename(b, "Abba", "Fernando (Live)")

	saved, _ := lib.Get("b")
	if err != nil || b.On != "Pop" || saved.Shelf != "" {
		t.Errorf("err %v, shown on %q, saved %q", err, b.On, saved.Shelf)
	}
}
