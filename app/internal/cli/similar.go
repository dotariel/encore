package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"encore/internal/enrich"
	"encore/internal/library"
	"encore/internal/tui"
)

// newSimilar is swapped in tests, which never reach MusicBrainz or ListenBrainz.
var newSimilar = func(s library.Settings) tui.SimilarFinder {
	contact, _ := s.ContactValue()
	return enrich.NewFinder(enrich.Options{Version: Version(), Contact: contact})
}

func similarCommand(lib *library.Library, query string, out io.Writer) error {
	if query == "" {
		return errors.New("similar needs a song number, id or text")
	}
	tracks, err := lib.Load()
	if err != nil {
		return err
	}
	seed, err := library.One(tracks, query)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	found, err := newSimilar(lib.Settings()).Similar(ctx, seed, tracks, 0)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Songs like %s:\n", seed.Name())
	for i, c := range found {
		how := "encore add " + c.Fetch
		if c.LibraryID != "" {
			how = "in the library (" + c.LibraryID + ")"
		}
		fmt.Fprintf(out, "%3d. %s  (%s)\n     %s\n", i+1, c.Name(), c.Reason, how)
	}
	return nil
}
