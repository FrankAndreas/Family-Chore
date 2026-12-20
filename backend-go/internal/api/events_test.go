package api_test

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
)

func TestEventsNeedALogin(t *testing.T) {
	s := apitest.New(t)
	wantError(t, s.Do("GET", "/events", nil), 401, "not_logged_in")
	wantError(t, s.Do("GET", "/events", nil, apitest.OutsideIP), 401, "not_logged_in")
}

// stream opens /events on a real server, as the browser's EventSource does with the hub cookie.
type stream struct {
	t      *testing.T
	resp   *http.Response
	lines  chan string
	server *httptest.Server
}

func openStream(t *testing.T, s *apitest.Server) *stream {
	t.Helper()
	server := httptest.NewServer(s.Handler)
	t.Cleanup(server.Close)
	req, _ := http.NewRequestWithContext(t.Context(), "GET", server.URL+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+fakehub.Token(admin))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	st := &stream{t: t, resp: resp, lines: make(chan string, 100), server: server}
	go func() {
		defer close(st.lines)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			st.lines <- sc.Text()
		}
	}()
	return st
}

// next is the next "data:" line.
func (st *stream) next() string {
	st.t.Helper()
	for {
		select {
		case line, ok := <-st.lines:
			if !ok {
				st.t.Fatal("the stream ended")
			}
			if strings.HasPrefix(line, "data: ") {
				return strings.TrimPrefix(line, "data: ")
			}
		case <-time.After(5 * time.Second):
			st.t.Fatal("no event within 5 seconds")
		}
	}
}

func TestEventsConnectedThenPing(t *testing.T) {
	hub := events.NewHub(16)
	ticks := make(chan time.Time)
	var every time.Duration
	hub.Ticks = func(d time.Duration) (<-chan time.Time, func()) {
		every = d
		return ticks, func() {}
	}
	s := apitest.New(t, apitest.WithEvents(hub))
	st := openStream(t, s)
	h := st.resp.Header
	if st.resp.StatusCode != 200 || !strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") ||
		h.Get("Cache-Control") != "no-cache" || h.Get("X-Accel-Buffering") != "no" || h.Get("Connection") != "keep-alive" {
		t.Fatalf("status %d, headers %v", st.resp.StatusCode, h)
	}
	if got := st.next(); got != `{"type": "connected"}` {
		t.Fatalf("first event = %s", got)
	}
	// 30 seconds without news: a ping (the fake clock says so)
	ticks <- time.Time{}
	if got := st.next(); got != `{"type": "ping"}` {
		t.Fatalf("event = %s", got)
	}
	if every != 30*time.Second {
		t.Fatalf("the ping comes every %v, want 30s", every)
	}
	// a broadcast of the app reaches the stream, as Python writes it
	kim := s.AddPerson("Kim", "Child")
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 20, DefaultDueTime: "18:00"})
	instance := s.InsertInstance(task, kim, apitest.Today, "PENDING")
	wantStatus(t, s.As("Kim").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	if got := st.next(); !strings.HasPrefix(got, `{"type": "task_completed", "data": {`) {
		t.Fatalf("event = %s", got)
	}
}

func TestEventsStreamCountsAsASubscriberUntilItCloses(t *testing.T) {
	hub := events.NewHub(16)
	s := apitest.New(t, apitest.WithEvents(hub))
	st := openStream(t, s)
	st.next()
	if hub.Subscribers() != 1 {
		t.Fatalf("subscribers = %d", hub.Subscribers())
	}
	st.resp.Body.Close()
	deadline := time.Now().Add(5 * time.Second)
	for hub.Subscribers() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the closed stream is still a subscriber")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEventsStreamEndsWhenTheAppStops(t *testing.T) {
	hub := events.NewHub(16)
	s := apitest.New(t, apitest.WithEvents(hub))
	st := openStream(t, s)
	st.next()
	hub.Close()
	select {
	case _, ok := <-st.lines:
		if ok {
			// a last line or two, then the end
			for range st.lines {
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream stays open after the hub is closed")
	}
}

func TestEventsWithoutABrokerStillAnswers(t *testing.T) {
	// the hub of the app is made when none is given
	s := apitest.New(t)
	st := openStream(t, s)
	if got := st.next(); got != `{"type": "connected"}` {
		t.Fatalf("first event = %s", got)
	}
}
