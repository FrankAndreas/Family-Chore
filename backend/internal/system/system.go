// Package system has the routes of the task side that Python kept in routers/system.py: the export and import of the
// tasks, the manual daily reset and the family's default language. (The family theme is in package themes.)
package system

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
	"github.com/frankandreas/family-chore/backend-go/internal/settings"
	"github.com/frankandreas/family-chore/backend-go/internal/tasks"
)

// Deps is what the routes need.
type Deps struct {
	DB     *db.DB
	Auth   *auth.Auth
	Clock  clock.Clock
	Events events.Broker
}

// TaskExportItem is a task as it is exported: with the role's name.
type TaskExportItem struct {
	Name                      string  `json:"name"`
	Description               string  `json:"description"`
	BasePoints                int64   `json:"base_points"`
	AssignedRole              *string `json:"assigned_role" nullable:"true"`
	ScheduleType              string  `json:"schedule_type"`
	DefaultDueTime            string  `json:"default_due_time"`
	RecurrenceMinDays         *int64  `json:"recurrence_min_days" nullable:"true"`
	RecurrenceMaxDays         *int64  `json:"recurrence_max_days" nullable:"true"`
	RequiresPhotoVerification bool    `json:"requires_photo_verification"`
}

// TasksExport is the export.
type TasksExport struct {
	Version    string           `json:"version"`
	ExportedAt string           `json:"exported_at"`
	Tasks      []TaskExportItem `json:"tasks"`
}

// TasksImport is the body of an import.
type TasksImport struct {
	Tasks          []tasks.ImportItem `json:"tasks"`
	SkipDuplicates bool               `json:"skip_duplicates,omitempty" doc:"Skip tasks with names that already exist"`
}

// TaskImportResponse is what an import did.
type TaskImportResponse struct {
	Success bool     `json:"success"`
	Created []string `json:"created"`
	Skipped []string `json:"skipped"`
	Errors  []string `json:"errors"`
	Summary string   `json:"summary"`
}

// DailyResetResponse is the answer to the manual reset.
type DailyResetResponse struct {
	Message string `json:"message"`
}

// SystemSettingsBase is the body that sets a setting.
type SystemSettingsBase struct {
	Key         string  `json:"key"`
	Value       string  `json:"value"`
	Description *string `json:"description,omitempty" nullable:"true"`
}

// SystemSettings is a setting as it is answered.
type SystemSettings struct {
	Key         string  `json:"key"`
	Value       string  `json:"value"`
	Description *string `json:"description" nullable:"true"`
	ID          int64   `json:"id"`
}

const languageKey = "default_language"

func settingOf(s q.SystemSetting) SystemSettings {
	out := SystemSettings{Key: s.Key, Value: s.Value, ID: s.ID}
	if s.Description.Valid {
		out.Description = &s.Description.String
	}
	return out
}

// roleAliases are the localised role names an import takes, for the system roles (Python's role_aliases).
var roleAliases = map[string]string{
	"kind": "child", "teenager": "teenager", "mitwirkender": "contributor", "administrator": "admin",
	"elternteil": "admin", "partner": "contributor",
}

