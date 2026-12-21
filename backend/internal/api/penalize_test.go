package api_test

// Penalties (Python's users router and services/users.py; the service's own tests are in test_transactions.py,
// which Task 5 ports whole).

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

type recordingBroker struct {
	mu       sync.Mutex
	messages []map[string]any
}

func (b *recordingBroker) Broadcast(message map[string]any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.messages = append(b.messages, message)
}

type recordingPush struct {
	mu   sync.Mutex
	sent chan [3]any
}

func (p *recordingPush) Enabled() bool { return true }
func (p *recordingPush) SendToUser(_ context.Context, userID int64, title, body string) error {
	p.sent <- [3]any{userID, title, body}
	return nil
}

func TestPenalizeSuccess(t *testing.T) {
	broker, push := &recordingBroker{}, &recordingPush{sent: make(chan [3]any, 1)}
	s := apitest.New(t, apitest.WithEvents(broker), apitest.WithPush(push))
	kid := s.AddPerson("BadKid", "Child")
	exec(t, s, "UPDATE users SET current_points = 100, lifetime_points = 500 WHERE id = ?", kid)

	r := s.As(admin).Do("POST", fmt.Sprintf("/users/%d/penalize", kid), map[string]any{"points": 20, "reason": "Misbehaved"})
	wantStatus(t, r, 200)
	got := r.JSON()
	if got["success"] != true || got["points_deducted"] != 20.0 || got["remaining_points"] != 80.0 {
		t.Fatalf("answer = %s", r.Body)
	}
	user := row(t, s, "BadKid")
	if user.CurrentPoints != 80 || user.LifetimePoints != 500 { // lifetime should not change
		t.Fatalf("user = %+v", user)
	}
	var typ, description, timestamp string
	var base, awarded int64
	var multiplier float64
	var reference *int64
	err := s.DB.Conn.QueryRow(`SELECT type, base_points_value, multiplier_used, awarded_points, description,
		reference_instance_id, CAST(timestamp AS TEXT) FROM transactions WHERE id = ?`, int64(got["transaction_id"].(float64))).
		Scan(&typ, &base, &multiplier, &awarded, &description, &reference, &timestamp)
	if err != nil {
		t.Fatal(err)
	}
	if typ != "PENALTY" || base != 20 || multiplier != 1.0 || awarded != -20 || description != "Misbehaved" || reference != nil {
		t.Fatalf("transaction = %v %d %v %d %q %v", typ, base, multiplier, awarded, description, reference)
	}
	if timestamp != "2026-12-19 12:00:00.000000" { // Python's DateTime layout, UTC
		t.Fatalf("timestamp = %q", timestamp)
	}
	// The person is told in the app, by push and in the live events
	var title, message, created string
	var read bool
	err = s.DB.Conn.QueryRow(`SELECT title, message, read, CAST(created_at AS TEXT) FROM notifications WHERE user_id = ? AND type = 'SYSTEM'`, kid).
		Scan(&title, &message, &read, &created)
	if err != nil || title != "Points Deducted" || message != "You lost 20 points. Reason: Misbehaved" || read || created != timestamp {
		t.Fatalf("notification = %q %q %v %q, %v", title, message, read, created, err)
	}
	select {
	case sent := <-push.sent:
		if sent != [3]any{kid, "Points Deducted", "You lost 20 points. Reason: Misbehaved"} {
			t.Fatalf("push = %v", sent)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no push")
	}
	if len(broker.messages) != 2 || broker.messages[0]["type"] != "user_penalized" || broker.messages[1]["type"] != "notification" {
		t.Fatalf("events = %v", broker.messages)
	}
	data := broker.messages[0]["data"].(map[string]any)
	if data["user_id"] != kid || data["points_deducted"] != int64(20) || data["remaining_points"] != int64(80) || data["reason"] != "Misbehaved" {
		t.Fatalf("event data = %v", data)
	}
}

func TestPenalizeNegativeBalance(t *testing.T) {
	// Points are clamped to 0; users cannot go negative
	s := apitest.New(t)
	kid := s.AddPerson("BrokeKid", "Child")
	exec(t, s, "UPDATE users SET current_points = 10, lifetime_points = 10 WHERE id = ?", kid)
	r := s.As(admin).Do("POST", fmt.Sprintf("/users/%d/penalize", kid), map[string]any{"points": 20, "reason": "Huge mistake"})
	wantStatus(t, r, 200)
	if r.JSON()["remaining_points"] != 0.0 || r.JSON()["points_deducted"] != 20.0 {
		t.Fatalf("answer = %s", r.Body)
	}
	if user := row(t, s, "BrokeKid"); user.CurrentPoints != 0 || user.LifetimePoints != 10 {
		t.Fatalf("user = %+v", user)
	}
}

func TestPenalizeRefusals(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("Kim", "Child")
	url := fmt.Sprintf("/users/%d/penalize", kid)
	// The domain error's own shape
	r := s.As(admin).Do("POST", "/users/99999/penalize", map[string]any{"points": 5, "reason": "x"})
	wantStatus(t, r, 404)
	if got := r.JSON(); got["success"] != false || got["type"] != "domain_error" || got["detail"] != "User not found" {
		t.Fatalf("answer = %s", r.Body)
	}
	wantError(t, s.As("Kim").Do("POST", url, map[string]any{"points": 5, "reason": "x"}), 403, "Not enough permissions")
	wantStatus(t, s.As(admin).Do("POST", url, map[string]any{"points": 0, "reason": "x"}), 422)
	wantStatus(t, s.As(admin).Do("POST", url, map[string]any{"points": 5, "reason": ""}), 422)
	wantStatus(t, s.As(admin).Do("POST", url, map[string]any{"points": 5}), 422)
	if n := count(t, s, "SELECT count(*) FROM transactions"); n != 0 {
		t.Fatalf("%d transactions after refusals", n)
	}
}
