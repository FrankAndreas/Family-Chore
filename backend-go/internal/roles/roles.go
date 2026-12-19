// Package roles has the routes about the game roles and their point multipliers (Python's routers/roles.py).
package roles

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/schemas"
)

// Deps is what the routes need.
type Deps struct {
	DB   *db.DB
	Auth *auth.Auth
}

// MinMultiplier is the smallest point multiplier a role may have.
const MinMultiplier = 0.1

// RoleCreate is the body of a new role.
type RoleCreate struct {
	Name            string  `json:"name"`
	MultiplierValue float64 `json:"multiplier_value"`
}

// RoleUpdate is the body of a role's change.
type RoleUpdate struct {
	MultiplierValue float64 `json:"multiplier_value"`
}

// RoleUserInfo is a person of a role.
type RoleUserInfo struct {
	ID       int64  `json:"id"`
	Nickname string `json:"nickname"`
}

// RoleUsersResponse is how many people have a role, and who.
type RoleUsersResponse struct {
	Count int            `json:"count"`
	Users []RoleUserInfo `json:"users"`
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"Roles"}

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "create_role", Method: http.MethodPost, Path: "/roles/", Tags: tags, Summary: "Create Role",
		Description: "Create a new role.",
	}, func(ctx context.Context, in *struct{ Body RoleCreate }) (*struct{ Body schemas.Role }, error) {
		slog.Info("Creating role", "name", in.Body.Name, "multiplier", in.Body.MultiplierValue)
		var created q.Role
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			_, err := tx.GetRoleByName(ctx, in.Body.Name)
			if err == nil {
				return apierr.New(http.StatusBadRequest, "Role with this name already exists", nil)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if in.Body.MultiplierValue < MinMultiplier {
				return apierr.New(http.StatusBadRequest, "Multiplier must be >= 0.1", nil)
			}
			created, err = tx.InsertRole(ctx, q.InsertRoleParams{Name: in.Body.Name, MultiplierValue: in.Body.MultiplierValue})
			return err
		})
		if err != nil {
			return nil, err
		}
		slog.Info("Role created", "name", created.Name, "id", created.ID)
		return &struct{ Body schemas.Role }{schemas.RoleOf(created)}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_roles", Method: http.MethodGet, Path: "/roles/", Tags: tags, Summary: "Read Roles",
	}, func(ctx context.Context, in *struct {
		Skip  int64 `query:"skip" default:"0"`
		Limit int64 `query:"limit" default:"100"`
	}) (*struct {
		CacheControl string `header:"Cache-Control"`
		Body         []schemas.Role
	}, error) {
		rows, err := d.DB.Q.ListRoles(ctx, q.ListRolesParams{Limit: in.Limit, Offset: in.Skip})
		if err != nil {
			return nil, err
		}
		out := make([]schemas.Role, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.RoleOf(row))
		}
		return &struct {
			CacheControl string `header:"Cache-Control"`
			Body         []schemas.Role
		}{"private, max-age=60", out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_role_users", Method: http.MethodGet, Path: "/roles/{role_id}/users", Tags: tags,
		Summary: "Get Role Users", Description: "Get count of users assigned to a role.",
	}, func(ctx context.Context, in *struct {
		RoleID int64 `path:"role_id"`
	}) (*struct{ Body RoleUsersResponse }, error) {
		rows, err := d.DB.Q.UsersOfRole(ctx, in.RoleID)
		if err != nil {
			return nil, err
		}
		out := RoleUsersResponse{Count: len(rows), Users: make([]RoleUserInfo, 0, len(rows))}
		for _, row := range rows {
			out.Users = append(out.Users, RoleUserInfo{ID: row.ID, Nickname: row.Nickname})
		}
		return &struct{ Body RoleUsersResponse }{out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "update_role", Method: http.MethodPut, Path: "/roles/{role_id}", Tags: tags, Summary: "Update Role",
	}, func(ctx context.Context, in *struct {
		RoleID int64 `path:"role_id"`
		Body   RoleUpdate
	}) (*struct{ Body schemas.Role }, error) {
		var updated q.Role
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			if _, err := tx.GetRole(ctx, in.RoleID); errors.Is(err, sql.ErrNoRows) {
				return apierr.New(http.StatusNotFound, "Role not found", nil)
			} else if err != nil {
				return err
			}
			if in.Body.MultiplierValue < MinMultiplier {
				return apierr.New(http.StatusBadRequest, "Multiplier must be >= 0.1", nil)
			}
			var err error
			updated, err = tx.UpdateRoleMultiplier(ctx, q.UpdateRoleMultiplierParams{
				MultiplierValue: in.Body.MultiplierValue, ID: in.RoleID,
			})
			return err
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body schemas.Role }{schemas.RoleOf(updated)}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "delete_role", Method: http.MethodDelete, Path: "/roles/{role_id}", Tags: tags,
		Summary:     "Delete Role",
		Description: "Delete a role. If users are assigned, reassign_to_role_id must be provided.",
	}, func(ctx context.Context, in *struct {
		RoleID           int64 `path:"role_id"`
		ReassignToRoleID int64 `query:"reassign_to_role_id" required:"false"`
	}) (*struct{ Body map[string]string }, error) {
		slog.Info("Deleting role", "role", in.RoleID, "reassign_to", in.ReassignToRoleID)
		var message string
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			if _, err := tx.GetRole(ctx, in.RoleID); errors.Is(err, sql.ErrNoRows) {
				return apierr.New(http.StatusNotFound, "Role not found", nil)
			} else if err != nil {
				return err
			}
			// Check if users are assigned to this role
			assigned, err := tx.UsersOfRole(ctx, in.RoleID)
			if err != nil {
				return err
			}
			if len(assigned) > 0 {
				if in.ReassignToRoleID == 0 {
					return apierr.New(http.StatusBadRequest, "Cannot delete role: "+strconv.Itoa(len(assigned))+
						" users are assigned. Provide reassign_to_role_id.", nil)
				}
				if _, err := tx.GetRole(ctx, in.ReassignToRoleID); errors.Is(err, sql.ErrNoRows) {
					return apierr.New(http.StatusBadRequest, "Target role for reassignment not found", nil)
				} else if err != nil {
					return err
				}
				err = tx.ReassignUsers(ctx, q.ReassignUsersParams{RoleID: in.ReassignToRoleID, RoleID_2: in.RoleID})
				if err != nil {
					return err
				}
			}
			// Also update tasks assigned to this role: "All Family Members"
			tasks, err := tx.TasksOfRole(ctx, sql.NullInt64{Int64: in.RoleID, Valid: true})
			if err != nil {
				return err
			}
			if err := tx.ClearTasksRole(ctx, sql.NullInt64{Int64: in.RoleID, Valid: true}); err != nil {
				return err
			}
			if err := tx.DeleteRole(ctx, in.RoleID); err != nil {
				return err
			}
			message = "Role deleted successfully. " + strconv.Itoa(len(assigned)) + " users reassigned, " +
				strconv.Itoa(len(tasks)) + " tasks updated."
			return nil
		})
		if err != nil {
			return nil, err
		}
		slog.Info("Role deleted", "role", in.RoleID)
		return &struct{ Body map[string]string }{map[string]string{"message": message}}, nil
	})
}
