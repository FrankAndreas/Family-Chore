// Package startup is what the backend does after the database is open and before it serves, in Python's order
// (backend/main.py's lifespan): seed the roles, the daily reset if not done today, the time zone of the scheduler.
package startup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"
	_ "time/tzdata" // the family's time zone, also where the system has none

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// DefaultTimezone is the scheduler's zone until a parent sets another (system setting default_timezone).
const DefaultTimezone = "Europe/Berlin"

const timezoneKey = "default_timezone"

// Roles are the roles every database has, in Python's order (seed_data.py).
var Roles = []q.CreateRoleParams{
	{Name: "Admin", MultiplierValue: 1.0},
	{Name: "Contributor", MultiplierValue: 1.0},
	{Name: "Teenager", MultiplierValue: 1.2},
	{Name: "Child", MultiplierValue: 1.5},
}

// DailyReset generates the day's task instances if that was not done on the family's day in loc, and returns how many
// it made. nil skips the step.
type DailyReset func(ctx context.Context, loc *time.Location) (int, error)

// Run does the steps and returns the family's time zone, which the scheduler and the app's clock run in (the daily
// reset needs it too, so it is read first). A step that breaks is logged and the start goes
// on, as Python's does; but a default_timezone that is no time zone stops the start (Python's scheduler crashed on it).
func Run(ctx context.Context, d *db.DB, reset DailyReset, log *slog.Logger) (*time.Location, error) {
	if log == nil {
		log = slog.Default()
	}
	if err := SeedRoles(ctx, d, log); err != nil {
		log.Error("Failed to seed data", "error", err)
	}

	name, err := Timezone(ctx, d, log)
	if err != nil {
		return nil, err
	}
	loc, err := ParseZone(name)
	if err != nil {
		return nil, fmt.Errorf("the system setting %s is %q: %w", timezoneKey, name, err)
	}
	log.Info("Configuring scheduler with timezone", "timezone", name)

	// Smart daily reset: only generate if not already done today
	if reset != nil {
		if count, err := reset(ctx, loc); err != nil {
			log.Error("Failed to generate daily instances on startup", "error", err)
		} else if count > 0 {
			log.Info("Startup: Generated task instances for today", "count", count)
		} else {
			log.Info("Startup: Daily reset already performed today, skipping")
		}
	}
	return loc, nil
}

// ParseZone is the time zone of an IANA name; "" and "Local" are no names here (Go would take them for UTC and the
// server's zone, Python's scheduler refused them).
func ParseZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, errors.New("unknown time zone")
	}
	return time.LoadLocation(name)
}

// SeedRoles creates the roles that are missing, in one transaction; none exist twice. People are not seeded: they
// come from the family hub, parents as Admin.
func SeedRoles(ctx context.Context, d *db.DB, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	return d.Tx(ctx, func(tx *db.Queries) error {
		for _, role := range Roles {
			_, err := tx.GetRoleByName(ctx, role.Name)
			switch {
			case err == nil:
				log.Info("Role already exists", "role", role.Name)
			case errors.Is(err, sql.ErrNoRows):
				log.Info("Creating role", "role", role.Name)
				if err := tx.CreateRole(ctx, role); err != nil {
					return err
				}
			default:
				return err
			}
		}
		return nil
	})
}

// Timezone is the system setting default_timezone, created with Europe/Berlin when missing. A database that can't be
// read or written falls back to Europe/Berlin, logged.
func Timezone(ctx context.Context, d *db.DB, log *slog.Logger) (string, error) {
	if log == nil {
		log = slog.Default()
	}
	zone := DefaultTimezone
	setting, err := d.Q.GetSystemSetting(ctx, timezoneKey)
	switch {
	case err == nil:
		return setting.Value, nil
	case errors.Is(err, sql.ErrNoRows):
		err = d.Tx(ctx, func(tx *db.Queries) error {
			return tx.CreateSystemSetting(ctx, q.CreateSystemSettingParams{
				Key: timezoneKey, Value: zone, Description: sql.NullString{String: "System-wide timezone for scheduler", Valid: true},
			})
		})
	}
	if err != nil {
		log.Error("Failed to fetch timezone setting", "error", err)
	}
	return zone, nil
}
