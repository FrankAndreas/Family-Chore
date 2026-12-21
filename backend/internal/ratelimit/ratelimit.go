// Package ratelimit counts requests per client in a fixed window, as slowapi's default does: the window starts with a
// client's first request and the count starts again when it is over.
package ratelimit

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// Limiter allows Limit requests per Window per key.
type Limiter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	clients map[string]*count
	swept   time.Time
}

type count struct {
	ends time.Time
	n    int
}

// New is a limiter of limit requests per window; now is the clock.
func New(limit int, window time.Duration, now func() time.Time) *Limiter {
	return &Limiter{limit: limit, window: window, now: now, clients: map[string]*count{}}
}

// Allow counts a request of the client and says whether it is within the limit.
func (l *Limiter) Allow(key string) bool {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	// Clients whose window is over are forgotten, at most once a window, so the map stays small
	if now.Sub(l.swept) >= l.window {
		for k, c := range l.clients {
			if !now.Before(c.ends) {
				delete(l.clients, k)
			}
		}
		l.swept = now
	}
	c := l.clients[key]
	if c == nil || !now.Before(c.ends) {
		c = &count{ends: now.Add(l.window)}
		l.clients[key] = c
	}
	c.n++
	return c.n <= l.limit
}

// Len is the number of clients kept (tests).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.clients)
}

// Exceeded is the answer slowapi's handler gave: 429 and {"error": "Rate limit exceeded: 20 per 1 minute"}.
type Exceeded struct {
	Message string `json:"error"`
}

func (e *Exceeded) Error() string  { return e.Message }
func (e *Exceeded) GetStatus() int { return http.StatusTooManyRequests }

// Check counts the request against the limit per client address and request path (slowapi's key). A nil limiter
// (TESTING=True) allows everything.
func (l *Limiter) Check(r *http.Request) error {
	if l == nil {
		return nil
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !l.Allow(host + " " + r.URL.Path) {
		return &Exceeded{Message: "Rate limit exceeded: 20 per 1 minute"}
	}
	return nil
}
