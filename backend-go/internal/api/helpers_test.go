package api_test

import (
	"net/http"
	"testing"

	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

const admin = apitest.Admin

func bearer(name string) apitest.Headers { return apitest.Bearer(fakehub.Token(name)) }

func wantStatus(t *testing.T, r *apitest.Response, status int) {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status = %d, want %d: %s", r.Status, status, r.Body)
	}
}

// wantError checks an error answer: its status and its detail.
func wantError(t *testing.T, r *apitest.Response, status int, detail string) {
	t.Helper()
	wantStatus(t, r, status)
	if got := r.Detail(); got != detail {
		t.Fatalf("detail = %v, want %q", got, detail)
	}
}

// exec runs a statement on the test's database (what a Python test did through its session).
func exec(t *testing.T, s *apitest.Server, query string, args ...any) {
	t.Helper()
	if _, err := s.DB.Conn.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func roleID(t *testing.T, s *apitest.Server, name string) int64 {
	t.Helper()
	var id int64
	if err := s.DB.Conn.QueryRow("SELECT id FROM roles WHERE name = ?", name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// person is a row of users, as the Python tests read it.
type person struct {
	ID             int64
	HubID          *int64
	Nickname       string
	RoleName       string
	CurrentPoints  int64
	IsActive       bool
	Theme, Color   *string
	PreferredLang  *string
	NotifyEnabled  *bool
	Email          *string
	roleID         int64
	LifetimePoints int64
}

func row(t *testing.T, s *apitest.Server, nickname string) person {
	t.Helper()
	var p person
	err := s.DB.Conn.QueryRow(`SELECT users.id, hub_id, nickname, roles.name, role_id, current_points, lifetime_points,
		is_active, theme, color, preferred_language, notifications_enabled, email
		FROM users JOIN roles ON roles.id = users.role_id WHERE nickname = ?`, nickname).Scan(
		&p.ID, &p.HubID, &p.Nickname, &p.RoleName, &p.roleID, &p.CurrentPoints, &p.LifetimePoints, &p.IsActive,
		&p.Theme, &p.Color, &p.PreferredLang, &p.NotifyEnabled, &p.Email)
	if err != nil {
		t.Fatalf("row %q: %v", nickname, err)
	}
	return p
}

func count(t *testing.T, s *apitest.Server, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.DB.Conn.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func nicknames(items []map[string]any) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item["nickname"].(string))
	}
	return out
}

var _ = http.StatusOK
