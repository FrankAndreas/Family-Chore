package db_test

// What tests/unit/test_crud_user.py checks of the user and role functions, on the queries that took their place.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/startup"
)

// seeded is the seeded_db fixture: a database with the default roles.
func seeded(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := startup.SeedRoles(t.Context(), d, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return d
}

// addPerson is tests/people.py's add_person(): a row with a name and a role.
func addPerson(t *testing.T, d *db.DB, nickname string, roleID int64) int64 {
	t.Helper()
	res, err := d.Conn.Exec(`INSERT INTO users (nickname, role_id, current_points, lifetime_points, current_streak,
		notifications_enabled, is_active) VALUES (?, ?, 0, 0, 0, 1, 1)`, nickname, roleID)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestUpdateUserLanguageNoneClearsPreference(t *testing.T) {
	// Passing None should store NULL, not an empty string
	d := seeded(t)
	ctx := context.Background()
	child, err := d.Q.GetRoleByName(ctx, "Child")
	if err != nil {
		t.Fatal(err)
	}
	id := addPerson(t, d, "LangKid", child.ID)

	// Set a language first
	if err := d.Q.SetUserLanguage(ctx, q.SetUserLanguageParams{PreferredLanguage: sql.NullString{String: "de", Valid: true}, ID: id}); err != nil {
		t.Fatal(err)
	}
	if user, _ := d.Q.GetUser(ctx, id); user.PreferredLanguage != (sql.NullString{String: "de", Valid: true}) {
		t.Fatalf("preferred_language = %v", user.PreferredLanguage)
	}

	// Clear it
	if err := d.Q.SetUserLanguage(ctx, q.SetUserLanguageParams{ID: id}); err != nil {
		t.Fatal(err)
	}
	if user, _ := d.Q.GetUser(ctx, id); user.PreferredLanguage.Valid {
		t.Fatalf("preferred_language = %v, want NULL", user.PreferredLanguage)
	}
}

func TestGetUserByNickname(t *testing.T) {
	d := seeded(t)
	ctx := context.Background()
	// Create user
	role, _ := d.Q.GetRoleByName(ctx, "Admin")
	addPerson(t, d, "Admin", role.ID)

	// Get by nickname
	user, err := d.Q.GetUserByNickname(ctx, "Admin")
	if err != nil || user.ID == 0 {
		t.Fatalf("user = %+v, %v", user, err)
	}

	// Non-existent
	if _, err := d.Q.GetUserByNickname(ctx, "Ghost"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("err = %v, want no rows", err)
	}
}

func TestGetUsersPagination(t *testing.T) {
	d := seeded(t)
	ctx := context.Background()
	roles, _ := d.Q.ListRoles(ctx, q.ListRolesParams{Limit: 1})
	for i := range 5 {
		addPerson(t, d, fmt.Sprintf("U%d", i), roles[0].ID)
	}

	users, err := d.Q.ListActiveUsers(ctx, q.ListActiveUsersParams{Limit: 2})
	if err != nil || len(users) != 2 {
		t.Fatalf("users = %d, %v", len(users), err)
	}

	skipped, err := d.Q.ListActiveUsers(ctx, q.ListActiveUsersParams{Limit: 2, Offset: 2})
	if err != nil || len(skipped) != 2 || skipped[0].User.Nickname != "U2" {
		t.Fatalf("skipped = %+v, %v", skipped, err)
	}
}

func TestRoleCrud(t *testing.T) {
	d := seeded(t)
	ctx := context.Background()
	// Get roles
	roles, err := d.Q.ListRoles(ctx, q.ListRolesParams{Limit: 100})
	if err != nil || len(roles) != 4 {
		t.Fatalf("roles = %d, %v", len(roles), err)
	}

	// Get specific role
	role, err := d.Q.GetRole(ctx, roles[0].ID)
	if err != nil || role.Name != roles[0].Name {
		t.Fatalf("role = %+v, %v", role, err)
	}

	// Update multiplier
	updated, err := d.Q.UpdateRoleMultiplier(ctx, q.UpdateRoleMultiplierParams{MultiplierValue: 2.5, ID: role.ID})
	if err != nil || updated.MultiplierValue != 2.5 {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	if again, _ := d.Q.GetRole(ctx, role.ID); again.MultiplierValue != 2.5 {
		t.Fatalf("multiplier = %v", again.MultiplierValue)
	}

	// Invalid role update
	if _, err := d.Q.UpdateRoleMultiplier(ctx, q.UpdateRoleMultiplierParams{MultiplierValue: 1.0, ID: 9999}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("err = %v, want no rows", err)
	}
}
