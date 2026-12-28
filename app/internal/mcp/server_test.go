package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"encore/internal/client"
	"encore/internal/fetch"
	"encore/internal/library"
	"encore/internal/lyrics"
	"encore/internal/protocol"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeLyrics answers every lookup with Waterloo's lyrics, timed.
type fakeLyrics struct{}

func (fakeLyrics) Lookup(_ context.Context, artist, title string, _ float64) (lyrics.Answer, error) {
	if title != "Waterloo" {
		return lyrics.Answer{}, nil
	}
	return lyrics.Answer{Synced: "[00:10.00]My my\n[00:12.00]At Waterloo Napoleon did surrender"}, nil
}

type fakeFetcher struct {
	FetchFunc  func(ctx context.Context, input string) (library.Track, error)
	ImportFunc func(path string, each func(fetch.Imported)) error
}

func (f fakeFetcher) Fetch(ctx context.Context, input string) (library.Track, error) {
	return f.FetchFunc(ctx, input)
}

func (f fakeFetcher) Import(_ context.Context, path string, each func(fetch.Imported)) error {
	return f.ImportFunc(path, each)
}

// fakePlayer records requests and answers with a playing state, or with DoFunc when set.
type fakePlayer struct {
	DoFunc   func(req protocol.Request, start bool) (protocol.Reply, error)
	requests []protocol.Request
	starts   []bool
}

func (f *fakePlayer) Do(req protocol.Request, start bool) (protocol.Reply, error) {
	f.requests = append(f.requests, req)
	f.starts = append(f.starts, start)
	if f.DoFunc != nil {
		return f.DoFunc(req, start)
	}
	return protocol.Reply{OK: true, State: &protocol.State{State: protocol.Playing}}, nil
}

func (f *fakePlayer) cmds() string {
	var out []string
	for _, r := range f.requests {
		out = append(out, r.Cmd)
	}
	return strings.Join(out, ",")
}

func writeTrack(t *testing.T, dir, id, artist, title string) {
	meta, _ := json.Marshal(library.Track{ID: id, Artist: artist, Title: title, Duration: 200})
	if err := os.WriteFile(filepath.Join(dir, id+".json"), meta, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".m4a"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
}

type fakeSimilar struct {
	SimilarFunc func(seed library.Track, limit int) ([]fetch.Candidate, error)
}

func (f fakeSimilar) Similar(_ context.Context, seed library.Track, _ []library.Track, limit int) ([]fetch.Candidate, error) {
	return f.SimilarFunc(seed, limit)
}

// beforeEach connects an MCP client to a server over a library of three songs, sorted
// 1 Abba, 2 Blondie, 3 Blur.
func beforeEach(t *testing.T) (*sdk.ClientSession, *fakePlayer, *fakeFetcher, *library.Library) {
	return beforeEachWith(t, fakeSimilar{SimilarFunc: func(library.Track, int) ([]fetch.Candidate, error) {
		return nil, errors.New("unexpected lookup")
	}})
}

// beforeEachWith is beforeEach with the finder similar_songs asks.
func beforeEachWith(t *testing.T, similar SimilarFinder) (*sdk.ClientSession, *fakePlayer, *fakeFetcher, *library.Library) {
	lib, leaf := library.NewLibrary(t.TempDir()), library.NewLibrary(t.TempDir())
	writeTrack(t, lib.Dir, "aaaaaaaaaaa", "Abba", "Waterloo")
	writeTrack(t, lib.Dir, "bbbbbbbbbbb", "Blondie", "Call Me")
	writeTrack(t, lib.Dir, "ccccccccccc", "Blur", "Song 2")
	p := &fakePlayer{}
	f := &fakeFetcher{FetchFunc: func(context.Context, string) (library.Track, error) {
		return library.Track{}, errors.New("unexpected fetch")
	}}
	ctx := context.Background()
	serverEnd, clientEnd := sdk.NewInMemoryTransports()
	srv, _ := NewServer(lib, leaf, f, p, fakeLyrics{}, similar, "test")
	if _, err := srv.Connect(ctx, serverEnd, nil); err != nil {
		t.Fatal(err)
	}
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, clientEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session, p, f, lib
}

// call runs a tool and returns its text and whether it was an error.
func call(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var text []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text = append(text, tc.Text)
		}
	}
	return strings.Join(text, "\n"), res.IsError
}

