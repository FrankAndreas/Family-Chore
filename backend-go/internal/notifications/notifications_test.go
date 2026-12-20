package notifications_test

import (
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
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
