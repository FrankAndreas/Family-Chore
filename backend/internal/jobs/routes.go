package jobs

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/background"
	"github.com/frankandreas/family-chore/backend-go/internal/backup"
)

// RouteDeps is what POST /backups/run needs.
type RouteDeps struct {
	Auth    *auth.Auth
	Backups *backup.Manager
}

// Register adds POST /backups/run (Admin): the backup is made after the answer, as Python's BackgroundTasks did.
func Register(api huma.API, d RouteDeps) {
	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "trigger_manual_backup", Method: http.MethodPost, Path: "/backups/run", Tags: []string{"System"},
		Summary: "Trigger Manual Backup", Description: "Manually trigger a backup in the background.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Status string `json:"status"`
		}
	}, error) {
		background.Go(func() {
			if err := RunBackup(d.Backups); err != nil {
				slog.Error(err.Error())
			}
		})
		out := &struct {
			Body struct {
				Status string `json:"status"`
			}
		}{}
		out.Body.Status = "Backup queued in background"
		return out, nil
	})
}
