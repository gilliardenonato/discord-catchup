//go:build !windows

package main

// Single-instance enforcement is Windows-only for now: a no-op stub here
// rather than silently doing nothing unnoticed, so a future macOS/Linux
// port remembers this needs real work.
func acquireSingleInstanceLock() bool {
	return false
}

func listenForWakeRequests(onWake func()) {}
