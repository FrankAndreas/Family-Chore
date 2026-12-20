package ratelimit_test

import (
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/ratelimit"
)

func TestAllowsTheLimitThenRefuses(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	l := ratelimit.New(20, time.Minute, func() time.Time { return now })
	for i := 1; i <= 20; i++ {
		if !l.Allow("10.0.0.1") {
			t.Fatalf("request %d refused", i)
		}
	}
	if l.Allow("10.0.0.1") {
		t.Fatal("the 21st request was allowed")
	}
}

func TestEachClientHasItsOwnCount(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	l := ratelimit.New(1, time.Minute, func() time.Time { return now })
	if !l.Allow("a") || l.Allow("a") || !l.Allow("b") {
		t.Fatal("clients share a count")
	}
}

func TestTheWindowEndsAMinuteAfterItsFirstRequest(t *testing.T) {
	// slowapi's default is a fixed window: it starts with the first request and the count starts again when it is over
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	l := ratelimit.New(2, time.Minute, func() time.Time { return now })
	l.Allow("a")
	now = now.Add(30 * time.Second)
	l.Allow("a")
	if l.Allow("a") {
		t.Fatal("a third request in the window")
	}
	now = now.Add(29 * time.Second)
	if l.Allow("a") {
		t.Fatal("allowed 59 seconds after the window began")
	}
	now = now.Add(time.Second)
	if !l.Allow("a") {
		t.Fatal("refused when the window was over")
	}
}

func TestOldClientsAreForgotten(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	l := ratelimit.New(1, time.Minute, func() time.Time { return now })
	for i := range 1000 {
		l.Allow(string(rune('a'+i%26)) + string(rune('a'+i/26)))
	}
	now = now.Add(2 * time.Minute)
	l.Allow("fresh")
	if n := l.Len(); n != 1 {
		t.Fatalf("%d clients are kept after their windows ended", n)
	}
}
