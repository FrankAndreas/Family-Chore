// Package themes has the family dashboard's look: it shows no person, so a parent picks one for the family (light
// themes design 2026-11-29), and anyone logged in reads it (Python's routes in routers/system.py and config.py).
package themes

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/schemas"
)

// Themes are the looks of family-hub-theme this app knows (a test keeps it equal to the installed package's list); a
// person's theme comes from the hub, the family dashboard's is picked by a parent.
var Themes = []string{"aurora", "light", "pastel"}

// SettingKey is the system setting that holds the family dashboard's look.
const SettingKey = "family_dashboard_theme"

// Deps is what the routes need.
type Deps struct {
	DB   *db.DB
	Auth *auth.Auth
}

// FamilyTheme is the family dashboard's look.
type FamilyTheme struct {
	Theme string `json:"theme"`
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"System"}

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_family_theme", Method: http.MethodGet, Path: "/settings/theme/family", Tags: tags,
		Summary: "Get Family Theme",
		Description: "The family dashboard's look: it shows no person, so a parent picks one for the family (light " +
			"themes design).",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body FamilyTheme }, error) {
		setting, err := d.DB.Q.GetSystemSetting(ctx, SettingKey)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		theme := schemas.DefaultTheme
		if err == nil && slices.Contains(Themes, setting.Value) {
			theme = setting.Value
		}
		return &struct{ Body FamilyTheme }{FamilyTheme{theme}}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "set_family_theme", Method: http.MethodPut, Path: "/settings/theme/family", Tags: tags,
		Summary: "Set Family Theme",
	}, func(ctx context.Context, in *struct{ Body FamilyTheme }) (*struct{ Body FamilyTheme }, error) {
		if !slices.Contains(Themes, in.Body.Theme) {
			return nil, apierr.New(http.StatusUnprocessableEntity, "unknown_theme", nil)
		}
		const description = "The family dashboard's look"
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			_, err := tx.GetSystemSetting(ctx, SettingKey)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				return tx.CreateSystemSetting(ctx, q.CreateSystemSettingParams{
					Key: SettingKey, Value: in.Body.Theme, Description: sql.NullString{String: description, Valid: true},
				})
			case err != nil:
				return err
			}
			return tx.SetSystemSettingValueAndDescription(ctx, q.SetSystemSettingValueAndDescriptionParams{
				Value: in.Body.Theme, Description: sql.NullString{String: description, Valid: true}, Key: SettingKey,
			})
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body FamilyTheme }{in.Body}, nil
	})
}
