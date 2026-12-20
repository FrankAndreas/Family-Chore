// Package clock is the app's time, so tests can fix the date.
package clock

import (
	"sync"
	"time"
)

// Clock tells the time.
type Clock interface {
	Now() time.Time
}

// Real is the system clock, telling the time in Loc (the family's time zone; nil: the server's), so the app's day is
// the family's day.
type Real struct {
	Loc *time.Location
}

// Now implements Clock.
func (r Real) Now() time.Time {
	if r.Loc == nil {
		return time.Now()
	}
	return time.Now().In(r.Loc)
}

// Fixed is a clock a test sets and moves.
type Fixed struct {
	mu  sync.Mutex
	now time.Time
}

// NewFixed is a clock standing at t.
func NewFixed(t time.Time) *Fixed { return &Fixed{now: t} }

// Now implements Clock.
func (f *Fixed) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Set moves the clock to t.
func (f *Fixed) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = t
}

// Advance moves the clock on by d.
func (f *Fixed) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}
