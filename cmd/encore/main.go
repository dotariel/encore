package main

import (
	"os"
	"runtime"

	"encore/internal/cli"
)

// The main goroutine stays on the main thread, where macOS calls the media key handlers.
func init() { runtime.LockOSThread() }

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.IO{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}))
}
