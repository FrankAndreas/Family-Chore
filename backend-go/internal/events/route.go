package events

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/family-chore/backend-go/internal/auth"
)

// PingEvery is how long a stream is quiet before a ping goes out, which keeps proxies from closing it and shows a
// closed browser.
const PingEvery = 30 * time.Second

// writeWithin is how long one write to a browser may take: a browser that vanished without closing its connection
// stops reading, and the write would wait for it as long as the system's TCP timeouts do.
const writeWithin = 10 * time.Second

// Register adds GET /events: the live stream of server-sent events. `connected` comes first, a `ping` after every 30
// quiet seconds, and every broadcast as it is made. The login is the hub's cookie, which the browser's EventSource
// sends by itself (the same address).
func Register(api huma.API, a *auth.Auth, h *Hub) {
	auth.LoggedIn(api, a, huma.Operation{
		OperationID: "sse_events", Method: http.MethodGet, Path: "/events", Tags: []string{"System"},
		Summary: "Sse Events",
		Description: "Server-Sent Events endpoint for real-time updates. The login is the family hub's cookie, which the " +
			"browser's EventSource sends by itself (same address); no token in the URL any more (spec 2026-10-30).",
		Responses: map[string]*huma.Response{"200": {
			Description: "Successful Response", Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{}}},
		}},
	}, func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
		return &huma.StreamResponse{Body: func(hc huma.Context) { serve(hc, h) }}, nil
	})
}

func serve(hc huma.Context, h *Hub) {
	r, w := humago.Unwrap(hc)
	rc := http.NewResponseController(w)
	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no") // nginx must not hold the stream back
	w.WriteHeader(http.StatusOK)

	sub := h.Subscribe()
	defer sub.Close()
	write := func(payload []byte) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(writeWithin))
		if _, err := w.Write(append(append([]byte("data: "), payload...), '\n', '\n')); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !write([]byte(`{"type": "connected"}`)) {
		return
	}
	newTicks := h.Ticks
	if newTicks == nil {
		newTicks = func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		}
	}
	ticks, stop := newTicks(PingEvery)
	defer stop()
	for {
		select {
		case payload, open := <-sub.C:
			if !open {
				return // dropped as too slow, or the app is stopping
			}
			if !write(payload) {
				return
			}
			// The quiet time starts again after a message, as Python's wait_for does: keep the ticker running (a
			// ping a little early is harmless)
		case <-ticks:
			if !write([]byte(`{"type": "ping"}`)) {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}
