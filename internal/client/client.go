// Package client talks to the playback server, starting it when asked to and none answers.
package client

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"tapedeck/internal/protocol"
)

const (
	replyTimeout = 2 * time.Second
	startTimeout = 3 * time.Second
	startPoll    = 50 * time.Millisecond
)

var ErrNoServer = errors.New("no tapedeck server is running")

type Client struct {
	path    string
	library string
	// Start launches a server; tests swap it so none forks a real process.
	Start func() error
	// ServerVersion is the build of the server last connected to, from its hello.
	ServerVersion string

	mu   sync.Mutex
	conn net.Conn
	r    *bufio.Reader
}

// New talks to the server at path that plays from the library directory library.
func New(path, library string) *Client {
	return &Client{path: path, library: library, Start: StartServer}
}

// Do sends req and returns the reply. With start set, a missing server is started first;
// otherwise Do returns ErrNoServer. A reply the server refused is returned with its error.
func (c *Client) Do(req protocol.Request, start bool) (protocol.Reply, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		if err := c.connect(start); err != nil {
			return protocol.Reply{}, err
		}
	}
	reply, err := c.send(req)
	if err != nil {
		c.closeLocked()
		return reply, err
	}
	if !reply.OK {
		return reply, errors.New(reply.Error)
	}
	return reply, nil
}

func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
}

func (c *Client) closeLocked() {
	if c.conn != nil {
		c.conn.Close()
		c.conn, c.r = nil, nil
	}
}

func (c *Client) connect(start bool) error {
	conn, err := net.Dial("unix", c.path)
	if err != nil && start {
		conn, err = c.startAndDial()
	}
	if err != nil {
		if start {
			return err
		}
		return ErrNoServer
	}
	c.conn, c.r = conn, bufio.NewReader(conn)
	hello, err := c.send(protocol.Request{Cmd: protocol.Hello, Library: c.library})
	if err == nil && !hello.OK {
		err = errors.New(hello.Error)
	}
	if err != nil {
		c.closeLocked()
		return err
	}
	c.ServerVersion = hello.Version
	return nil
}

func (c *Client) startAndDial() (net.Conn, error) {
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("could not start the server: %w", err)
	}
	deadline := time.Now().Add(startTimeout)
	for {
		conn, err := net.Dial("unix", c.path)
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("could not start the server: see %s", LogPath())
		}
		time.Sleep(startPoll)
	}
}

func (c *Client) send(req protocol.Request) (protocol.Reply, error) {
	var reply protocol.Reply
	c.conn.SetDeadline(time.Now().Add(replyTimeout))
	line, err := json.Marshal(req)
	if err != nil {
		return reply, err
	}
	if _, err := c.conn.Write(append(line, '\n')); err != nil {
		return reply, ErrNoServer
	}
	raw, err := c.r.ReadBytes('\n')
	var netErr net.Error
	switch {
	case errors.As(err, &netErr) && netErr.Timeout():
		return reply, errors.New("the tapedeck server did not answer")
	case err != nil:
		return reply, ErrNoServer
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return reply, fmt.Errorf("reading the server's reply: %w", err)
	}
	return reply, nil
}

// StartServer runs this binary's server in its own session, so it outlives the client and
// the terminal. The server writes its own log.
func StartServer() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "server")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// LogPath is where the server logs: ~/Library/Logs/tapedeck on macOS, else the XDG state
// directory.
func LogPath() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Logs", "tapedeck", "server.log")
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "tapedeck", "server.log")
}