func TestShelveSongsMovesThemAllOrNoneAndShowsTheShelf(t *testing.T) {
	s, _, _, lib := beforeEach(t)

	moved, failed := call(t, s, "shelve_songs", map[string]any{"songs": []string{"1", "blondie"}, "shelf": "Classics"})
	_, refused := call(t, s, "shelve_songs", map[string]any{"songs": []string{"1", "nobody"}, "shelf": "Other"})
	listed, _ := call(t, s, "list_songs", map[string]any{"query": "blur"})

	a, _ := lib.Get("aaaaaaaaaaa")
	if failed || !refused || a.Shelf != "Classics" || strings.Count(moved, `"shelf":"Classics"`) != 2 {
		t.Errorf("failed %v, refused %v, shelf %q, result %s", failed, refused, a.Shelf, moved)
	}
	if !strings.Contains(listed, `"shelf":"Not shelved"`) {
		t.Errorf("listed %s", listed)
	}
}

func TestEveryToolIsListedAndDeletesAreMarkedDestructive(t *testing.T) {
	s, _, _, _ := beforeEach(t)

	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	var names, destructive []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Name == "similar_songs" && (tool.Annotations.ReadOnlyHint || !*tool.Annotations.OpenWorldHint) {
			t.Errorf("similar_songs annotations %+v, want openWorldHint only: it saves the radio", tool.Annotations)
		}
		if tool.Annotations != nil && tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint {
			destructive = append(destructive, tool.Name)
		}
	}
	slices.Sort(names)
	slices.Sort(destructive)
	want := "add_song,add_to_playlist,clear_up_next,create_playlist,delete_playlist,delete_song,describe_song,enqueue,get_lyrics,import_files,import_from_leaf,like_song,list_playlists,list_songs,list_tags,mute,next,now_playing,pause,play,previous,remove_from_playlist,rename_playlist,rename_song,resume,seek,set_loop,set_shuffle,set_volume,shelve_songs,show_playlist,similar_songs,stop,tag_songs"
	if strings.Join(names, ",") != want || strings.Join(destructive, ",") != "delete_playlist,delete_song" {
		t.Errorf("tools %v\ndestructive %v", names, destructive)
	}
}

func TestListSongsFiltersAndNumbers(t *testing.T) {
	s, _, _, _ := beforeEach(t)

	text, isErr := call(t, s, "list_songs", map[string]any{"query": "bl"})

	var got Songs
	json.Unmarshal([]byte(text), &got)
	if isErr || len(got.Songs) != 2 || got.Songs[0].N != 2 || got.Songs[1].Title != "Song 2" {
		t.Errorf("error %v songs %+v", isErr, got.Songs)
	}
}

func TestASongReferenceMatchingSeveralIsAnErrorListingThem(t *testing.T) {
	s, _, _, lib := beforeEach(t)

	text, isErr := call(t, s, "delete_song", map[string]any{"song": "bl"})

	if !isErr || !strings.Contains(text, `"bl" matches 2 songs`) || !strings.Contains(text, "3. Blur - Song 2") {
		t.Errorf("error %v text %q", isErr, text)
	}
	if !lib.Has("bbbbbbbbbbb") || !lib.Has("ccccccccccc") {
		t.Error("an ambiguous delete removed a song")
	}
}

