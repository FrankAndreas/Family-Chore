package startup_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/startup"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func open(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func roleNames(t *testing.T, d *db.DB) []string {
	t.Helper()
	rows, err := d.Conn.Query("SELECT name FROM roles ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	return names
}

func count(t *testing.T, d *db.DB, table string) int {
	t.Helper()
	var n int
	if err := d.Conn.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeedCreatesTheRolesAndNoPeople(t *testing.T) {
	// People come from the family hub (spec 2026-10-30): no default Admin with a PIN any more
	d := open(t)
	if err := startup.SeedRoles(context.Background(), d, quiet); err != nil {
		t.Fatal(err)
	}
	names := roleNames(t, d)
	for _, want := range []string{"Admin", "Contributor", "Teenager", "Child"} {
		if !slices.Contains(names, want) {
			t.Errorf("role %s missing from %v", want, names)
		}
	}
	if n := count(t, d, "users"); n != 0 {
		t.Errorf("%d users seeded, want none", n)
	}
	// Python's multipliers
	var m float64
	if err := d.Conn.QueryRow("SELECT multiplier_value FROM roles WHERE name = 'Child'").Scan(&m); err != nil || m != 1.5 {
		t.Errorf("Child multiplier = %v, %v", m, err)
	}
}

func TestSeedIsIdempotent(t *testing.T) {
	d := open(t)
	for range 2 {
		if err := startup.SeedRoles(context.Background(), d, quiet); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := d.Conn.QueryRow("SELECT count(*) FROM roles WHERE name = 'Admin'").Scan(&n); err != nil || n != 1 {
		t.Errorf("Admin exists %d times, %v", n, err)
	}
	if n := count(t, d, "roles"); n != 4 {
		t.Errorf("%d roles, want 4", n)
	}
}

func TestStartRunsTheStepsInOrder(t *testing.T) {
	d := open(t)
	var rolesAtReset int
	var zoneAtReset *time.Location
	loc, err := startup.Run(context.Background(), d, func(ctx context.Context, zone *time.Location) (int, error) {
		rolesAtReset = count(t, d, "roles")
		zoneAtReset = zone
		return 3, nil
	}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if rolesAtReset != 4 {
		t.Errorf("the daily reset ran with %d roles seeded, want 4 (seed comes first)", rolesAtReset)
	}
	if loc.String() != "Europe/Berlin" || zoneAtReset != loc {
		t.Errorf("zone = %v, at the reset %v; want Europe/Berlin for both", loc, zoneAtReset)
	}
	// The default is stored for the settings page, with Python's description
	var value, desc string
	if err := d.Conn.QueryRow(`SELECT value, description FROM system_settings WHERE "key" = 'default_timezone'`).
		Scan(&value, &desc); err != nil || value != "Europe/Berlin" || desc != "System-wide timezone for scheduler" {
		t.Errorf("setting = %q, %q, %v", value, desc, err)
	}
}

func TestStartKeepsAStoredTimezone(t *testing.T) {
	d := open(t)
	if _, err := d.Conn.Exec(`INSERT INTO system_settings ("key", value) VALUES ('default_timezone', 'America/New_York')`); err != nil {
		t.Fatal(err)
	}
	loc, err := startup.Run(context.Background(), d, nil, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if loc.String() != "America/New_York" {
		t.Errorf("zone = %v", loc)
	}
	if n := count(t, d, "system_settings"); n != 1 {
		t.Errorf("%d settings, want the stored one only", n)
	}
}

func TestStartRefusesABrokenTimezone(t *testing.T) {
	for _, bad := range []string{"Mars/Olympus", "", "Local"} {
		t.Run(bad, func(t *testing.T) {
			d := open(t)
			if _, err := d.Conn.Exec(`INSERT INTO system_settings ("key", value) VALUES ('default_timezone', ?)`, bad); err != nil {
				t.Fatal(err)
			}
			if _, err := startup.Run(context.Background(), d, nil, quiet); err == nil {
				t.Fatal("started with a broken default_timezone")
			}
		})
	}
}

func TestStartGoesOnWhenTheDailyResetFails(t *testing.T) {
	d := open(t)
	loc, err := startup.Run(context.Background(), d, func(context.Context, *time.Location) (int, error) {
		return 0, errors.New("boom")
	}, quiet)
	if err != nil || loc == nil {
		t.Fatalf("Run = %v, %v; a failing reset must only be logged", loc, err)
	}
}

func TestStartGoesOnWhenTheDatabaseFailsToSeed(t *testing.T) {
	d := open(t)
	// A broken roles table: Python logged the error and went on to the next steps
	if _, err := d.Conn.Exec("ALTER TABLE roles RENAME TO roles_gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := startup.Run(context.Background(), d, nil, quiet); err != nil {
		t.Fatalf("Run: %v", err)
	}
	var v string
	if err := d.Conn.QueryRow(`SELECT value FROM system_settings WHERE "key" = 'default_timezone'`).Scan(&v); errors.Is(err, sql.ErrNoRows) {
		t.Error("the steps after the seed did not run")
	}
}
