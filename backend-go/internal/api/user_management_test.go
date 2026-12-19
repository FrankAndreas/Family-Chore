package api_test

// Game roles of the family (tests/features/user_management.feature; the family itself comes from the family hub, spec
// 2026-10-30): one test per scenario. Background: the system is initialized with default roles.

import (
	"fmt"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

// background: the default roles (Admin 1.0, Contributor 1.0, Teenager 1.2, Child 1.5)
func background(t *testing.T) *apitest.Server {
	t.Helper()
	s := apitest.New(t)
	for name, multiplier := range map[string]float64{"Admin": 1.0, "Contributor": 1.0, "Teenager": 1.2, "Child": 1.5} {
		var got float64
		if err := s.DB.Conn.QueryRow("SELECT multiplier_value FROM roles WHERE name = ?", name).Scan(&got); err != nil || got != multiplier {
			t.Fatalf("role %s: multiplier %v, %v; want %v", name, got, err, multiplier)
		}
	}
	return s
}

// familyMember: someone the family hub lists for the app, with a game role picked here; as the API shows the person.
func familyMember(t *testing.T, s *apitest.Server, nickname, role string) map[string]any {
	t.Helper()
	s.AddPerson(nickname, role)
	for _, user := range s.As(admin).Get("/users/").List() {
		if user["nickname"] == nickname {
			return user
		}
	}
	t.Fatalf("%s is not listed", nickname)
	return nil
}

func userHasRole(t *testing.T, s *apitest.Server, user map[string]any, role string) {
	t.Helper()
	var name string
	if err := s.DB.Conn.QueryRow("SELECT name FROM roles WHERE id = ?", int64(user["role_id"].(float64))).Scan(&name); err != nil || name != role {
		t.Fatalf("the user has role %q (%v), want %q", name, err, role)
	}
}

func userHasMultiplier(t *testing.T, s *apitest.Server, user map[string]any, multiplier float64) {
	t.Helper()
	var got float64
	if err := s.DB.Conn.QueryRow("SELECT multiplier_value FROM roles WHERE id = ?", int64(user["role_id"].(float64))).Scan(&got); err != nil || got != multiplier {
		t.Fatalf("the user's multiplier is %v (%v), want %v", got, err, multiplier)
	}
}

func TestAChildStartsWithTheirRoleAndItsMultiplier(t *testing.T) {
	s := background(t)
	user := familyMember(t, s, "Alice", "Child")
	userHasRole(t, s, user, "Child")
	userHasMultiplier(t, s, user, 1.5)
}

func TestAParentGivesAChildAnotherGameRole(t *testing.T) {
	s := background(t)
	user := familyMember(t, s, "David", "Child")
	res := s.As(admin).Do("PUT", fmt.Sprintf("/users/%v", user["id"]), map[string]any{"role_id": roleID(t, s, "Teenager")})
	wantStatus(t, res, 200)
	user = res.JSON()
	userHasRole(t, s, user, "Teenager")
	userHasMultiplier(t, s, user, 1.2)
}

func TestTheAdminRoleComesFromTheFamilyHub(t *testing.T) {
	s := background(t)
	user := familyMember(t, s, "Bob", "Child")
	res := s.As(admin).Do("PUT", fmt.Sprintf("/users/%v", user["id"]), map[string]any{"role_id": roleID(t, s, "Admin")})
	wantError(t, res, 400, "admin_from_hub")
}
