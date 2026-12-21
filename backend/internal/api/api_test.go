package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/api"
	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
)

func TestReadRoot(t *testing.T) {
	s := apitest.New(t)
	r := s.Do(http.MethodGet, "/", nil)
	if r.Status != http.StatusOK {
		t.Fatalf("status = %d", r.Status)
	}
	if got := r.JSON(); len(got) != 1 || got["message"] != "Welcome to ChoreSpec API" {
		t.Errorf("body = %s", r.Body)
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestRootIsOnlyTheRoot(t *testing.T) {
	// Go's mux takes "GET /" for every path without a route of its own
	s := apitest.New(t)
	if r := s.Do(http.MethodGet, "/no/such/path", nil); r.Status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", r.Status)
	}
}

func TestApitestLogsInAsAHubPerson(t *testing.T) {
	// The test server has a fake hub with the parent Admin; the hub client the handler uses is wired to it
	s := apitest.New(t)
	s.Fake.Add("Mia", "CHILD")
	if s.Fake == nil || s.As("Mia").Headers()["Authorization"] == "" {
		t.Fatal("no login for Mia")
	}
	if r := s.As("Mia").Get("/"); r.Status != http.StatusOK {
		t.Errorf("status = %d", r.Status)
	}
}

func TestSeededRolesAreThere(t *testing.T) {
	s := apitest.New(t)
	var n int
	if err := s.DB.Conn.QueryRow("SELECT count(*) FROM roles").Scan(&n); err != nil || n != 4 {
		t.Errorf("roles = %d, %v", n, err)
	}
}

func TestClockIsFixed(t *testing.T) {
	s := apitest.New(t)
	if !s.Clock.Now().Equal(apitest.Today) {
		t.Errorf("clock = %v, want %v", s.Clock.Now(), apitest.Today)
	}
}

func TestOpenAPIDocumentHasTheRoot(t *testing.T) {
	doc, err := api.Document()
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Paths map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(doc, &parsed); err != nil {
		t.Fatal(err)
	}
	if _, ok := parsed.Paths["/"]; !ok {
		t.Errorf("paths = %v", parsed.Paths)
	}
}

func corsRequest(s *apitest.Server, method, origin string, headers map[string]string) *apitest.Response {
	req := httptest.NewRequest(method, "/", nil)
	req.Header.Set("Origin", origin)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return s.Serve(req)
}

func withOrigins(origins string) apitest.Option {
	return apitest.WithSettings(config.Settings{CORSOrigins: origins})
}

func TestCorsDefaultOriginsAreTheDevServers(t *testing.T) {
	s := apitest.New(t, withOrigins(""))
	r := corsRequest(s, http.MethodGet, "http://localhost:5173", nil)
	if got := r.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Errorf("Allow-Origin = %q", got)
	}
	if got := r.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("Allow-Credentials = %q", got)
	}
	r = corsRequest(s, http.MethodGet, "https://evil.example", nil)
	if r.Status != http.StatusOK || r.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("a stranger's origin got %d with Allow-Origin %q", r.Status, r.Header.Get("Access-Control-Allow-Origin"))
	}
}

func TestCorsOriginsFromTheSetting(t *testing.T) {
	s := apitest.New(t, withOrigins("https://chores.home.test, https://other.home.test"))
	for origin, want := range map[string]string{
		"https://chores.home.test": "https://chores.home.test",
		"https://other.home.test":  "https://other.home.test",
		"http://localhost:5173":    "", // the defaults are replaced, not added to
	} {
		if got := corsRequest(s, http.MethodGet, origin, nil).Header.Get("Access-Control-Allow-Origin"); got != want {
			t.Errorf("origin %s: Allow-Origin = %q, want %q", origin, got, want)
		}
	}
}

func TestCorsPreflight(t *testing.T) {
	s := apitest.New(t, withOrigins("https://chores.home.test"))
	r := corsRequest(s, http.MethodOptions, "https://chores.home.test", map[string]string{
		"Access-Control-Request-Method":  "PATCH",
		"Access-Control-Request-Headers": "content-type,x-csrf",
	})
	if r.Status != http.StatusOK || string(r.Body) != "OK" {
		t.Fatalf("preflight = %d %q", r.Status, r.Body)
	}
	for name, want := range map[string]string{
		"Access-Control-Allow-Origin":      "https://chores.home.test",
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Allow-Headers":     "content-type,x-csrf",
		"Access-Control-Allow-Methods":     "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT",
		"Access-Control-Max-Age":           "600",
	} {
		if got := r.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	r = corsRequest(s, http.MethodOptions, "https://evil.example", map[string]string{"Access-Control-Request-Method": "GET"})
	if r.Status != http.StatusBadRequest || string(r.Body) != "Disallowed CORS origin" {
		t.Errorf("preflight of a stranger = %d %q", r.Status, r.Body)
	}
	if r.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("a stranger's preflight names an origin")
	}
}

func TestNoOriginNoCorsHeaders(t *testing.T) {
	s := apitest.New(t, withOrigins("https://chores.home.test"))
	r := s.Do(http.MethodGet, "/", nil)
	if r.Header.Get("Access-Control-Allow-Origin") != "" || r.Header.Get("Vary") != "" && strings.Contains(r.Header.Get("Vary"), "Origin") {
		t.Errorf("headers = %v", r.Header)
	}
}
