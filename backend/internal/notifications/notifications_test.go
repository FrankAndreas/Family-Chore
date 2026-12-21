package notifications_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
	"github.com/frankandreas/family-chore/backend-go/internal/notifications"
)

// admin makes the hub's parent a person of the app and returns the id.
func admin(t *testing.T, s *apitest.Server) int64 {
	t.Helper()
	if r := s.As(apitest.Admin).Get("/users/me"); r.Status != 200 {
		t.Fatalf("login: %d %s", r.Status, r.Body)
	}
	var id int64
	if err := s.DB.Conn.QueryRow("SELECT id FROM users WHERE nickname = ?", apitest.Admin).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCreateNotification(t *testing.T) {
	s := apitest.New(t)
	adminID := admin(t, s)
	var id int64
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		return notifications.Create(t.Context(), tx, adminID, "SYSTEM", "Test Notification", "This is a test.", nil, apitest.Today)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Conn.QueryRow("SELECT id FROM notifications WHERE user_id = ?", adminID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var read int
	var created string
	if err := s.DB.Conn.QueryRow("SELECT CAST(read AS INTEGER), CAST(created_at AS TEXT) FROM notifications WHERE id = ?", id).Scan(&read, &created); err != nil {
		t.Fatal(err)
	}
	if read != 0 || created != "2026-12-19 12:00:00.000000" {
		t.Fatalf("stored read = %d, created_at = %q", read, created)
	}
}

func TestNotifiableAdminsNeedNoEmail(t *testing.T) {
	s := apitest.New(t)
	adminID := admin(t, s)
	s.Exec("UPDATE users SET notifications_enabled = 1 WHERE id = ?", adminID)
	if n := s.Count("SELECT count(*) FROM users WHERE id = ? AND email IS NULL", adminID); n != 1 {
		t.Fatal("the admin has an e-mail")
	}
	admins, err := notifications.NotifiableAdmins(t.Context(), s.DB)
	if err != nil || len(admins) != 1 || admins[0].ID != adminID {
		t.Fatalf("admins = %v, %v", admins, err)
	}
}

func TestNotifiableAdminsSkipNotificationsOff(t *testing.T) {
	s := apitest.New(t)
	adminID := admin(t, s)
	s.Exec("UPDATE users SET notifications_enabled = 0 WHERE id = ?", adminID)
	admins, err := notifications.NotifiableAdmins(t.Context(), s.DB)
	if err != nil || len(admins) != 0 {
		t.Fatalf("admins = %v, %v", admins, err)
	}
}

// childWithPendingDailyTask is Python's helper: a child and a daily task for the Child role, with the day's instance.
func childWithPendingDailyTask(t *testing.T, s *apitest.Server, notificationsOn bool) int64 {
	t.Helper()
	kid := s.InsertUser("Kid", "Child")
	if !notificationsOn {
		s.Exec("UPDATE users SET notifications_enabled = 0 WHERE id = ?", kid)
	}
	task := s.InsertTask(apitest.Task{Name: "Beds", Description: "Make the bed", BasePoints: 5, RoleID: s.RoleID("Child"), DefaultDueTime: "23:59"})
	s.InsertInstance(task, kid, apitest.Today.Add(11*time.Hour+59*time.Minute), "PENDING")
	return kid
}

func TestPendingDailyUsersNeedNoEmail(t *testing.T) {
	s := apitest.New(t)
	kid := childWithPendingDailyTask(t, s, true)
	if n := s.Count("SELECT count(*) FROM users WHERE id = ? AND email IS NULL", kid); n != 1 {
		t.Fatal("the child has an e-mail")
	}
	users, err := notifications.PendingDailyUsers(t.Context(), s.DB, apitest.Today)
	if err != nil || len(users) != 1 || users[0].ID != kid {
		t.Fatalf("users = %v, %v", users, err)
	}
}

func TestPendingDailyUsersSkipNotificationsOff(t *testing.T) {
	s := apitest.New(t)
	childWithPendingDailyTask(t, s, false)
	users, err := notifications.PendingDailyUsers(t.Context(), s.DB, apitest.Today)
	if err != nil || len(users) != 0 {
		t.Fatalf("users = %v, %v", users, err)
	}
}

// Beyond Python's two tests: what "still pending today" means
func TestPendingDailyUsersAreThoseWithAPendingDailyTaskOfToday(t *testing.T) {
	s := apitest.New(t)
	daily := s.InsertTask(apitest.Task{Name: "Beds", DefaultDueTime: "23:59"})
	weekly := s.InsertTask(apitest.Task{Name: "Car", ScheduleType: "weekly", DefaultDueTime: "23:59"})
	today := apitest.Today
	pending := s.InsertUser("Pending", "Child")
	twice := s.InsertUser("Twice", "Child") // two pending tasks: listed once
	done := s.InsertUser("Done", "Child")
	weeklyOnly := s.InsertUser("WeeklyOnly", "Child")
	yesterday := s.InsertUser("Yesterday", "Child")
	removed := s.InsertUser("Removed", "Child")
	s.Exec("UPDATE users SET is_active = 0 WHERE id = ?", removed)
	s.InsertInstance(daily, pending, today, "PENDING")
	s.InsertInstance(daily, twice, today, "PENDING")
	s.InsertInstance(weekly, twice, today, "PENDING")
	s.InsertInstance(daily, done, today, "COMPLETED")
	s.InsertInstance(weekly, weeklyOnly, today, "PENDING")
	s.InsertInstance(daily, yesterday, today.Add(-24*time.Hour), "PENDING")
	s.InsertInstance(daily, removed, today, "PENDING")
	users, err := notifications.PendingDailyUsers(t.Context(), s.DB, today)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{pending, twice}
	if len(users) != 2 || users[0].ID != want[0] || users[1].ID != want[1] {
		t.Fatalf("users = %d, want %v", len(users), want)
	}
}

func TestMailStatus(t *testing.T) {
	for name, tc := range map[string]struct {
		settings config.Settings
		want     string
	}{
		"configured": {config.Settings{Testing: "True", ResendAPIKey: "k", MailFrom: "c@example.org"}, `{"configured":true}`},
		"not":        {config.Settings{Testing: "True"}, `{"configured":false}`},
	} {
		s := apitest.New(t, apitest.WithSettings(tc.settings))
		r := s.As(apitest.Admin).Get("/notifications/mail/status")
		if r.Status != 200 || !strings.Contains(strings.ReplaceAll(string(r.Body), " ", ""), tc.want) {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
}

func TestPendingDailyTaskNamesAreTheOpenDailyOnesByName(t *testing.T) {
	s := apitest.New(t)
	ben := s.InsertUser("Ben", "Child")
	role := s.RoleID("Child")
	for _, c := range []struct{ name, kind, status string }{
		{"Zebra", "daily", "PENDING"}, {"Dishes", "daily", "PENDING"}, {"Done", "daily", "COMPLETED"}, {"Weekly", "recurring", "PENDING"},
	} {
		task := s.InsertTask(apitest.Task{Name: c.name, ScheduleType: c.kind, RoleID: role, DefaultDueTime: "18:00"})
		s.InsertInstance(task, ben, apitest.Today, c.status)
	}
	got, err := notifications.PendingDailyTaskNames(t.Context(), s.DB, ben, apitest.Today)
	if err != nil || strings.Join(got, ",") != "Dishes,Zebra" {
		t.Fatalf("names = %v, %v", got, err)
	}
}

type mailbox struct {
	*mailer.Mailer
	mu   sync.Mutex
	mail []mailer.Mail
}

func newMailbox() *mailbox {
	b := &mailbox{Mailer: mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "chores@example.org"})}
	b.Deliver = func(m mailer.Mail) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.mail = append(b.mail, m)
		return nil
	}
	return b
}

func (b *mailbox) sent(t *testing.T) []mailer.Mail {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !b.Wait(ctx) {
		t.Fatal("the mails are not sent")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]mailer.Mail(nil), b.mail...)
}