func TestAddSongSavesThroughTheFetcherAndTellsTheServer(t *testing.T) {
	s, p, f, lib := beforeEach(t)
	f.FetchFunc = func(_ context.Context, input string) (library.Track, error) {
		writeTrack(t, lib.Dir, "ddddddddddd", "Donna Summer", "Hot Stuff")
		return library.Track{ID: "ddddddddddd", Artist: "Donna Summer", Title: "Hot Stuff"}, nil
	}

	text, isErr := call(t, s, "add_song", map[string]any{"request": "donna summer hot stuff"})

	var got Song
	json.Unmarshal([]byte(text), &got)
	if isErr || got.ID != "ddddddddddd" || got.N != 4 || p.cmds() != protocol.Reload || p.starts[0] {
		t.Errorf("error %v song %+v requests %s starts %v", isErr, got, p.cmds(), p.starts)
	}
}

func TestPlaylistToolsKeepOrderAndRefuseUnknownNames(t *testing.T) {
	s, _, _, _ := beforeEach(t)

	call(t, s, "create_playlist", map[string]any{"name": "Mix", "songs": []string{"3", "waterloo"}})
	call(t, s, "add_to_playlist", map[string]any{"name": "mix", "song": "call me"})
	call(t, s, "remove_from_playlist", map[string]any{"name": "Mix", "song": "1"})
	text, _ := call(t, s, "show_playlist", map[string]any{"name": "Mix"})
	missing, isErr := call(t, s, "show_playlist", map[string]any{"name": "Nope"})

	var got Playlist
	json.Unmarshal([]byte(text), &got)
	if len(got.Songs) != 2 || got.Songs[0].Title != "Song 2" || got.Songs[1].Title != "Call Me" {
		t.Errorf("playlist %+v", got)
	}
	if !isErr || !strings.Contains(missing, "no playlist") {
		t.Errorf("missing playlist: error %v text %q", isErr, missing)
	}
}

func TestPlayResolvesSongsAndPlaylistsAndStartsTheServer(t *testing.T) {
	s, p, _, lib := beforeEach(t)
	mix, _ := lib.CreatePlaylist("Mix")
	lib.AddToPlaylist(mix, "ccccccccccc")
	testCases := []struct {
		args map[string]any
		want protocol.Request
	}{
		{map[string]any{"song": "blondie"}, protocol.Request{Cmd: protocol.Play, ID: "bbbbbbbbbbb"}},
		{map[string]any{"playlist": "mix"}, protocol.Request{Cmd: protocol.PlayList, Source: "Mix"}},
		{map[string]any{"song": "3", "playlist": "Mix"}, protocol.Request{Cmd: protocol.PlayList, ID: "ccccccccccc", Source: "Mix"}},
		{map[string]any{}, protocol.Request{Cmd: protocol.Resume}},
		{map[string]any{"view": "artist:Abba"}, protocol.Request{Cmd: protocol.PlayList, Source: "@artist:Abba"}},
		{map[string]any{"song": "blondie", "view": "liked"}, protocol.Request{Cmd: protocol.PlayList, ID: "bbbbbbbbbbb", Source: "@liked"}},
	}

	for _, tc := range testCases {
		p.requests, p.starts = nil, nil
		_, isErr := call(t, s, "play", tc.args)
		got := p.requests[0]
		if isErr || got.Cmd != tc.want.Cmd || got.ID != tc.want.ID || got.Source != tc.want.Source || !p.starts[0] {
			t.Errorf("play %v sent %+v start %v, want %+v", tc.args, got, p.starts[0], tc.want)
		}
	}
}

func TestPlayRefusesAViewItDoesNotKnow(t *testing.T) {
	s, p, _, _ := beforeEach(t)

	text, isErr := call(t, s, "play", map[string]any{"view": "mood:happy"})

	if !isErr || !strings.Contains(text, "artist:<name>") || len(p.requests) != 0 {
		t.Errorf("error %v %q, requests %v", isErr, text, p.requests)
	}
}

