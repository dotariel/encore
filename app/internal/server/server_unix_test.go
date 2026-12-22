//go:build !windows

package server

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"encore/internal/protocol"
)

// whileScanning runs scan with one song file of the library held open by a FIFO, runs
// during while scan waits on it, then lets the scan finish.
func whileScanning(t *testing.T, dir string, scan, during func()) {
	t.Helper()
	slow := filepath.Join(dir, "slow.json")
	if err := syscall.Mkfifo(slow, 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(slow)
	scanned := make(chan struct{})
	go func() {
		scan()
		close(scanned)
	}()
	// Opening the write end without blocking succeeds only once the scan has the FIFO open.
	deadline := time.Now().Add(2 * time.Second)
	w, err := os.OpenFile(slow, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	for err != nil {
		if time.Now().After(deadline) {
			t.Fatalf("the scan never read %s: %v", slow, err)
		}
		time.Sleep(5 * time.Millisecond)
		w, err = os.OpenFile(slow, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	}
	during()
	w.Close()
	<-scanned
}

func TestBackgroundPassesAnswerRequestsWhileReadingTheLibrary(t *testing.T) {
	s, _, lib := beforeEach(t)
	passes := map[string]func(){
		"analysis": func() { s.nextToAnalyze() },
		"covers":   func() { s.nextCover() },
		"enrich":   func() { s.nextToEnrich() },
	}
	for name, scan := range passes {
		whileScanning(t, lib.Dir, scan, func() {
			answered := make(chan struct{})
			go func() {
				s.Do(protocol.Request{Cmd: protocol.GetState})
				close(answered)
			}()
			select {
			case <-answered:
			case <-time.After(time.Second):
				t.Errorf("%s: a request waited on the library scan", name)
				<-answered
			}
		})
	}
}

func TestAPassThatFindsTheMusicStartedDuringItsScanPicksNothing(t *testing.T) {
	s, _, lib := beforeEach(t)
	var analyze string
	var enrich bool

	whileScanning(t, lib.Dir, func() { analyze = s.nextToAnalyze() }, func() {
		do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	})
	do(t, s, protocol.Request{Cmd: protocol.Stop})
	whileScanning(t, lib.Dir, func() { _, enrich = s.nextToEnrich() }, func() {
		do(t, s, protocol.Request{Cmd: protocol.Play, ID: "a"})
	})

	if analyze != "" || enrich {
		t.Errorf("analysis picked %q, enrich picked a song %v, while a song played", analyze, enrich)
	}
}