func TestTestMailGoesToCaller(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	id := admin(t, s)
	s.Exec("UPDATE users SET email = 'anna@example.org', preferred_language = 'en' WHERE id = ?", id)
	r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
	if r.Status != 200 || r.JSON()["message"] != "Test mail sent" {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
	got := box.sent(t)
	if len(got) != 1 || got[0].To[0] != "anna@example.org" || got[0].Subject != "Test mail from Chores" {
		t.Fatalf("mails = %+v", got)
	}
}

func TestTestMailInGermanByDefault(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	id := admin(t, s)
	s.Exec("UPDATE users SET email = 'anna@example.org' WHERE id = ?", id)
	s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
	if got := box.sent(t); len(got) != 1 || got[0].Subject != "Testmail von Aufgaben" {
		t.Fatalf("mails = %+v", got)
	}
}

func TestTestMailNotConfigured(t *testing.T) {
	s := apitest.New(t)
	id := admin(t, s)
	s.Exec("UPDATE users SET email = 'anna@example.org' WHERE id = ?", id)
	r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
	if r.Status != 400 || r.Detail() != "Mails are not set up on this server" {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
}

func TestTestMailWithoutAddress(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	id := admin(t, s)
	for _, empty := range []string{"NULL", "''"} {
		s.Exec("UPDATE users SET email = "+empty+" WHERE id = ?", id)
		r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
		if r.Status != 400 || r.Detail() != "You have no e-mail address" {
			t.Fatalf("answer = %d %s", r.Status, r.Body)
		}
	}
	if got := box.sent(t); len(got) != 0 {
		t.Fatalf("mails = %+v", got)
	}
}

func TestTestMailNeedsALogin(t *testing.T) {
	s := apitest.New(t, apitest.WithMail(newMailbox().Mailer))
	if r := s.Do("POST", "/notifications/mail/test", nil); r.Status != 401 && r.Status != 403 {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
}

func TestTestMailRateLimited(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer),
		apitest.WithSettings(config.Settings{Testing: "False", DatabaseURL: "sqlite:///x.db", HubAppKey: "chores"}))
	id := admin(t, s)
	s.Exec("UPDATE users SET email = 'anna@example.org' WHERE id = ?", id)
	// The first 5 go out; the daily cap answers the rest of the 20 the limiter allows
	for i := 1; i <= 20; i++ {
		r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
		if want := map[bool]int{true: 200, false: 429}[i <= 5]; r.Status != want {
			t.Fatalf("mail %d: %d %s", i, r.Status, r.Body)
		}
	}
	r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
	if r.Status != 429 || r.JSON()["error"] != "Rate limit exceeded: 20 per 1 minute" {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
	if got := box.sent(t); len(got) != 5 {
		t.Fatalf("%d mails sent", len(got))
	}
}

func TestTestMailRefusedByResend(t *testing.T) {
	box := newMailbox()
	box.Deliver = func(mailer.Mail) error { return mailer.Status(422) }
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	id := admin(t, s)
	s.Exec("UPDATE users SET email = 'anna@example.org' WHERE id = ?", id)
	r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
	if r.Status != 502 || r.Detail() != "The mail service refused the test mail" {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
}

func TestTestMailNotReachable(t *testing.T) {
	box := newMailbox()
	box.Deliver = func(mailer.Mail) error { return errors.New("Post https://api.resend.com: dial anna@example.org key k") }
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	id := admin(t, s)
	s.Exec("UPDATE users SET email = 'anna@example.org' WHERE id = ?", id)
	r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
	if r.Status != 502 || r.Detail() != "The mail service could not be reached" {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
	if strings.Contains(string(r.Body), "anna@example.org") || strings.Contains(string(r.Body), "resend") {
		t.Fatalf("answer leaks: %s", r.Body)
	}
}

func TestTestMailDailyCap(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	id := admin(t, s)
	s.Exec("UPDATE users SET email = 'anna@example.org' WHERE id = ?", id)
	for i := 1; i <= 5; i++ {
		if r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil); r.Status != 200 {
			t.Fatalf("mail %d: %d %s", i, r.Status, r.Body)
		}
	}
	r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil)
	if r.Status != 429 || r.Detail() != "Too many test mails today" {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
	if got := box.sent(t); len(got) != 5 {
		t.Fatalf("%d mails sent", len(got))
	}
	// The next day the person may send again
	s.Clock.Set(apitest.Today.AddDate(0, 0, 1))
	if r := s.As(apitest.Admin).Do("POST", "/notifications/mail/test", nil); r.Status != 200 {
		t.Fatalf("next day: %d %s", r.Status, r.Body)
	}
}
