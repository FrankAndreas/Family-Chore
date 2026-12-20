// Package background runs the work that goes on after an answer was sent (a push, a manual backup) and lets the stop
// wait for it, a little: Docker kills the app ten seconds after the stop signal.
package background

import (
	"sync"
	"time"
)

var (
	mu      sync.Mutex
	running int
	idle    = make(chan struct{}) // closed while nothing runs
)

func init() { close(idle) }

// Go runs f in a goroutine of its own that Wait waits for. A panic in f ends the program, as anywhere: f must not.
func Go(f func()) {
	mu.Lock()
	if running == 0 {
		idle = make(chan struct{})
	}
	running++
	mu.Unlock()
	go func() {
		defer done()
		f()
	}()
}

func done() {
	mu.Lock()
	defer mu.Unlock()
	running--
	if running == 0 {
		close(idle)
	}
}

// Wait waits until everything started with Go has ended, at most timeout. It tells whether all has ended.
func Wait(timeout time.Duration) bool {
	mu.Lock()
	ch := idle
	mu.Unlock()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
		return false
	}
}
