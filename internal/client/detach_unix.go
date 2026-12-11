//go:build !windows

package client

import "syscall"

// detached starts the server in its own session, so closing the terminal doesn't stop it.
func detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
