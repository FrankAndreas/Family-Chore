package api_test

// What a parent changes about a person here, and deleting the data of someone the family hub removed. Name, login and
// parent/child come from the hub (spec 2026-10-30). Ported from tests/unit/test_users_edit_delete.py.

import (
	"fmt"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func TestUpdateEmailAndGameRole(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("NormalUser", "Contributor")
	res := s.As(admin).Do("PUT", fmt.Sprintf("/users/%d", kid), map[string]any{
		"email": "kid@example.ch", "role_id": roleID(t, s, "Teenager"),
	})
	wantStatus(t, res, 200)
	got := res.JSON()
	if got["email"] != "kid@example.ch" || got["role"].(map[string]any)["name"] != "Teenager" {
		t.Fatalf("user = %s", res.Body)
	}
}

func TestNameComesFromTheHub(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("NormalUser", "Contributor")
	res := s.As(admin).Do("PUT", fmt.Sprintf("/users/%d", kid), map[string]any{"nickname": "UpdatedNick"})
	wantError(t, res, 400, "name_from_hub")
}

func TestDeleteOnlyPeopleRemovedInTheHub(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("NormalUser", "Contributor")
	a := s.As(admin)
	wantError(t, a.Do("DELETE", fmt.Sprintf("/users/%d", kid), nil), 409, "still_in_hub")
	exec(t, s, "UPDATE users SET is_active = 0 WHERE id = ?", kid)
	res := a.Do("DELETE", fmt.Sprintf("/users/%d", kid), nil)
	wantStatus(t, res, 200)
	if res.JSON()["success"] != true {
		t.Fatalf("answer = %s", res.Body)
	}
	if n := count(t, s, "SELECT count(*) FROM users WHERE id = ?", kid); n != 0 {
		t.Fatalf("the person is still there")
	}
}

func TestDeleteUnknownPerson(t *testing.T) {
	s := apitest.New(t)
	wantStatus(t, s.As(admin).Do("DELETE", "/users/99999", nil), 404)
}

// What the Python tests don't reach: who may change what, and what a deletion takes with it

func TestAChildChangesOnlyTheirOwnProfile(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	max := s.AddPerson("Max", "Child")
	k := s.As("Kim")
	wantStatus(t, k.Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"notifications_enabled": false}), 200)
	if got := row(t, s, "Kim").NotifyEnabled; got == nil || *got {
		t.Fatalf("notifications_enabled = %v", got)
	}
	wantError(t, k.Do("PUT", fmt.Sprintf("/users/%d", max), map[string]any{"email": "m@example.ch"}), 403, "Not authorized")
	// A child can't give themselves a role
	wantError(t, k.Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"role_id": roleID(t, s, "Teenager")}), 403,
		"Only Admins can change roles")
	wantError(t, s.As(admin).Do("PUT", "/users/99999", map[string]any{"email": "x@example.ch"}), 404, "User not found")
	wantError(t, s.As(admin).Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"role_id": 9999}), 404, "Role not found")
}

func TestAnEmailWithAnUmlautDomainIsAccepted(t *testing.T) {
	// email-validator takes a domain in Unicode letters and keeps it (lower case), as Python does
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	res := s.As(admin).Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"email": "anna@Müller.de"})
	wantStatus(t, res, 200)
	if res.JSON()["email"] != "anna@müller.de" {
		t.Fatalf("email = %v", res.JSON()["email"])
	}
}

func TestAnEmailIsKeptAsPydanticKeepsIt(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	a := s.As(admin)
	res := a.Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"email": "Kim@Example.CH"})
	wantStatus(t, res, 200)
	if res.JSON()["email"] != "Kim@example.ch" {
		t.Fatalf("email = %v", res.JSON()["email"])
	}
	// null clears the address; leaving the key out keeps it
	wantStatus(t, a.Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"notifications_enabled": true}), 200)
	if row(t, s, "Kim").Email == nil {
		t.Fatal("the email was cleared by a body without it")
	}
	res = a.Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"email": nil})
	wantStatus(t, res, 200)
	if res.JSON()["email"] != nil || row(t, s, "Kim").Email != nil {
		t.Fatalf("email = %v", res.JSON()["email"])
	}
	wantStatus(t, a.Do("PUT", fmt.Sprintf("/users/%d", kim), map[string]any{"email": "not an address"}), 422)
}

func TestDeletingAPersonTakesTheirHistoryWithIt(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("Kim", "Child")
	other := s.AddPerson("Max", "Child")
	exec(t, s, `INSERT INTO tasks (id, name, description, base_points, schedule_type, default_due_time)
		VALUES (1, 'Dishes', 'Wash up', 10, 'daily', '18:00')`)
	exec(t, s, `INSERT INTO task_instances (id, task_id, user_id, due_time, status)
		VALUES (7, 1, ?, '2026-12-19 18:00:00.000000', 'COMPLETED'), (8, 1, ?, '2026-12-19 18:00:00.000000', 'PENDING')`, kid, other)
	exec(t, s, `INSERT INTO transactions (user_id, type, base_points_value, multiplier_used, awarded_points,
		reference_instance_id, timestamp) VALUES (?, 'EARN', 10, 1.0, 10, 7, '2026-12-19 18:00:00.000000'),
		(?, 'EARN', 10, 1.0, 10, 8, '2026-12-19 18:00:00.000000')`, kid, other)
	exec(t, s, `INSERT INTO notifications (user_id, type, title, message, created_at)
		VALUES (?, 'SYSTEM', 't', 'm', '2026-12-19 18:00:00.000000')`, kid)
	exec(t, s, `INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, created_at)
		VALUES (?, 'https://push.example/1', 'k', 'a', '2026-12-19 18:00:00.000000')`, kid)
	exec(t, s, "UPDATE users SET is_active = 0 WHERE id = ?", kid)
	wantStatus(t, s.As(admin).Do("DELETE", fmt.Sprintf("/users/%d", kid), nil), 200)
	for _, table := range []string{"task_instances", "transactions", "notifications", "push_subscriptions"} {
		if n := count(t, s, "SELECT count(*) FROM "+table+" WHERE user_id = ?", kid); n != 0 {
			t.Errorf("%s still has %d rows of the deleted person", table, n)
		}
	}
	// What belongs to others stays
	if n := count(t, s, "SELECT count(*) FROM transactions WHERE user_id = ?", other); n != 1 {
		t.Errorf("the other person has %d transactions, want 1", n)
	}
	if n := count(t, s, "SELECT count(*) FROM task_instances WHERE user_id = ?", other); n != 1 {
		t.Errorf("the other person has %d task instances, want 1", n)
	}
}
