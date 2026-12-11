package library

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockAll covers the whole file, as flock does elsewhere.
const lockAll = ^uint32(0)

func lockFileExclusive(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, lockAll, lockAll, &windows.Overlapped{})
}

func unlockFile(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, lockAll, lockAll, &windows.Overlapped{})
}

// alive reports whether a process is still running: Windows opens a handle only to a
// process that exists, and its exit code is STILL_ACTIVE until it ends.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	const stillActive = 259
	return windows.GetExitCodeProcess(h, &code) == nil && code == stillActive
}
