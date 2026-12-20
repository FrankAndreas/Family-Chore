// Package settings reads and writes the system settings (Python's crud.get_system_setting and set_system_setting).
package settings

import (
	"context"
	"database/sql"
	"errors"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// Get is the setting with the key; false when there is none.
func Get(ctx context.Context, tx *db.Queries, key string) (q.SystemSetting, bool, error) {
	setting, err := tx.GetSystemSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return q.SystemSetting{}, false, nil
	}
	return setting, err == nil, err
}

// Set creates the setting (with the description, nil for none) or changes its value; a description that is given and
// not empty replaces the old one, as Python's `if description:`. Two callers creating the same key at once both
// succeed: the second changes the row the first made.
func Set(ctx context.Context, tx *db.Queries, key, value string, description *string) (q.SystemSetting, error) {
	_, found, err := Get(ctx, tx, key)
	if err != nil {
		return q.SystemSetting{}, err
	}
	if !found {
		created, err := tx.InsertSystemSettingIfMissing(ctx, q.InsertSystemSettingIfMissingParams{
			Key: key, Value: value, Description: sql.NullString{String: deref(description), Valid: description != nil},
		})
		if err != nil {
			return q.SystemSetting{}, err
		}
		if created == 1 {
			return mustGet(ctx, tx, key)
		}
		// Another request created it a moment ago (two first page loads at once): change that one instead
	}
	if description != nil && *description != "" {
		err = tx.SetSystemSettingValueAndDescription(ctx, q.SetSystemSettingValueAndDescriptionParams{
			Value: value, Description: sql.NullString{String: *description, Valid: true}, Key: key,
		})
	} else {
		err = tx.SetSystemSettingValue(ctx, q.SetSystemSettingValueParams{Value: value, Key: key})
	}
	if err != nil {
		return q.SystemSetting{}, err
	}
	return mustGet(ctx, tx, key)
}

func mustGet(ctx context.Context, tx *db.Queries, key string) (q.SystemSetting, error) {
	return tx.GetSystemSetting(ctx, key)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