// isoUTC is Python's datetime.now(timezone.utc).isoformat().
func isoUTC(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"System"}

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "export_tasks", Method: http.MethodGet, Path: "/tasks/export", Tags: tags, Summary: "Export Tasks",
		Description: "Export all tasks in a human-readable format for backup or AI generation.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body TasksExport }, error) {
		slog.Info("Exporting all tasks...")
		// Python's crud.get_tasks and get_roles take their first 100 only; so does the export
		rows, err := d.DB.Q.ListTasks(ctx, q.ListTasksParams{Limit: 100})
		if err != nil {
			return nil, err
		}
		roleRows, err := d.DB.Q.ListRoles(ctx, q.ListRolesParams{Limit: 100})
		if err != nil {
			return nil, err
		}
		roles := map[int64]string{}
		for _, r := range roleRows {
			roles[r.ID] = r.Name
		}
		out := TasksExport{Version: "1.0", ExportedAt: isoUTC(d.Clock.Now()), Tasks: make([]TaskExportItem, 0, len(rows))}
		for _, t := range rows {
			item := TaskExportItem{
				Name: t.Name, Description: t.Description, BasePoints: t.BasePoints, ScheduleType: t.ScheduleType,
				DefaultDueTime: t.DefaultDueTime, RequiresPhotoVerification: t.RequiresPhotoVerification.Valid && t.RequiresPhotoVerification.Bool,
			}
			if t.AssignedRoleID.Valid && t.AssignedRoleID.Int64 != 0 && roles[t.AssignedRoleID.Int64] != "" {
				name := roles[t.AssignedRoleID.Int64]
				item.AssignedRole = &name
			}
			if t.RecurrenceMinDays.Valid {
				item.RecurrenceMinDays = &t.RecurrenceMinDays.Int64
			}
			if t.RecurrenceMaxDays.Valid {
				item.RecurrenceMaxDays = &t.RecurrenceMaxDays.Int64
			}
			out.Tasks = append(out.Tasks, item)
		}
		slog.Info("Exported tasks", "count", len(out.Tasks))
		return &struct{ Body TasksExport }{out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "import_tasks", Method: http.MethodPost, Path: "/tasks/import", Tags: tags, Summary: "Import Tasks",
		Description: "Import tasks from a structured format. Uses role names instead of IDs.",
	}, func(ctx context.Context, in *struct{ Body TasksImport }) (*struct{ Body TaskImportResponse }, error) {
		items := in.Body.Tasks
		for i := range items {
			if err := items[i].Validate(); err != nil {
				return nil, tasks.ValueErrorAt(err, "body", "tasks", i)
			}
		}
		slog.Info("Importing tasks...", "count", len(items))
		out := TaskImportResponse{Created: []string{}, Skipped: []string{}, Errors: []string{}}
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			roleRows, err := tx.ListRoles(ctx, q.ListRolesParams{Limit: 100})
			if err != nil {
				return err
			}
			// Build role name to ID lookup, with the localised aliases for the roles that exist
			roles := map[string]int64{}
			for _, r := range roleRows {
				roles[strings.ToLower(r.Name)] = r.ID
			}
			for alias, target := range roleAliases {
				if id, ok := roles[target]; ok {
					roles[alias] = id
				}
			}
			// Get existing task names for duplicate detection
			existing, err := tx.ListTasks(ctx, q.ListTasksParams{Limit: 100})
			if err != nil {
				return err
			}
			names := map[string]bool{}
			for _, t := range existing {
				names[strings.ToLower(t.Name)] = true
			}
			for _, item := range items {
				if names[strings.ToLower(item.Name)] {
					if in.Body.SkipDuplicates {
						out.Skipped = append(out.Skipped, item.Name)
					} else {
						out.Errors = append(out.Errors, "Task '"+item.Name+"' already exists")
					}
					continue
				}
				var roleID *int64
				if item.AssignedRole != nil && *item.AssignedRole != "" {
					id, ok := roles[strings.ToLower(*item.AssignedRole)]
					if !ok {
						out.Errors = append(out.Errors, "Task '"+item.Name+"': Unknown role '"+*item.AssignedRole+"'")
						continue
					}
					roleID = &id
				}
				created, err := tasks.Create(ctx, tx, tasks.TaskCreate{
					Name: item.Name, Description: item.Description, BasePoints: item.BasePoints, AssignedRoleID: roleID,
					ScheduleType: item.ScheduleType, DefaultDueTime: item.DefaultDueTime, RecurrenceMinDays: item.RecurrenceMinDays,
					RecurrenceMaxDays: item.RecurrenceMaxDays, RequiresPhotoVerification: item.RequiresPhotoVerification,
				})
				if err != nil {
					return err
				}
				out.Created = append(out.Created, created.Name)
				// Prevent duplicates within the import
				names[strings.ToLower(item.Name)] = true
				slog.Info("Imported task", "name", created.Name, "id", created.ID)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if len(out.Created) > 0 && d.Events != nil {
			d.Events.Broadcast(map[string]any{"type": "tasks_imported", "data": map[string]any{"count": len(out.Created)}})
		}
		slog.Info("Import complete", "created", len(out.Created), "skipped", len(out.Skipped), "errors", len(out.Errors))
		out.Success = len(out.Errors) == 0
		out.Summary = "Created " + strconv.Itoa(len(out.Created)) + " tasks, skipped " + strconv.Itoa(len(out.Skipped)) + ", " +
			strconv.Itoa(len(out.Errors)) + " errors"
		return &struct{ Body TaskImportResponse }{out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "trigger_daily_reset", Method: http.MethodPost, Path: "/daily-reset/", Tags: tags, Summary: "Trigger Daily Reset",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body DailyResetResponse }, error) {
		slog.Info("Triggering daily reset...")
		var count int
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			var err error
			count, err = schedule.GenerateDaily(ctx, tx, d.Clock.Now())
			return err
		})
		if err != nil {
			return nil, err
		}
		message := "Daily reset complete. Created " + strconv.Itoa(count) + " task instances."
		slog.Info(message)
		return &struct{ Body DailyResetResponse }{DailyResetResponse{message}}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_default_language", Method: http.MethodGet, Path: "/settings/language/default", Tags: tags,
		Summary: "Get Default Language",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body SystemSettings }, error) {
		var out q.SystemSetting
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			setting, found, err := settings.Get(ctx, tx, languageKey)
			if err != nil {
				return err
			}
			if !found {
				// Create default if not exists
				description := "Family default language"
				setting, err = settings.Set(ctx, tx, languageKey, "en", &description)
			}
			out = setting
			return err
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body SystemSettings }{settingOf(out)}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "set_default_language", Method: http.MethodPut, Path: "/settings/language/default", Tags: tags,
		Summary: "Set Default Language",
	}, func(ctx context.Context, in *struct{ Body SystemSettingsBase }) (*struct{ Body SystemSettings }, error) {
		var out q.SystemSetting
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			var err error
			out, err = settings.Set(ctx, tx, languageKey, in.Body.Value, in.Body.Description)
			return err
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body SystemSettings }{settingOf(out)}, nil
	})
}

var _ = sql.ErrNoRows
