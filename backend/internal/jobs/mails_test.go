package jobs_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/jobs"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
)

// outbox is a mailer whose delivery is recorded, not sent.
type outbox struct {
	*mailer.Mailer
	mu   sync.Mutex
	mail []mailer.Mail
}

func newOutbox() *outbox {
	o := &outbox{Mailer: mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "chores@example.org"})}
	o.Deliver = func(m mailer.Mail) error {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.mail = append(o.mail, m)
		return nil
	}
	return o
}

func (o *outbox) sent(t *testing.T) []mailer.Mail {
	t.Helper()
	ctx, cancel := contextWithTimeout(5 * time.Second)
	defer cancel()
	if !o.Wait(ctx) {
		t.Fatal("the mails are not sent")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]mailer.Mail(nil), o.mail...)
}

// family: Ben (en) has a daily task pending; Anna (de) has nothing; both have addresses.
func family(t *testing.T, s *apitest.Server) (ben, anna int64) {
	t.Helper()
	ben, anna = s.InsertUser("Ben", "Child"), s.InsertUser("Anna", "Admin")
	s.Exec("UPDATE users SET email = 'ben@example.org', preferred_language = 'en' WHERE id = ?", ben)
	s.Exec("UPDATE users SET email = 'anna@example.org', preferred_language = 'de' WHERE id = ?", anna)
	s.InsertTask(apitest.Task{Name: "Dishes", RoleID: s.RoleID("Child"), DefaultDueTime: "18:00"})
	if err := (jobs.Deps{DB: s.DB, Clock: s.Clock}).DailyReset(t.Context()); err != nil {
		t.Fatal(err)
	}
	return ben, anna
}

func TestReminderMailsPeopleWithOpenDailyTasks(t *testing.T) {
	s := apitest.New(t)
	family(t, s)
	box := newOutbox()
	d := jobs.Deps{DB: s.DB, Clock: s.Clock, Push: &recorder{}, Mail: box.Mailer, AppURL: "https://chores.example.org"}
	if err := d.Reminder(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := box.sent(t)
	if len(got) != 1 || got[0].To[0] != "ben@example.org" || got[0].Subject != "Your Daily Chores Await!" ||
		!strings.Contains(got[0].Text, "Dishes") || !strings.Contains(got[0].Text, "https://chores.example.org") {
		t.Fatalf("mails = %+v", got)
	}
}

func TestReminderMailsWithoutPush(t *testing.T) {
	s := apitest.New(t)
	family(t, s)
	box := newOutbox()
	d := jobs.Deps{DB: s.DB, Clock: s.Clock, Mail: box.Mailer}
	if err := d.Reminder(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := box.sent(t); len(got) != 1 || got[0].To[0] != "ben@example.org" {
		t.Fatalf("mails = %+v", got)
	}
}

func TestReminderSkipsPeopleWithoutAddress(t *testing.T) {
	s := apitest.New(t)
	rec := &recorder{}
	ben, _ := family(t, s)
	quiet, gone, bare := s.InsertUser("Quiet", "Child"), s.InsertUser("Gone", "Child"), s.InsertUser("Bare", "Child")
	s.Exec("UPDATE users SET email = 'quiet@example.org', notifications_enabled = 0 WHERE id = ?", quiet)
	s.Exec("UPDATE users SET email = 'gone@example.org', is_active = 0 WHERE id = ?", gone)
	s.Exec("UPDATE users SET email = '' WHERE id = ?", bare)
	s.Exec(`INSERT INTO task_instances (task_id, user_id, due_time, status)
		SELECT task_id, ?, due_time, 'PENDING' FROM task_instances WHERE user_id = ?`, quiet, ben)
	s.Exec(`INSERT INTO task_instances (task_id, user_id, due_time, status)
		SELECT task_id, ?, due_time, 'PENDING' FROM task_instances WHERE user_id = ?`, gone, ben)
	s.Exec(`INSERT INTO task_instances (task_id, user_id, due_time, status)
		SELECT task_id, ?, due_time, 'PENDING' FROM task_instances WHERE user_id = ?`, bare, ben)
	box := newOutbox()
	d := jobs.Deps{DB: s.DB, Clock: s.Clock, Push: rec, Mail: box.Mailer}
	if err := d.Reminder(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := box.sent(t); len(got) != 1 || got[0].To[0] != "ben@example.org" {
		t.Fatalf("mails = %+v", got)
	}
	// bare has no address but is still pushed to; quiet and gone get neither
	ids := map[int64]bool{}
	for _, p := range rec.sent {
		ids[p.user] = true
	}
	if len(ids) != 2 || !ids[ben] || !ids[bare] {
		t.Fatalf("pushes = %v", rec.sent)
	}
}

func TestReminderMailsDoNotWaitForResend(t *testing.T) {
	s := apitest.New(t)
	family(t, s)
	rec := &recorder{}
	box := newOutbox()
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	box.Deliver = func(mailer.Mail) error { started <- struct{}{}; <-release; return nil }
	defer close(release)
	d := jobs.Deps{DB: s.DB, Clock: s.Clock, Push: rec, Mail: box.Mailer}
	done := make(chan error, 1)
	go func() { done <- d.Reminder(t.Context()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("the reminder waits for Resend")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("the mail was never handed to the delivery")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.sent) != 1 {
		t.Fatalf("pushes = %v", rec.sent)
	}
}

func TestReminderMailUsesTheFamilyLanguageWithoutAPreference(t *testing.T) {
	s := apitest.New(t)
	ben, _ := family(t, s)
	s.Exec("UPDATE users SET preferred_language = NULL WHERE id = ?", ben)
	s.Exec("INSERT INTO system_settings (key, value) VALUES ('default_language', 'en')")
	box := newOutbox()
	if err := (jobs.Deps{DB: s.DB, Clock: s.Clock, Mail: box.Mailer}).Reminder(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := box.sent(t); len(got) != 1 || got[0].Subject != "Your Daily Chores Await!" {
		t.Fatalf("mails = %+v", got)
	}
}

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}
