package api_test

// The roles' routes (tests/unit/test_router_users.py: the Python client is logged in as the admin)

import (
	"fmt"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func TestGetRoles(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Get("/roles/")
	wantStatus(t, resp, 200)
	if roles := resp.List(); len(roles) < 4 { // Admin, Contributor, Teenager, Child
		t.Fatalf("roles = %s", resp.Body)
	}
	if got := resp.Header.Get("Cache-Control"); got != "private, max-age=60" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestCreateRoleApi(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	resp := a.Do("POST", "/roles/", map[string]any{"name": "NewRole", "multiplier_value": 2.0})
	wantStatus(t, resp, 200)
	if resp.JSON()["name"] != "NewRole" {
		t.Fatalf("role = %s", resp.Body)
	}

	// Duplicate
	wantStatus(t, a.Do("POST", "/roles/", map[string]any{"name": "NewRole", "multiplier_value": 2.0}), 400)
}

func TestUpdateRoleApi(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	// Create role
	resp := a.Do("POST", "/roles/", map[string]any{"name": "UpdateRole", "multiplier_value": 1.0})
	roleID := int64(resp.JSON()["id"].(float64))

	// Update
	resp = a.Do("PUT", fmt.Sprintf("/roles/%d", roleID), map[string]any{"multiplier_value": 3.0})
	wantStatus(t, resp, 200)
	if resp.JSON()["multiplier_value"] != 3.0 {
		t.Fatalf("role = %s", resp.Body)
	}

	// Invalid multiplier
	wantStatus(t, a.Do("PUT", fmt.Sprintf("/roles/%d", roleID), map[string]any{"multiplier_value": -1.0}), 400)
}

func TestDeleteRoleApi(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	// Create empty role
	resp := a.Do("POST", "/roles/", map[string]any{"name": "EmptyRole", "multiplier_value": 1.0})
	roleID := resp.JSON()["id"]

	// Delete
	wantStatus(t, a.Do("DELETE", fmt.Sprintf("/roles/%v", roleID), nil), 200)

	// Verify gone
	for _, r := range a.Get("/roles/").List() {
		if r["id"] == roleID {
			t.Fatalf("role %v is still there", roleID)
		}
	}
}

func TestDeleteRoleWithUsersReassign(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	// Role 1, Role 2
	r1 := a.Do("POST", "/roles/", map[string]any{"name": "Role1", "multiplier_value": 1.0}).JSON()
	r2 := a.Do("POST", "/roles/", map[string]any{"name": "Role2", "multiplier_value": 1.0}).JSON()

	// User in Role 1
	s.AddPerson("R1User", "Child")
	exec(t, s, "UPDATE users SET role_id = ? WHERE nickname = 'R1User'", int64(r1["id"].(float64)))

	// Delete Role 1 without params -> Fail
	wantStatus(t, a.Do("DELETE", fmt.Sprintf("/roles/%v", r1["id"]), nil), 400)

	// Delete Role 1 with reassign -> Success
	resp := a.Do("DELETE", fmt.Sprintf("/roles/%v?reassign_to_role_id=%v", r1["id"], r2["id"]), nil)
	wantStatus(t, resp, 200)
	if want := "Role deleted successfully. 1 users reassigned, 0 tasks updated."; resp.JSON()["message"] != want {
		t.Fatalf("message = %v, want %q", resp.JSON()["message"], want)
	}

	// Verify User is now in Role 2
	if got := row(t, s, "R1User").roleID; float64(got) != r2["id"].(float64) {
		t.Fatalf("role_id = %d, want %v", got, r2["id"])
	}
}

// The refusals of the role routes that Python's tests leave out

func TestRoleRoutesAnswerAsPythonDoes(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	wantError(t, a.Do("POST", "/roles/", map[string]any{"name": "Child", "multiplier_value": 2.0}), 400, "Role with this name already exists")
	wantError(t, a.Do("POST", "/roles/", map[string]any{"name": "Tiny", "multiplier_value": 0.05}), 400, "Multiplier must be >= 0.1")
	wantError(t, a.Do("PUT", "/roles/9999", map[string]any{"multiplier_value": 2.0}), 404, "Role not found")
	wantError(t, a.Do("DELETE", "/roles/9999", nil), 404, "Role not found")
	child := roleID(t, s, "Child")
	s.AddPerson("Lena", "Child")
	wantError(t, a.Do("DELETE", fmt.Sprintf("/roles/%d", child), nil), 400,
		"Cannot delete role: 1 users are assigned. Provide reassign_to_role_id.")
	wantError(t, a.Do("DELETE", fmt.Sprintf("/roles/%d?reassign_to_role_id=9999", child), nil), 400,
		"Target role for reassignment not found")
}

func TestRoleUsersCountsThePeopleOfARole(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Lena", "Child")
	s.AddPerson("Max", "Teenager")
	resp := s.As(admin).Get(fmt.Sprintf("/roles/%d/users", roleID(t, s, "Child")))
	wantStatus(t, resp, 200)
	got := resp.JSON()
	users := got["users"].([]any)
	if got["count"] != 1.0 || len(users) != 1 || users[0].(map[string]any)["nickname"] != "Lena" {
		t.Fatalf("role users = %s", resp.Body)
	}
	// A role nobody has, or that doesn't exist: no one, not an error (and a list, not null)
	empty := s.As(admin).Get("/roles/9999/users")
	wantStatus(t, empty, 200)
	if got := empty.JSON(); got["count"] != 0.0 || len(got["users"].([]any)) != 0 {
		t.Fatalf("role users = %s", empty.Body)
	}
}

func TestOnlyAnAdminChangesRoles(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Kim", "Child")
	kim := s.As("Kim")
	wantStatus(t, kim.Get("/roles/"), 200)
	wantError(t, kim.Do("POST", "/roles/", map[string]any{"name": "X", "multiplier_value": 1.0}), 403, "Not enough permissions")
	wantError(t, kim.Do("PUT", "/roles/1", map[string]any{"multiplier_value": 1.0}), 403, "Not enough permissions")
	wantError(t, kim.Do("DELETE", "/roles/1", nil), 403, "Not enough permissions")
}
