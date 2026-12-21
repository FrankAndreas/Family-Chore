package api_test

// Fix round 1 of Task 2: what Python answered for a failure inside, a key in another letter case, and an address
// email-validator refuses (checked in the project's venv with pydantic's EmailStr).

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func TestAnUnexpectedErrorIsStarlettesPlainText(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	max := s.AddPerson("Max", "Child")
	a := s.As(admin)
	wantStatus(t, a.Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"email": "same@example.ch"}), 200)
	// The UNIQUE e-mail column refuses a second owner: an error nobody planned for
	r := a.Do("PUT", fmt.Sprintf("/users/%d", max), map[string]any{"email": "same@example.ch"})
	wantStatus(t, r, 500)
	if got := r.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if string(r.Body) != "Internal Server Error" {
		t.Fatalf("body = %q", r.Body)
	}
}

func TestAKeyInAnotherLetterCaseIsAnUnknownKey(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	a := s.As(admin)
	url := fmt.Sprintf("/users/%d", kim)
	// Python answers a body with only unknown keys as it answers an empty one: 200, nothing changed
	for _, body := range []map[string]any{
		{"Role_Id": roleID(t, s, "Teenager")}, {"EMAIL": "x@example.ch"}, {"Notifications_Enabled": false}, {"Nickname": "Other"},
	} {
		wantStatus(t, a.Do("PUT", url, body), 200)
	}
	if got := row(t, s, "Kim"); got.RoleName != "Child" || got.Email != nil || got.NotifyEnabled == nil || !*got.NotifyEnabled {
		t.Fatalf("Kim = %+v", got)
	}
	// Python also ignores them for a required key: it is missing
	wantStatus(t, a.Do("PUT", "/roles/1", map[string]any{"MULTIPLIER_VALUE": 2.0}), 422)
	wantStatus(t, a.Do("POST", "/roles/", map[string]any{"NAME": "Late", "multiplier_value": 1.0}), 422)
}

func TestEmailsAsEmailValidatorHasThem(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	a := s.As(admin)
	url := fmt.Sprintf("/users/%d", kim)
	for _, bad := range []string{
		"kim@localhost", "kim@family.local", "kim@x.test", "kim@sub.localhost", "kim@host.invalid", "kim@x.onion",
		"kim@1.0.0.127.in-addr.arpa", "kim@@x.ch", "", "kim", "kim@exa_mple.com", "kim@1.2.3.4", "kim@[1.2.3.4]", "kim@-x.com", "kim@x-.com", "kim@x.123", "kim@x..com", `"kim k"@example.ch`,
	} {
		r := a.Do("PUT", url, map[string]any{"email": bad})
		wantStatus(t, r, 422)
		if row(t, s, "Kim").Email != nil {
			t.Fatalf("%q was stored", bad)
		}
	}
	for in, want := range map[string]string{
		"Kim@Example.COM": "Kim@example.com", "kim@b.example": "kim@b.example", "Kim <kim@example.ch>": "kim@example.ch",
	} {
		r := a.Do("PUT", url, map[string]any{"email": in})
		wantStatus(t, r, 200)
		if got := r.JSON()["email"]; got != want {
			t.Fatalf("%q kept as %v, want %q", in, got, want)
		}
	}
}

func TestAnAcceptHeaderStillGetsJSON(t *testing.T) {
	// The plain-text format of the 500 must not be picked for a request that accepts anything (axios sends
	// "application/json, text/plain, */*")
	s := apitest.New(t)
	for _, accept := range []string{"*/*", "application/json, text/plain, */*", "text/plain, */*"} {
		r := s.Do("GET", "/users/me", nil, bearer(admin), apitest.Headers{"Accept": accept})
		wantStatus(t, r, 200)
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Accept %q: Content-Type = %q", accept, got)
		}
	}
}

func TestAKeyInAnotherCaseIsIgnoredWithoutAContentType(t *testing.T) {
	// Huma decodes a body without a Content-Type as JSON, and so did FastAPI
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	req := httptest.NewRequest("PUT", fmt.Sprintf("/users/%d", kim),
		strings.NewReader(fmt.Sprintf(`{"Role_Id": %d, "EMAIL": "x@example.ch"}`, roleID(t, s, "Teenager"))))
	req.Header.Set("Authorization", bearer(admin)["Authorization"])
	wantStatus(t, s.Serve(req), 200)
	if got := row(t, s, "Kim"); got.RoleName != "Child" || got.Email != nil {
		t.Fatalf("Kim = %+v", got)
	}
}
