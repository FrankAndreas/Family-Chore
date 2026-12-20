// Package events is the live updates' side of the API (GET /events): a Hub that fans every broadcast out to the open
// streams, and the route that serves one stream to a browser.
package events

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"sync"
	"time"
)

// Broker sends a message to everyone who listens to the live stream. A broadcast never blocks on a listener that has
// gone away.
type Broker interface {
	Broadcast(message map[string]any)
}

// DefaultBuffer is how many messages a stream may be behind before it is dropped. The family has a handful of
// browsers and a message is a few dozen bytes: a stream 64 messages behind is not read any more.
const DefaultBuffer = 64

// Hub is the Broker of the running app: it keeps the open streams and hands each broadcast to every one of them
// without waiting. A stream whose buffer is full (a browser that vanished without closing it) is closed and dropped.
type Hub struct {
	// Ticks makes the ping timer of a stream: a channel that gets a value every d, and the function that stops it.
	// nil: a time.Ticker. Tests give a timer of their own.
	Ticks func(d time.Duration) (<-chan time.Time, func())

	buffer int
	mu     sync.Mutex
	subs   map[*Subscription]struct{}
	closed bool
}

// NewHub is a Hub whose streams hold buffer messages each (DefaultBuffer if buffer < 1).
func NewHub(buffer int) *Hub {
	if buffer < 1 {
		buffer = DefaultBuffer
	}
	return &Hub{buffer: buffer, subs: map[*Subscription]struct{}{}}
}

// Subscription is one stream: C gives the messages as they are sent in the stream (the JSON of Python's message), and
// is closed when the stream is dropped, or the Hub is closed.
type Subscription struct {
	C    <-chan []byte
	ch   chan []byte
	hub  *Hub
	gone bool // under hub.mu
}

// Subscribe opens a stream. On a closed Hub the stream is closed at once.
func (h *Hub) Subscribe() *Subscription {
	ch := make(chan []byte, h.buffer)
	s := &Subscription{C: ch, ch: ch, hub: h}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		s.gone = true
		close(ch)
		return s
	}
	h.subs[s] = struct{}{}
	return s
}

// Close ends the stream; calling it again is fine.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.drop(s)
}

// drop is called with h.mu held.
func (h *Hub) drop(s *Subscription) {
	if s.gone {
		return
	}
	s.gone = true
	delete(h.subs, s)
	close(s.ch)
}

// Subscribers is the number of open streams.
func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Close ends every stream (the app is stopping: an open stream would hold the stop up) and takes no new ones.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		h.drop(s)
	}
}

// Broadcast sends the message ({"type", "data"}, data null when missing) to every stream. It never waits: a stream
// that is full is dropped.
func (h *Hub) Broadcast(message map[string]any) {
	payload := encode(message)
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		select {
		case s.ch <- payload:
		default:
			slog.Warn("A live stream is not read any more and is closed")
			h.drop(s)
		}
	}
	slog.Debug("SSE broadcast", "type", message["type"], "clients", len(h.subs))
}

// encode is json.dumps({"type": type, "data": data}) of Python's broadcaster: type first, then data, with a space
// after the colons and commas.
func encode(message map[string]any) []byte {
	var buf bytes.Buffer
	buf.WriteString(`{"type": `)
	buf.Write(marshal(message["type"]))
	buf.WriteString(`, "data": `)
	buf.Write(marshal(message["data"]))
	buf.WriteByte('}')
	return pySpaces(buf.Bytes())
}

func marshal(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte("null")
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// pySpaces puts the space Python's json.dumps writes after every colon and comma outside of strings, where it is
// missing. The envelope above already has its own.
func pySpaces(in []byte) []byte {
	out := make([]byte, 0, len(in)+16)
	inString, escaped := false, false
	for i, c := range in {
		out = append(out, c)
		switch {
		case escaped:
			escaped = false
		case inString && c == '\\':
			escaped = true
		case c == '"':
			inString = !inString
		case !inString && (c == ':' || c == ',') && i+1 < len(in) && in[i+1] != ' ':
			out = append(out, ' ')
		}
	}
	return out
}
