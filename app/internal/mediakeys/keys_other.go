//go:build !darwin

package mediakeys

// Run waits for done: the media keys are only taken on macOS so far.
func Run(_ Doer, _ func() bool, _ Covers, done <-chan struct{}) { <-done }
