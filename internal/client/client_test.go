package client

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tapedeck/internal/protocol"
)

// fakeServer answers each request with HandleFunc, and hello with version "v1".
type fakeServer struct {
	HandleFunc func(req protocol.Request) protocol.Reply
	mu         sync.Mutex
	seen       []string
	ln         net.Listener
}

func (f *fakeServer) listen(t *testing.T, path string) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	f.ln = ln
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
}

func (f *fakeServer) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req protocol.Request
		json.Unmarshal(line, &req)
		f.mu.Lock()
		f.seen = append(f.seen, req.Cmd)
		f.mu.Unlock()
		reply := protocol.Reply{OK: true, Version: "v1"}
		if req.Cmd != protocol.Hello && f.HandleFunc != nil {
			reply = f.HandleFunc(req)
		}
		json.NewEncoder(conn).Encode(reply)
	}
}

func (f *fakeServer) commands() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.seen, ",")
}

// beforeEach gives a socket path short enough for macOS (104 bytes at most) and a client for it.
func beforeEach(t *testing.T) (string, *Client) {
	dir, err := os.MkdirTemp("/tmp", "tc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	c := New(path, "/lib")
	c.Start = func() error { return errors.New("unexpected start") }
	t.Cleanup(c.Close)
	return path, c
}

func TestDoSaysHelloOnceThenSendsEachRequest(t *testing.T) {
	path, c := beforeEach(t)
	f := &fakeServer{HandleFunc: func(protocol.Request) protocol.Reply {
		return protocol.Reply{OK: true, State: &protocol.State{State: protocol.Playing}}
	}}
	f.listen(t, path)

	c.Do(protocol.Request{Cmd: protocol.Next}, false)
	reply, err := c.Do(protocol.Request{Cmd: protocol.GetState}, false)

	if err != nil || reply.State.State != protocol.Playing || f.commands() != "hello,next,state" || c.ServerVersion != "v1" {
		t.Errorf("err %v reply %+v commands %s version %q", err, reply, f.commands(), c.ServerVersion)
	}
}

func TestDoWithoutStartReportsNoServer(t *testing.T) {
	_, c := beforeEach(t)

	_, err := c.Do(protocol.Request{Cmd: protocol.GetState}, false)

	if !errors.Is(err, ErrNoServer) {
		t.Errorf("err = %v, want ErrNoServer", err)
	}
}

func TestDoStartsAServerWhenAllowedAndWaitsForIt(t *testing.T) {
	path, c := beforeEach(t)
	f := &fakeServer{}
	c.Start = func() error {
		go func() {
			time.Sleep(120 * time.Millisecond)
			f.listen(t, path)
		}()
		return nil
	}

	_, err := c.Do(protocol.Request{Cmd: protocol.Resume}, true)

	if err != nil || f.commands() != "hello,resume" {
		t.Errorf("err %v commands %s", err, f.commands())
	}
}

func TestRefusedRequestsAndHellosAreErrors(t *testing.T) {
	path, c := beforeEach(t)
	f := &fakeServer{HandleFunc: func(protocol.Request) protocol.Reply {
		return protocol.Reply{Error: "no playlist named \"x\""}
	}}
	f.listen(t, path)

	_, err := c.Do(protocol.Request{Cmd: protocol.PlayList, Source: "x"}, false)

	if err == nil || err.Error() != `no playlist named "x"` {
		t.Errorf("err = %v", err)
	}
}

func TestASlowServerTimesOutAndTheNextCallRedials(t *testing.T) {
	path, c := beforeEach(t)
	var answered atomic.Bool
	f := &fakeServer{HandleFunc: func(protocol.Request) protocol.Reply {
		if !answered.Swap(true) {
			time.Sleep(replyTimeout + 200*time.Millisecond)
		}
		return protocol.Reply{OK: true}
	}}
	f.listen(t, path)

	_, timedOut := c.Do(protocol.Request{Cmd: protocol.GetState}, false)
	_, err := c.Do(protocol.Request{Cmd: protocol.GetState}, false)

	if timedOut == nil || timedOut.Error() != "the tapedeck server did not answer" || err != nil {
		t.Errorf("first %v second %v", timedOut, err)
	}
	if f.commands() != "hello,state,hello,state" {
		t.Errorf("commands %s, want a fresh hello after the timeout", f.commands())
	}
}