func TestSetLoopLoopsThePlayingSongAndNowPlayingSaysSo(t *testing.T) {
	s, p, _, _ := beforeEach(t)
	p.DoFunc = func(protocol.Request, bool) (protocol.Reply, error) {
		return protocol.Reply{OK: true, State: &protocol.State{State: protocol.Playing, Loop: true}}, nil
	}

	call(t, s, "set_loop", map[string]any{"on": true})
	text, _ := call(t, s, "now_playing", nil)

	if r := p.requests[0]; r.Cmd != protocol.Loop || r.On == nil || !*r.On || !strings.Contains(text, `"loop":true`) {
		t.Errorf("request %+v, now_playing %s", r, text)
	}
}

func TestSeekVolumeAndShuffleBecomeServerRequests(t *testing.T) {
	s, p, _, _ := beforeEach(t)

	call(t, s, "seek", map[string]any{"to": "1:30"})
	call(t, s, "seek", map[string]any{"by": -10})
	call(t, s, "set_volume", map[string]any{"percent": 40})
	call(t, s, "set_shuffle", map[string]any{"on": true})
	call(t, s, "mute", map[string]any{"on": true})
	_, noArgs := call(t, s, "seek", map[string]any{})

	r := p.requests
	if *r[0].To != 90 || *r[1].By != -10 || *r[2].To != 0.4 || !*r[3].On || r[4].Cmd != protocol.Mute || !*r[4].On || !noArgs {
		t.Errorf("requests %+v; seek without args error %v", r, noArgs)
	}
}

func TestNowPlayingWithNoServerIsStoppedAndStartsNothing(t *testing.T) {
	s, p, _, _ := beforeEach(t)
	p.DoFunc = func(protocol.Request, bool) (protocol.Reply, error) { return protocol.Reply{}, client.ErrNoServer }

	text, isErr := call(t, s, "now_playing", nil)

	if isErr || !strings.Contains(text, `"state":"stopped"`) || p.starts[0] {
		t.Errorf("error %v text %q start %v", isErr, text, p.starts[0])
	}
}

func TestRenamingAPlaylistReloadsTheServer(t *testing.T) {
	s, p, _, lib := beforeEach(t)
	lib.CreatePlaylist("Mix")

	call(t, s, "rename_playlist", map[string]any{"name": "mix", "new_name": "Party"})

	if last := p.requests[len(p.requests)-1]; last.Cmd != protocol.Reload {
		t.Errorf("last request %+v, want a reload", last)
	}
}

func TestEnqueueResolvesTheSongAndClearUpNextEmptiesIt(t *testing.T) {
	s, p, _, _ := beforeEach(t)

	call(t, s, "enqueue", map[string]any{"song": "waterloo"})
	call(t, s, "clear_up_next", nil)

	if p.requests[0].Cmd != protocol.Enqueue || p.requests[0].ID != "aaaaaaaaaaa" || p.requests[1].Cmd != protocol.Dequeue || p.requests[1].ID != "" {
		t.Errorf("requests %+v", p.requests)
	}
}

func TestImportFilesReportsEachFileAndTellsTheServer(t *testing.T) {
	s, p, f, lib := beforeEach(t)
	dir := t.TempDir()
	f.ImportFunc = func(path string, each func(fetch.Imported)) error {
		writeTrack(t, lib.Dir, "Ldddddddddd", "Daft Punk", "Da Funk")
		each(fetch.Imported{Path: path + "/a.wav", Added: true, Track: library.Track{ID: "Ldddddddddd", Artist: "Daft Punk", Title: "Da Funk"}})
		each(fetch.Imported{Path: path + "/b.mp3", Track: library.Track{ID: "aaaaaaaaaaa", Title: "Waterloo"}})
		each(fetch.Imported{Path: path + "/c.mp3", Err: errors.New("no audio")})
		return nil
	}

	text, isErr := call(t, s, "import_files", map[string]any{"path": dir})
	missing, missingErr := call(t, s, "import_files", map[string]any{"path": "/no/such/folder"})

	var got FileImport
	json.Unmarshal([]byte(text), &got)
	if isErr || len(got.Added) != 1 || got.Added[0].N != 4 || len(got.Already) != 1 || got.Skipped[0].Error != "no audio" || p.cmds() != protocol.Reload {
		t.Errorf("error %v result %+v requests %s", isErr, got, p.cmds())
	}
	if !missingErr || !strings.Contains(missing, "nothing at /no/such/folder") {
		t.Errorf("missing: %v %q", missingErr, missing)
	}
}

