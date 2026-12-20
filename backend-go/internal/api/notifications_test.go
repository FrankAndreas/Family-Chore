package api_test

// test_notifications.py's API tests and the routes around them: who sees which notifications, the push subscriptions
// and the VAPID key the Settings page asks for.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
)

// addNotification is Python's notifications.create_notification: a row, created a second after the last.
func addNotification(t *testing.T, s *apitest.Server, user int64, typ, title string) int64 {
	t.Helper()
	res, err := s.DB.Conn.Exec(`INSERT INTO notifications (user_id, type, title, message, read, created_at)
		VALUES (?, ?, ?, 'Message', 0, ?)`, user, typ, title, fmt.Sprintf("2026-12-19 12:00:%02d.000000", s.Count("SELECT count(*) FROM notifications")))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestGetNotificationsApi(t *testing.T) {
	s := apitest.New(t)
	me := adminID(t, s)
	addNotification(t, s, me, "SYSTEM", "Test API")
	response := s.As(admin).Get(fmt.Sprintf("/notifications/%d", me))
	wantStatus(t, response, 200)
	data := response.List()
	if len(data) < 1 || data[0]["title"] != "Test API" {
		t.Fatalf("notifications = %s", response.Body)
	}
	n := data[0]
	if n["user_id"] != float64(me) || n["type"] != "SYSTEM" || n["message"] != "Message" || n["read"] != false ||
		n["data"] != nil || n["created_at"] != "2026-12-19T12:00:00" {
		t.Fatalf("notification = %v", n)
	}
}

func TestMarkReadApi(t *testing.T) {
	s := apitest.New(t)
	me := adminID(t, s)
	id := addNotification(t, s, me, "SYSTEM", "Read Me")
	// the user_id in the query is not looked at: the login says whose it is
	response := s.As(admin).Do("POST", fmt.Sprintf("/notifications/%d/read?user_id=%d", id, me), nil)
	wantStatus(t, response, 200)
	if response.JSON()["read"] != true { // Python's test: == 1
		t.Fatalf("answer = %s", response.Body)
	}
	if n := s.Count("SELECT CAST(read AS INTEGER) FROM notifications WHERE id = ?", id); n != 1 {
		t.Fatalf("stored read = %d", n)
	}
}

func TestMarkAllReadApi(t *testing.T) {
	s := apitest.New(t)
	me := adminID(t, s)
	addNotification(t, s, me, "SYS", "1")
	addNotification(t, s, me, "SYS", "2")
	response := s.As(admin).Do("POST", fmt.Sprintf("/notifications/read-all?user_id=%d", me), nil)
	wantStatus(t, response, 200)
	if strings.TrimSpace(string(response.Body)) != "true" {
		t.Fatalf("answer = %s", response.Body)
	}
	unread := s.As(admin).Get(fmt.Sprintf("/notifications/%d?unread_only=true", me))
	if got := unread.List(); len(got) != 0 {
		t.Fatalf("%d unread", len(got))
	}
}

func TestNotificationsAreNewestFirstAndPaged(t *testing.T) {
	s := apitest.New(t)
	me := adminID(t, s)
	for _, title := range []string{"first", "second", "third"} {
		addNotification(t, s, me, "SYSTEM", title)
	}
	titles := func(path string) []string {
		return titlesOf(s.As(admin).Get(path).List())
	}
	if got := fmt.Sprint(titles(fmt.Sprintf("/notifications/%d", me))); got != "[third second first]" {
		t.Fatalf("titles = %s", got)
	}
	if got := fmt.Sprint(titles(fmt.Sprintf("/notifications/%d?skip=1&limit=1", me))); got != "[second]" {
		t.Fatalf("page = %s", got)
	}
	s.Exec("UPDATE notifications SET read = 1 WHERE title = 'second'")
	if got := fmt.Sprint(titles(fmt.Sprintf("/notifications/%d?unread_only=true", me))); got != "[third first]" {
		t.Fatalf("unread = %s", got)
	}
}

func titlesOf(items []map[string]any) []string {
	out := []string{}
	for _, item := range items {
		out = append(out, item["title"].(string))
	}
	return out
}

func TestNotificationsOfSomeoneElseNeedAnAdmin(t *testing.T) {
	s := apitest.New(t)
	kim, lea := s.AddPerson("Kim", "Child"), s.AddPerson("Lea", "Child")
	addNotification(t, s, kim, "SYSTEM", "For Kim")
	wantError(t, s.As("Lea").Get(fmt.Sprintf("/notifications/%d", kim)), 403, "Not authorized")
	if got := s.As("Kim").Get(fmt.Sprintf("/notifications/%d", kim)).List(); len(got) != 1 {
		t.Fatalf("Kim sees %d", len(got))
	}
	if got := s.As(admin).Get(fmt.Sprintf("/notifications/%d", kim)).List(); len(got) != 1 {
		t.Fatalf("the admin sees %d", len(got))
	}
	// Lea's own list is empty, not Kim's
	if got := s.As("Lea").Get(fmt.Sprintf("/notifications/%d", lea)).List(); len(got) != 0 {
		t.Fatalf("Lea sees %d", len(got))
	}
}

func TestMarkingSomeoneElsesNotificationReadIs404(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	s.AddPerson("Lea", "Child")
	id := addNotification(t, s, kim, "SYSTEM", "For Kim")
	wantError(t, s.As("Lea").Do("POST", fmt.Sprintf("/notifications/%d/read", id), nil), 404, "Notification not found")
	wantError(t, s.As(admin).Do("POST", "/notifications/9999/read", nil), 404, "Notification not found")
	if n := s.Count("SELECT CAST(read AS INTEGER) FROM notifications WHERE id = ?", id); n != 0 {
		t.Fatal("the notification was marked read by someone else")
	}
}

func TestMarkAllReadMarksOnlyMine(t *testing.T) {
	s := apitest.New(t)
	kim, lea := s.AddPerson("Kim", "Child"), s.AddPerson("Lea", "Child")
	addNotification(t, s, kim, "SYSTEM", "a")
	addNotification(t, s, lea, "SYSTEM", "b")
	wantStatus(t, s.As("Kim").Do("POST", "/notifications/read-all", nil), 200)
	if n := s.Count("SELECT count(*) FROM notifications WHERE read = 0"); n != 1 {
		t.Fatalf("%d unread left, want Lea's one", n)
	}
}

func subscription(endpoint string) map[string]any {
	return map[string]any{"endpoint": endpoint, "p256dh": "BKey", "auth": "secret"}
}

func TestPushSubscribeAndUnsubscribe(t *testing.T) {
	s := apitest.New(t)
	kim, lea := s.AddPerson("Kim", "Child"), s.AddPerson("Lea", "Child")
	r := s.As("Kim").Do("POST", "/notifications/push/subscribe", subscription("https://push.example/a"))
	wantStatus(t, r, 200)
	got := r.JSON()
	if got["user_id"] != float64(kim) || got["endpoint"] != "https://push.example/a" || got["p256dh"] != "BKey" ||
		got["auth"] != "secret" || got["created_at"] != "2026-12-19T12:00:00" || got["id"] == nil {
		t.Fatalf("subscription = %s", r.Body)
	}
	// the same device again: the same row
	again := s.As("Kim").Do("POST", "/notifications/push/subscribe", subscription("https://push.example/a")).JSON()
	if again["id"] != got["id"] || s.Count("SELECT count(*) FROM push_subscriptions") != 1 {
		t.Fatalf("again = %v", again)
	}
	// the phone is now Lea's: the subscription moves to her
	moved := s.As("Lea").Do("POST", "/notifications/push/subscribe", subscription("https://push.example/a")).JSON()
	if moved["id"] != got["id"] || moved["user_id"] != float64(lea) || s.Count("SELECT count(*) FROM push_subscriptions WHERE user_id = ?", lea) != 1 {
		t.Fatalf("moved = %v", moved)
	}
	// Kim can't remove Lea's device
	wantError(t, s.As("Kim").Do("DELETE", "/notifications/push/unsubscribe", map[string]any{"endpoint": "https://push.example/a"}), 404, "Subscription not found")
	r = s.As("Lea").Do("DELETE", "/notifications/push/unsubscribe", map[string]any{"endpoint": "https://push.example/a"})
	wantStatus(t, r, 200)
	if r.JSON()["success"] != true || s.Count("SELECT count(*) FROM push_subscriptions") != 0 {
		t.Fatalf("answer = %s", r.Body)
	}
	wantError(t, s.As("Lea").Do("DELETE", "/notifications/push/unsubscribe", map[string]any{"endpoint": "https://push.example/a"}), 404, "Subscription not found")
}

func TestPushSubscribeNeedsEveryField(t *testing.T) {
	s := apitest.New(t)
	r := s.As(admin).Do("POST", "/notifications/push/subscribe", map[string]any{"endpoint": "https://push.example/a"})
	wantStatus(t, r, 422)
	wantStatus(t, s.As(admin).Do("DELETE", "/notifications/push/unsubscribe", map[string]any{}), 422)
}

type fakePush struct{ on bool }

func (f fakePush) Enabled() bool                                           { return f.on }
func (f fakePush) SendToUser(context.Context, int64, string, string) error { return nil }

func vapidKey(t *testing.T, s *apitest.Server) any {
	t.Helper()
	r := s.As(admin).Get("/notifications/push/vapid-public-key")
	wantStatus(t, r, 200)
	got := r.JSON()
	if len(got) != 1 {
		t.Fatalf("answer = %s", r.Body)
	}
	return got["public_key"]
}

func TestVapidKeyIsAnsweredWhenPushIsOn(t *testing.T) {
	s := apitest.New(t, apitest.WithSettings(config.Settings{Testing: "True", VapidPublicKey: "BPublic"}), apitest.WithPush(fakePush{on: true}))
	if got := vapidKey(t, s); got != "BPublic" {
		t.Fatalf("public_key = %v", got)
	}
}

func TestVapidKeyEmptyWithoutKeys(t *testing.T) {
	// Not set at all, and push is off
	s := apitest.New(t)
	if got := vapidKey(t, s); got != "" {
		t.Fatalf("public_key = %v, want an empty string", got)
	}
	// Only the public key is set: no private key, no push, so no key either
	svc, err := push.New(nil, push.Config{Public: "BPublic"})
	if err == nil || svc.Enabled() {
		t.Fatalf("New = %v, %v", svc.Enabled(), err)
	}
	s = apitest.New(t, apitest.WithSettings(config.Settings{Testing: "True", VapidPublicKey: "BPublic"}), apitest.WithPush(svc))
	if got := vapidKey(t, s); got != "" {
		t.Fatalf("public_key = %v, want an empty string", got)
	}
}

// Review Focus 5: a NAS .env from Python's days, VAPID_PRIVATE_KEY is the path of the PEM file Python generated
func TestVapidKeyEmptyForPEMPath(t *testing.T) {
	svc, err := push.New(nil, push.Config{Private: "/app/backend/private_key.pem", Public: "BNvQ9CkU4uB-3PdLm2e4nQ"})
	if err == nil || svc == nil || svc.Enabled() {
		t.Fatalf("New = %v, %v", svc, err)
	}
	s := apitest.New(t, apitest.WithSettings(config.Settings{
		Testing: "True", VapidPrivateKey: "/app/backend/private_key.pem", VapidPublicKey: "BNvQ9CkU4uB-3PdLm2e4nQ",
	}), apitest.WithPush(svc))
	if got := vapidKey(t, s); got != "" {
		t.Fatalf("public_key = %v, want an empty string", got)
	}
}
