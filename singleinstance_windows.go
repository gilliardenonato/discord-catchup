//go:build windows

package main

import (
	"net"
	"time"

	"golang.org/x/sys/windows"
)

const wakeTimeout = 500 * time.Millisecond

// A named kernel mutex plus a tiny loopback listener is the standard
// single-instance pattern on Windows: the mutex tells a second launch that
// one is already running, and the listener lets that second launch ask the
// first one to bring its window to front instead of just silently exiting
// with no feedback.
const (
	singleInstanceMutexName = `Global\DiscordCatchupSingleInstanceMutex`
	wakeAddr                = "127.0.0.1:47391"
)

// acquireSingleInstanceLock reports whether another instance of the app is
// already running. If so, it also asks that instance to show its window
// before returning.
func acquireSingleInstanceLock() bool {
	name, err := windows.UTF16PtrFromString(singleInstanceMutexName)
	if err != nil {
		return false // can't even check — better to let a real launch through than block it
	}
	_, err = windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		wakeExistingInstance()
		return true
	}
	return false
}

func wakeExistingInstance() {
	conn, err := net.DialTimeout("tcp", wakeAddr, wakeTimeout)
	if err != nil {
		return // the running instance might be mid-startup; nothing more we can do here
	}
	defer conn.Close()
	conn.Write([]byte("show"))
}

// listenForWakeRequests runs for the rest of the process's life, calling
// onWake every time a second launch of the app asks to be brought to front.
func listenForWakeRequests(onWake func()) {
	ln, err := net.Listen("tcp", wakeAddr)
	if err != nil {
		return // another local process already holds this port — not fatal, just no wake-up
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
			onWake()
		}
	}()
}