func TestTheServerTellsAgentsHowToDJ(t *testing.T) {
	s, _, _, _ := beforeEach(t)

	got := s.InitializeResult().Instructions

	if !strings.Contains(got, "you are their DJ") || !strings.Contains(got, `"dj, something upbeat"`) || !strings.Contains(got, "now_playing") ||
		!strings.Contains(got, "Call list_tags first") || !strings.Contains(got, "not:debugging") {
		t.Errorf("instructions = %q", got)
	}
}

func TestListSongsFiltersOnMetadataAndHidesDislikes(t *testing.T) {
	s, _, _, lib := beforeEach(t)
	yes := true
	lib.UpdateTrack("aaaaaaaaaaa", func(tr *library.Track) error {
		tr.Tags = []string{"deep-work"}
		tr.Analysis = &library.Features{V: 2, BPM: 100, BPMConfidence: 0.8, Energy: 0.3, Instrumental: &yes}
		return nil
	})
	no := false
	lib.UpdateTrack("bbbbbbbbbbb", func(tr *library.Track) error { tr.Liked = &no; return nil })

	focus, _ := call(t, s, "list_songs", map[string]any{"instrumental": true, "bpm_min": 60, "bpm_max": 115, "tags": []string{"Deep Work"}})
	all, _ := call(t, s, "list_songs", nil)
	badSort, isErr := call(t, s, "list_songs", map[string]any{"sort": "loudest"})

	var got, every Songs
	json.Unmarshal([]byte(focus), &got)
	json.Unmarshal([]byte(all), &every)
	if len(got.Songs) != 1 || got.Songs[0].Sound == nil || got.Songs[0].Sound.BPM != 100 || got.Songs[0].Tags[0] != "deep-work" {
		t.Errorf("focus songs %+v", got.Songs)
	}
	if len(every.Songs) != 2 {
		t.Errorf("unfiltered list has %d songs, want the disliked one left out", len(every.Songs))
	}
	if !isErr || !strings.Contains(badSort, "sort is one of") {
		t.Errorf("bad sort: %v %q", isErr, badSort)
	}
}

func TestLikeTagAndDescribeChangeTheSongAndTellTheServer(t *testing.T) {
	s, p, _, lib := beforeEach(t)

	call(t, s, "like_song", map[string]any{"song": "waterloo", "liked": true})
	call(t, s, "tag_songs", map[string]any{"songs": []string{"1", "blondie"}, "add": []string{"Deploy Celebration"}})
	call(t, s, "describe_song", map[string]any{"song": "1", "description": "  starts quiet,   huge chorus "})
	tags, _ := call(t, s, "list_tags", nil)
	_, badTag := call(t, s, "tag_songs", map[string]any{"songs": []string{"1", "nobody"}, "add": []string{"x"}})

	a, _ := lib.Get("aaaaaaaaaaa")
	if a.Liked == nil || !*a.Liked || !a.HasTag("deploy-celebration") || a.Description != "starts quiet, huge chorus" {
		t.Errorf("song a %+v", a)
	}
	if !strings.Contains(tags, `"songs":2,"tag":"deploy-celebration"`) || !badTag {
		t.Errorf("tags %s; a bad song name was not refused", tags)
	}
	if c, _ := lib.Get("ccccccccccc"); c.HasTag("x") {
		t.Error("a refused tag_songs changed a song")
	}
	for _, r := range p.requests {
		if r.From != library.ByAgent {
			t.Errorf("request %s from %q, want agent", r.Cmd, r.From)
		}
	}
}

