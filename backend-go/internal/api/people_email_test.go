package api_test

// The e-mail addresses the family hub shares with the app (spec 2026-12-20, "Addresses").

import (
	"fmt"
	"testing"

	"github.com/frankandreas/family-hub/go/hub"
	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func wantEmail(t *testing.T, s *apitest.Server, name, want string) {
	t.Helper()
	got := row(t, s, name).Email
	switch {
	case want == "" && got != nil:
		t.Fatalf("%s's email = %q, want NULL", name, *got)
	case want != "" && (got == nil || *got != want):
		t.Fatalf("%s's email = %v, want %q", name, got, want)
	}
}

func wantFromHub(t *testing.T, s *apitest.Server, name string, want bool) {
	t.Helper()
	r := s.As(name).Get("/users/me")
	wantStatus(t, r, 200)
	if got, ok := r.JSON()["email_from_hub"].(bool); !ok || got != want {
		t.Fatalf("%s's email_from_hub = %v, want %v", name, r.JSON()["email_from_hub"], want)
	}
}

func TestHubAddressIsStored(t *testing.T) {
	s := apitest.New(t)
	s.Fake.ShareEmails(true)
	s.Fake.Add("Ben", "CHILD", fakehub.Email("Ben@Example.org"))
	syncPeople(t, s)
	wantEmail(t, s, "Ben", "Ben@Example.org")
	wantFromHub(t, s, "Ben", true)
	if !s.Auth.People.EmailFromHub(row(t, s, "Ben").ID) {
		t.Fatal("EmailFromHub = false")
	}
}

func TestHubSharesButHasNoAddress(t *testing.T) {
	s := apitest.New(t)
	s.Fake.ShareEmails(true)
	s.Fake.Add("Ben", "CHILD")
	syncPeople(t, s)
	wantEmail(t, s, "Ben", "")
	wantFromHub(t, s, "Ben", true)
}

func TestSharedNoAddressClearsTheTypedOne(t *testing.T) {
	s := apitest.New(t)
	s.Fake.Add("Ben", "CHILD")
	syncPeople(t, s)
	exec(t, s, "UPDATE users SET email = 'typed@example.org' WHERE nickname = 'Ben'")
	s.Fake.ShareEmails(true)
	syncPeople(t, s)
	wantEmail(t, s, "Ben", "")
}

func TestNotSharedKeepsOwnAddress(t *testing.T) {
	s := apitest.New(t)
	s.Fake.Add("Ben", "CHILD", fakehub.Email("hub@example.org"))
	syncPeople(t, s)
	exec(t, s, "UPDATE users SET email = 'typed@example.org' WHERE nickname = 'Ben'")
	syncPeople(t, s)
	wantEmail(t, s, "Ben", "typed@example.org")
	wantFromHub(t, s, "Ben", false)
}

func TestHubAddressTakesOverFromAnotherUser(t *testing.T) {
	s := apitest.New(t)
	s.Fake.Add("Anna", "CHILD")
	s.Fake.Add("Ben", "CHILD")
	syncPeople(t, s)
	exec(t, s, "UPDATE users SET email = 'ben@example.org' WHERE nickname = 'Anna'")
	s.Fake.ShareEmails(true)
	s.Fake.Edit("Ben", func(p *hub.Person) { p.Email = "ben@example.org" })
	syncPeople(t, s)
	wantEmail(t, s, "Anna", "")
	wantEmail(t, s, "Ben", "ben@example.org")
}

func TestSwappedHubAddresses(t *testing.T) {
	s := apitest.New(t)
	s.Fake.ShareEmails(true)
	s.Fake.Add("Anna", "CHILD", fakehub.Email("a@example.org"))
	s.Fake.Add("Ben", "CHILD", fakehub.Email("b@example.org"))
	syncPeople(t, s)
	s.Fake.Edit("Anna", func(p *hub.Person) { p.Email = "b@example.org" })
	s.Fake.Edit("Ben", func(p *hub.Person) { p.Email = "a@example.org" })
	syncPeople(t, s)
	wantEmail(t, s, "Anna", "b@example.org")
	wantEmail(t, s, "Ben", "a@example.org")
}

func TestNewPersonTakesAnAddressAnotherRowHas(t *testing.T) {
	s := apitest.New(t)
	s.Fake.Add("Anna", "CHILD")
	syncPeople(t, s)
	exec(t, s, "UPDATE users SET email = 'ben@example.org' WHERE nickname = 'Anna'")
	s.Fake.ShareEmails(true)
	s.Fake.Add("Ben", "CHILD", fakehub.Email("ben@example.org"))
	syncPeople(t, s)
	wantEmail(t, s, "Anna", "")
	wantEmail(t, s, "Ben", "ben@example.org")
}

func TestSharingSwitchedOffKeepsLastAddress(t *testing.T) {
	s := apitest.New(t)
	s.Fake.ShareEmails(true)
	s.Fake.Add("Ben", "CHILD", fakehub.Email("ben@example.org"))
	syncPeople(t, s)
	s.Fake.ShareEmails(false)
	syncPeople(t, s)
	wantEmail(t, s, "Ben", "ben@example.org")
	wantFromHub(t, s, "Ben", false)
	id := row(t, s, "Ben").ID
	wantStatus(t, s.As(admin).Do("PUT", fmt.Sprintf("/users/%d", id), map[string]any{"email": "new@example.org"}), 200)
	wantEmail(t, s, "Ben", "new@example.org")
}

func TestPutEmailIgnoredWhenFromHub(t *testing.T) {
	s := apitest.New(t)
	s.Fake.ShareEmails(true)
	s.Fake.Add("Ben", "CHILD", fakehub.Email("ben@example.org"))
	syncPeople(t, s)
	id := row(t, s, "Ben").ID
	r := s.As(admin).Do("PUT", fmt.Sprintf("/users/%d", id), map[string]any{"email": "other@example.org"})
	wantStatus(t, r, 200)
	if got := r.JSON()["email"]; got != "ben@example.org" {
		t.Fatalf("answer email = %v", got)
	}
	wantEmail(t, s, "Ben", "ben@example.org")
}

// One address given to two people (the hub forbids it, but one bad answer must not cost every login)
func TestDuplicateHubAddressDoesNotBreakRefresh(t *testing.T) {
	s := apitest.New(t)
	s.Fake.ShareEmails(true)
	s.Fake.Add("Anna", "CHILD", fakehub.Email("same@example.org"))
	s.Fake.Add("Ben", "CHILD", fakehub.Email("same@example.org"))
	syncPeople(t, s)
	wantStatus(t, s.As("Anna").Get("/users/me"), 200)
	wantStatus(t, s.As("Ben").Get("/users/me"), 200)
	var n int
	if err := s.DB.Conn.QueryRow("SELECT COUNT(*) FROM users WHERE email = 'same@example.org'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows with the address = %d, %v", n, err)
	}
	wantFromHub(t, s, "Anna", true)
	wantFromHub(t, s, "Ben", true)
}
