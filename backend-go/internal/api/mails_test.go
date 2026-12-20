package api_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
)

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

// approvalFamily: child Ben with a photo task awaiting completion; admins Anna (de, address), Carl (no address).
func approvalFamily(t *testing.T, s *apitest.Server) (instance int64) {
	t.Helper()
	ben := s.AddPerson("Ben", "Child")
	anna, carl := s.AddPerson("Anna", "Admin"), s.AddPerson("Carl", "Admin")
	s.Exec("UPDATE users SET email = 'ben@example.org', preferred_language = 'en' WHERE id = ?", ben)
	s.Exec("UPDATE users SET email = 'anna@example.org', preferred_language = 'de' WHERE id = ?", anna)
	s.Exec("UPDATE users SET email = NULL WHERE id = ?", carl)
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 20, DefaultDueTime: "18:00", RequiresPhoto: true})
	instance = s.InsertInstance(task, ben, apitest.Today, "PENDING")
	s.Exec("UPDATE task_instances SET completion_photo_url = '/uploads/fake.webp' WHERE id = ?", instance)
	return instance
}

func TestApprovalMailOnlyToNotifiableAdminsWithAddress(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	instance := approvalFamily(t, s)
	wantStatus(t, s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	got := box.sent(t)
	if len(got) != 1 || got[0].To[0] != "anna@example.org" || got[0].Subject != "Genehmigung nötig: Dishes" {
		t.Fatalf("mails = %+v", got)
	}
}

func TestApprovalMailNotForACompletionWithoutReview(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	instance := approvalFamily(t, s)
	s.Exec("UPDATE tasks SET requires_photo_verification = 0")
	s.Exec("UPDATE task_instances SET completion_photo_url = NULL")
	wantStatus(t, s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	if got := box.sent(t); len(got) != 0 {
		t.Fatalf("mails = %+v", got)
	}
}

func TestApprovalMailAfterCommit(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	instance := approvalFamily(t, s)
	// The completion fails at COMMIT, after the admins' mails were collected: a deferred foreign key that the
	// review notification's insert breaks
	s.Exec(`CREATE TABLE nowhere (id INTEGER PRIMARY KEY)`)
	s.Exec(`CREATE TABLE commit_guard (ref INTEGER REFERENCES nowhere(id) DEFERRABLE INITIALLY DEFERRED)`)
	s.Exec(`CREATE TRIGGER guard AFTER INSERT ON notifications BEGIN INSERT INTO commit_guard VALUES (999); END`)
	if r := s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil); r.Status == 200 {
		t.Fatalf("the completion went through: %s", r.Body)
	}
	if got := box.sent(t); len(got) != 0 {
		t.Fatalf("mails = %+v", got)
	}
}

func TestApprovalMailNotForAdminWithNotificationsOff(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	instance := approvalFamily(t, s)
	dora := s.AddPerson("Dora", "Admin")
	s.Exec("UPDATE users SET email = 'dora@example.org', notifications_enabled = 0 WHERE id = ?", dora)
	wantStatus(t, s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	got := box.sent(t)
	if len(got) != 1 || got[0].To[0] != "anna@example.org" {
		t.Fatalf("mails = %+v", got)
	}
}

func TestApprovalMailInTheAdminsLanguage(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	instance := approvalFamily(t, s)
	s.Exec("UPDATE users SET preferred_language = 'en' WHERE nickname = 'Anna'")
	wantStatus(t, s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	got := box.sent(t)
	if len(got) != 1 || got[0].Subject != "Approval Required: Dishes" {
		t.Fatalf("mails = %+v", got)
	}
}

func TestApprovalMailHasTheLinkWhenTheAppURLIsSet(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer), apitest.WithSettings(config.Settings{
		Testing: "True", DatabaseURL: "sqlite:///x.db", HubAppKey: "chores", AppPublicURL: "https://chores.example.org"}))
	instance := approvalFamily(t, s)
	wantStatus(t, s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	got := box.sent(t)
	if len(got) != 1 || !strings.Contains(got[0].Text, "https://chores.example.org") ||
		!strings.Contains(got[0].HTML, `href="https://chores.example.org`) {
		t.Fatalf("mails = %+v", got)
	}
}

func TestApprovalMailWithoutTheLinkWhenNoAppURL(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	instance := approvalFamily(t, s)
	wantStatus(t, s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	if got := box.sent(t); len(got) != 1 || strings.Contains(got[0].Text, "http") {
		t.Fatalf("mails = %+v", got)
	}
}

// A failed read for the mail never fails the completion
func TestApprovalMailReadFailureDoesNotFailTheCompletion(t *testing.T) {
	box := newMailbox()
	s := apitest.New(t, apitest.WithMail(box.Mailer))
	instance := approvalFamily(t, s)
	// the family language cannot be read
	s.Exec(`ALTER TABLE system_settings RENAME TO system_settings_gone`)
	wantStatus(t, s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	if got := box.sent(t); len(got) != 0 {
		t.Fatalf("mails = %+v", got)
	}
}

// Mails of tests go nowhere unless the test says so
func TestNoLiveMailerWithoutWithMail(t *testing.T) {
	s := apitest.New(t, apitest.WithSettings(config.Settings{
		Testing: "True", DatabaseURL: "sqlite:///x.db", HubAppKey: "chores", ResendAPIKey: "k", MailFrom: "c@example.org"}))
	if s.Mail == nil || s.Mail.Deliver == nil {
		t.Fatal("no guard mailer")
	}
}
