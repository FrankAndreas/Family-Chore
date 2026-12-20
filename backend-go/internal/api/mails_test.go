package api_test

import (
	"context"
	"fmt"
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
	// the transaction fails at its last write
	s.Exec(`CREATE TRIGGER fail_status AFTER UPDATE OF status ON task_instances BEGIN SELECT RAISE(ABORT, 'no'); END`)
	if r := s.As("Ben").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil); r.Status == 200 {
		t.Fatalf("the completion went through: %s", r.Body)
	}
	if got := box.sent(t); len(got) != 0 {
		t.Fatalf("mails = %+v", got)
	}
}