func TestNowPlayingCarriesTheSongsDetails(t *testing.T) {
	s, p, _, lib := beforeEach(t)
	lib.UpdateTrack("bbbbbbbbbbb", func(tr *library.Track) error { tr.Tags = []string{"focus"}; return nil })
	p.DoFunc = func(protocol.Request, bool) (protocol.Reply, error) {
		return protocol.Reply{OK: true, State: &protocol.State{State: protocol.Playing, Song: &protocol.Song{ID: "bbbbbbbbbbb", Title: "Call Me"}}}, nil
	}

	text, isErr := call(t, s, "now_playing", nil)

	if isErr || !strings.Contains(text, `"info":{`) || !strings.Contains(text, `"tags":["focus"]`) || !strings.Contains(text, `"state":"playing"`) {
		t.Errorf("now_playing %s", text)
	}
}

func TestGetLyricsReturnsTheWordsOrTheTimedText(t *testing.T) {
	s, _, _, lib := beforeEach(t)

	words, _ := call(t, s, "get_lyrics", map[string]any{"song": "waterloo"})
	timed, _ := call(t, s, "get_lyrics", map[string]any{"song": "1", "synced": true})
	none, isErr := call(t, s, "get_lyrics", map[string]any{"song": "blondie"})

	if !strings.Contains(words, `"lyrics":"My my\nAt Waterloo Napoleon did surrender"`) || !strings.Contains(words, `"timed":false`) {
		t.Errorf("words %s", words)
	}
	if !strings.Contains(timed, `[00:10.00]My my`) || !strings.Contains(timed, `"timed":true`) {
		t.Errorf("timed %s", timed)
	}
	if !isErr || !strings.Contains(none, "no lyrics found for Blondie - Call Me") {
		t.Errorf("none: %v %q", isErr, none)
	}
	if lrc, known := lib.Lyrics("aaaaaaaaaaa"); !known || lrc == "" {
		t.Error("lyrics were not cached beside the song")
	}
}

func TestSimilarSongsKeepsTheOrderMarksAndCapsTheLimit(t *testing.T) {
	var asked []string
	s, _, _, _ := beforeEachWith(t, fakeSimilar{SimilarFunc: func(seed library.Track, limit int) ([]fetch.Candidate, error) {
		asked = append(asked, fmt.Sprintf("%s %d", seed.ID, limit))
		return []fetch.Candidate{
			{Artist: "Pulp", Title: "Disco 2000", Reason: "more by Pulp", Fetch: "Pulp - Disco 2000"},
			{Artist: "Blondie", Title: "Call Me", Fetch: "Blondie - Call Me", LibraryID: "bbbbbbbbbbb"},
		}, nil
	}})

	text, isErr := call(t, s, "similar_songs", map[string]any{"song": "blur", "limit": 80})
	var got SimilarSongs
	json.Unmarshal([]byte(text), &got)

	if isErr || got.Seed != "Blur - Song 2" || len(got.Songs) != 2 || strings.Join(asked, ",") != "ccccccccccc 50" {
		t.Fatalf("error %v, asked %v, result %s", isErr, asked, text)
	}
	pulp, blondie := got.Songs[0], got.Songs[1]
	if pulp.InLibrary || pulp.Fetch != "Pulp - Disco 2000" || pulp.Reason != "more by Pulp" {
		t.Errorf("pulp %+v", pulp)
	}
	if !blondie.InLibrary || blondie.ID != "bbbbbbbbbbb" || blondie.Reason != "" {
		t.Errorf("blondie %+v", blondie)
	}
}

func TestSimilarSongsFailureIsAToolError(t *testing.T) {
	s, _, _, _ := beforeEachWith(t, fakeSimilar{SimilarFunc: func(library.Track, int) ([]fetch.Candidate, error) {
		return nil, errors.New("YouTube has no songs like Blur - Song 2")
	}})

	text, isErr := call(t, s, "similar_songs", map[string]any{"song": "blur"})

	if !isErr || !strings.Contains(text, "YouTube has no songs like Blur - Song 2") {
		t.Errorf("error %v text %q", isErr, text)
	}
}
