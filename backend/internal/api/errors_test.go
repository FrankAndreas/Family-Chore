package api_test

// The shapes of what FastAPI answered: an unknown path, a wrong method, a body that doesn't fit, a missing slash.

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func TestAnUnknownPathIsNotFound(t *testing.T) {
	s := apitest.New(t)
	r := s.Do("GET", "/no/such/path", nil)
	wantError(t, r, 404, "Not Found")
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	// Under a route's folder, too (Go's mux would take the folder for the route)
	wantError(t, s.Do("GET", "/users/me/more", nil), 404, "Not Found")
	wantError(t, s.Do("GET", "/roles/1/2/3", nil), 404, "Not Found")
}

func TestTheWrongMethodIsNotAllowed(t *testing.T) {
	s := apitest.New(t)
	r := s.Do("PATCH", "/roles/", nil)
	wantError(t, r, 405, "Method Not Allowed")
	if r.Header.Get("Allow") == "" {
		t.Fatal("no Allow header")
	}
	wantError(t, s.Do("POST", "/", nil), 405, "Method Not Allowed")
	wantError(t, s.Do("GET", "/users/5", nil), 405, "Method Not Allowed")
}

func TestASlashMissingOrTooMuchIsRedirected(t *testing.T) {
	s := apitest.New(t)
	r := s.Do("GET", "/users?skip=1", nil)
	wantStatus(t, r, 307)
	if got := r.Header.Get("Location"); got != "http://example.com/users/?skip=1" {
		t.Fatalf("Location = %q", got)
	}
	r = s.Do("GET", "/users/me/", nil)
	wantStatus(t, r, 307)
	if got := r.Header.Get("Location"); got != "http://example.com/users/me" {
		t.Fatalf("Location = %q", got)
	}
}

func TestABodyThatDoesntFitIs422(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	r := a.Do("PUT", "/roles/1", map[string]any{})
	wantStatus(t, r, 422)
	detail := r.JSON()["detail"].([]any)
	if len(detail) != 1 {
		t.Fatalf("detail = %v", detail)
	}
	item := detail[0].(map[string]any)
	if item["type"] != "missing" || !reflect.DeepEqual(item["loc"], []any{"body", "multiplier_value"}) {
		t.Fatalf("item = %v", item)
	}
	// Not JSON at all, no body, a wrong type, a wrong path parameter
	req := httptest.NewRequest("PUT", "/roles/1", nil)
	req.Header.Set("Authorization", bearer(admin)["Authorization"])
	wantStatus(t, s.Serve(req), 422)
	wantStatus(t, a.Do("PUT", "/roles/1", map[string]any{"multiplier_value": "high"}), 422)
	wantStatus(t, a.Do("PUT", "/roles/abc", map[string]any{"multiplier_value": 1.0}), 422)
	wantStatus(t, a.Get("/users/?skip=abc"), 422)
}

func TestTheLoginComesBeforeTheValidation(t *testing.T) {
	// FastAPI solves the login dependency first: a request without one is 401 whatever its body
	s := apitest.New(t)
	wantError(t, s.Do("PUT", "/roles/1", map[string]any{}), 401, "not_logged_in")
	wantError(t, s.Do("PUT", "/roles/abc", nil, bearer("Nobody")), 401, "not_logged_in")
}

func TestUnknownKeysOfABodyAreIgnored(t *testing.T) {
	// pydantic ignores keys a model doesn't have
	s := apitest.New(t)
	r := s.As(admin).Do("POST", "/roles/", map[string]any{"name": "Extra", "multiplier_value": 1.0, "colour": "red"})
	wantStatus(t, r, 200)
}

func TestNoLoginAnswersWithTheWwwAuthenticateHeader(t *testing.T) {
	s := apitest.New(t)
	r := s.Do("GET", "/users/me", nil)
	if got := r.Header.Get("WWW-Authenticate"); got != "Bearer" {
		t.Fatalf("WWW-Authenticate = %q", got)
	}
}

var paramRe = regexp.MustCompile(`\{[^}]+\}`)

func TestEveryRouteButTheHubLinkIsBehindTheLogin(t *testing.T) {
	// A route that a later task registers without the login fails here, whatever it does: nothing is listed by hand
	s := apitest.New(t)
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	s.Do("GET", "/openapi.json", nil).Decode(&doc)
	checked := 0
	for path, operations := range doc.Paths {
		if path == "/" || path == "/hub" || path == "/openapi.json" || path == "/wall" { // /wall: by its key, TestWallNeedsTheKeyAtHome
			continue
		}
		for method := range operations {
			m := map[string]string{"get": "GET", "put": "PUT", "post": "POST", "delete": "DELETE", "patch": "PATCH"}[method]
			if m == "" {
				continue
			}
			url := path
			url = paramRe.ReplaceAllString(url, "1")
			checked++
			if r := s.Do(m, url, nil); r.Status != http.StatusUnauthorized || r.Detail() != "not_logged_in" {
				t.Errorf("%s %s without a login: %d %s, want 401 not_logged_in", m, path, r.Status, r.Body)
			}
			if m != "GET" {
				if r := s.Do(m, url, nil, apitest.Cookie(admin, false)); r.Status != http.StatusForbidden || r.Detail() != "csrf" {
					t.Errorf("%s %s with the cookie and no header: %d %s, want 403 csrf", m, path, r.Status, r.Body)
				}
			}
		}
	}
	if checked < 12 {
		t.Fatalf("only %d operations found in the document", checked)
	}
}
