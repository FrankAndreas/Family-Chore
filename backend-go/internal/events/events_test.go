package events

import (
	"testing"
	"time"
)

func TestBroadcastReachesEverySubscriber(t *testing.T) {
	h := NewHub(8)
	a, b := h.Subscribe(), h.Subscribe()
	h.Broadcast(map[string]any{"type": "task_completed", "data": map[string]any{"user_id": 3}})
	for _, s := range []*Subscription{a, b} {
		select {
		case got := <-s.C:
			if want := `{"type": "task_completed", "data": {"user_id": 3}}`; string(got) != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("no message")
		}
	}
}

func TestAMessageWithoutDataSendsNull(t *testing.T) {
	h := NewHub(8)
	s := h.Subscribe()
	h.Broadcast(map[string]any{"type": "ping, \"x\": 1"})
	if got, want := string(<-s.C), `{"type": "ping, \"x\": 1", "data": null}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestUnsubscribeStopsDelivery(t *testing.T) {
	h := NewHub(8)
	s := h.Subscribe()
	if h.Subscribers() != 1 {
		t.Fatalf("subscribers = %d", h.Subscribers())
	}
	s.Close()
	s.Close() // twice is fine
	if h.Subscribers() != 0 {
		t.Fatalf("subscribers = %d after Close", h.Subscribers())
	}
	h.Broadcast(map[string]any{"type": "x"})
}

// Review Focus 4: a browser that vanished without closing its stream never reads again; the others go on.
func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	h := NewHub(2)
	stuck := h.Subscribe() // never reads
	live := h.Subscribe()
	got := make(chan int, 1)
	go func() {
		n := 0
		for range live.C {
			n++
			if n == 10 {
				got <- n
				return
			}
		}
	}()
	finished := make(chan struct{})
	go func() {
		for range 10 {
			h.Broadcast(map[string]any{"type": "task_completed"})
			time.Sleep(time.Millisecond) // the live one keeps up
		}
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("a broadcast blocked on the subscriber that never reads")
	}
	select {
	case <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("the reading subscriber missed messages")
	}
	if h.Subscribers() != 1 {
		t.Fatalf("subscribers = %d, want only the live one", h.Subscribers())
	}
	// The stuck one is closed: after its buffer it reads the end
	n := 0
	for range stuck.C {
		n++
	}
	if n != 2 {
		t.Fatalf("the stuck subscriber had %d messages buffered, want 2", n)
	}
}

func TestCloseEndsEveryStream(t *testing.T) {
	h := NewHub(2)
	s := h.Subscribe()
	h.Close()
	if _, ok := <-s.C; ok {
		t.Fatal("stream still open after Close")
	}
	if late := h.Subscribe(); late != nil {
		if _, ok := <-late.C; ok {
			t.Fatal("a new subscriber of a closed hub got a stream")
		}
	}
}
