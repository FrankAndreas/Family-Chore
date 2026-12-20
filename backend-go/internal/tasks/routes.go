package tasks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
	"github.com/frankandreas/family-chore/backend-go/internal/mails"
	"github.com/frankandreas/family-chore/backend-go/internal/notifications"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
	"github.com/frankandreas/family-chore/backend-go/internal/ratelimit"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
	"github.com/frankandreas/family-chore/backend-go/internal/schemas"
)

// Deps is what the routes need.
type Deps struct {
	DB    *db.DB
	Auth  *auth.Auth
	Clock clock.Clock
	// Events broadcasts the live updates (nil: nobody listens), Push sends notifications (nil: push is off).
	Events events.Broker
	Push   push.Sender
	// Mail sends the mails (nil: mails are off).
	Mail *mailer.Mailer
	// AppURL is the address the family opens the app at: the link in the mails (empty: no link).
	AppURL string
	// UploadsDir is where the photos are kept; Limiter is the upload rate limit (nil: none, TESTING=True).
	UploadsDir string
	Limiter    *ratelimit.Limiter
}

func (d Deps) emit(typ string, data map[string]any) {
	if d.Events != nil {
		d.Events.Broadcast(map[string]any{"type": typ, "data": data})
	}
}

// pushTo sends the notifications beside the request, after the transaction: a slow push service must not hold the answer.
func (d Deps) pushTo(ctx context.Context, messages ...pushMessage) {
	push.Later(ctx, d.Push, messages...)
}

type pushMessage = push.Message

// mailToSend is a mail collected in a transaction, queued after it commits.
type mailToSend struct{ to, subject, text string }

type pageParams struct {
	Skip  int64 `query:"skip" default:"0"`
	Limit int64 `query:"limit" default:"100"`
}

type instanceOut = struct{ Body schemas.TaskInstance }

func valueError(err error, loc ...any) error {
	var v *ValueError
	if errors.As(err, &v) {
		return apierr.Invalid("Value error, "+v.Msg, loc...)
	}
	return err
}

// instanceFull is the instance as it is answered, read in the transaction.
func instanceFull(ctx context.Context, tx *db.Queries, id int64) (schemas.TaskInstance, error) {
	row, err := tx.GetInstanceFull(ctx, id)
	if err != nil {
		return schemas.TaskInstance{}, err
	}
	return schemas.InstanceOf(row.TaskInstance, row.Task, row.User, row.Role), nil
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"Tasks"}

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "create_task", Method: http.MethodPost, Path: "/tasks/", Tags: tags, Summary: "Create Task",
	}, func(ctx context.Context, in *struct{ Body TaskCreate }) (*struct{ Body schemas.Task }, error) {
		if err := in.Body.Validate(); err != nil {
			return nil, valueError(err, "body")
		}
		slog.Info("Creating task", "name", in.Body.Name, "base_points", in.Body.BasePoints)
		var created q.Task
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			var err error
			created, err = Create(ctx, tx, in.Body)
			if err != nil {
				return err
			}
			// Auto-generate instances for the new task so it appears on the Family Dashboard immediately
			_, err = schedule.GenerateForTask(ctx, tx, created, d.Clock.Now())
			return err
		})
		if err != nil {
			return nil, err
		}
		slog.Info("Task created successfully", "name", created.Name, "id", created.ID)
		d.emit("task_created", map[string]any{"task_id": created.ID, "name": created.Name})
		return &struct{ Body schemas.Task }{schemas.TaskOf(created)}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_tasks", Method: http.MethodGet, Path: "/tasks/", Tags: tags, Summary: "Read Tasks",
	}, func(ctx context.Context, in *pageParams) (*struct{ Body []schemas.Task }, error) {
		rows, err := d.DB.Q.ListTasks(ctx, q.ListTasksParams{Limit: in.Limit, Offset: in.Skip})
		if err != nil {
			return nil, err
		}
		out := make([]schemas.Task, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.TaskOf(row))
		}
		return &struct{ Body []schemas.Task }{out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "update_task", Method: http.MethodPut, Path: "/tasks/{task_id}", Tags: tags, Summary: "Update Task",
		Description: "Update an existing task.",
	}, func(ctx context.Context, in *struct {
		TaskID int64 `path:"task_id"`
		Body   TaskUpdate
	}) (*struct{ Body schemas.Task }, error) {
		if key, kind := in.Body.NullKey(); key != "" {
			return nil, apierr.Invalid("Input should be a valid "+kind, "body", key)
		}
		if err := in.Body.Validate(); err != nil {
			return nil, valueError(err, "body")
		}
		var updated q.Task
		var found bool
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			var err error
			updated, found, err = Update(ctx, tx, in.TaskID, in.Body)
			return err
		})
		if err != nil {
			return nil, err
		}
		if !found {
			slog.Error("Task not found", "task", in.TaskID)
			return nil, apierr.New(http.StatusNotFound, "Task not found", nil)
		}
		return &struct{ Body schemas.Task }{schemas.TaskOf(updated)}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "delete_task", Method: http.MethodDelete, Path: "/tasks/{task_id}", Tags: tags, Summary: "Delete Task",
		Description: "Delete a task and all its instances.",
	}, func(ctx context.Context, in *struct {
		TaskID int64 `path:"task_id"`
	}) (*struct{ Body map[string]string }, error) {
		var found bool
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			var err error
			found, err = Delete(ctx, tx, in.TaskID)
			return err
		})
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, apierr.New(http.StatusNotFound, "Task not found", nil)
		}
		d.emit("task_deleted", map[string]any{"task_id": in.TaskID})
		return &struct{ Body map[string]string }{map[string]string{"message": "Task " + itoa(in.TaskID) + " deleted successfully"}}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_user_daily_tasks", Method: http.MethodGet, Path: "/tasks/daily/{user_id}", Tags: tags,
		Summary: "Read User Daily Tasks",
	}, func(ctx context.Context, in *struct {
		UserID int64 `path:"user_id"`
	}) (*struct{ Body []schemas.TaskInstance }, error) {
		if auth.User(ctx).ID != in.UserID && !auth.IsAdmin(ctx) {
			return nil, apierr.New(http.StatusForbidden, "Not authorized", nil)
		}
		rows, err := d.DB.Q.ListUserPending(ctx, q.ListUserPendingParams{UserID: in.UserID, DueTime: schedule.StartOfDay(d.Clock.Now())})
		if err != nil {
			return nil, err
		}
		out := make([]schemas.TaskInstance, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.InstanceOf(row.TaskInstance, row.Task, row.User, row.Role))
		}
		return &struct{ Body []schemas.TaskInstance }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_all_pending_tasks", Method: http.MethodGet, Path: "/tasks/pending", Tags: tags,
		Summary: "Read All Pending Tasks",
		Description: "Return all pending tasks across users — intentionally open to all authenticated users so the " +
			"Family Dashboard can display the family-wide task feed.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body []schemas.TaskInstance }, error) {
		rows, err := d.DB.Q.ListAllPending(ctx, schedule.StartOfDay(d.Clock.Now()))
		if err != nil {
			return nil, err
		}
		out := make([]schemas.TaskInstance, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.InstanceOf(row.TaskInstance, row.Task, row.User, row.Role))
		}
		return &struct{ Body []schemas.TaskInstance }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "complete_task", Method: http.MethodPost, Path: "/tasks/{instance_id}/complete", Tags: tags,
		Summary: "Complete Task",
	}, func(ctx context.Context, in *struct {
		InstanceID   int64 `path:"instance_id"`
		ActualUserID int64 `query:"actual_user_id" required:"false"`
	}) (*instanceOut, error) {
		me, admin := auth.User(ctx), auth.IsAdmin(ctx)
		now := d.Clock.Now()
		slog.Info("Attempting to complete task instance", "instance", in.InstanceID, "user", me.ID)
		var out schemas.TaskInstance
		var pushes []pushMessage
		var queued []mailToSend
		var owner int64
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			inst, err := tx.GetInstance(ctx, in.InstanceID)
			if errors.Is(err, sql.ErrNoRows) {
				return apierr.New(http.StatusNotFound, "Task instance not found", nil)
			}
			if err != nil {
				return err
			}
			task, err := tx.GetTask(ctx, inst.TaskID)
			if err != nil {
				return err
			}
			// Admin: any task (the explicit actual_user_id changes nothing: the points go to the task's person).
			// Non-admin: only tasks assigned to themselves.
			completing := inst.UserID
			if !admin {
				if inst.UserID != me.ID {
					return apierr.New(http.StatusForbidden, "Not authorized to complete this task", nil)
				}
				completing = me.ID
			}
			done, err := CompleteInstance(ctx, tx, in.InstanceID, completing, admin, now)
			if err != nil {
				return err
			}
			owner = done.UserID
			at := stored.Time{Time: now}
			switch done.Status {
			case "COMPLETED":
				// Look up awarded points from the transaction record
				var awarded int64
				if txn, err := tx.EarnTransactionOfInstance(ctx, sql.NullInt64{Int64: done.ID, Valid: true}); err == nil {
					awarded = txn.AwardedPoints
				} else if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				err = tx.InsertNotification(ctx, q.InsertNotificationParams{
					UserID: done.UserID, Type: "TASK_COMPLETED", Title: "Task Completed!", CreatedAt: at,
					Message: "You earned " + itoa(awarded) + " points for '" + task.Name + "'.",
				})
				if err != nil {
					return err
				}
			case "IN_REVIEW":
				err = tx.InsertNotification(ctx, q.InsertNotificationParams{
					UserID: done.UserID, Type: "SYSTEM", Title: "Task In Review", CreatedAt: at,
					Message: "Your photo for '" + task.Name + "' is pending admin review.",
				})
				if err != nil {
					return err
				}
				// Send notifications to Admins
				admins, err := tx.NotifiableAdmins(ctx)
				if err != nil {
					return err
				}
				// The mail is a courtesy: reading what it needs can never fail the completion
				var mailTo []q.User
				if d.Mail.Configured() {
					for _, a := range admins {
						if a.Email.Valid && a.Email.String != "" {
							mailTo = append(mailTo, a)
						}
					}
				}
				var family, childName string
				if len(mailTo) > 0 {
					var ferr, cerr error
					family, ferr = notifications.FamilyLanguage(ctx, tx)
					if ferr != nil {
						slog.Warn("Could not read the family language for the approval mails", "kind", fmt.Sprintf("%T", ferr))
						mailTo = nil
					}
					var child q.User
					child, cerr = tx.GetUser(ctx, done.UserID)
					if cerr != nil {
						slog.Warn("Could not read the child for the approval mails", "kind", fmt.Sprintf("%T", cerr))
						mailTo = nil
					}
					childName = child.Nickname
				}
				for _, a := range mailTo {
					subject, text := mails.ApprovalNeeded(mails.Lang(a.PreferredLanguage, family), childName, task.Name, d.AppURL)
					queued = append(queued, mailToSend{a.Email.String, subject, text})
				}
				for _, a := range admins {
					pushes = append(pushes, pushMessage{User: a.ID, Title: "Approval Required: " + task.Name,
						Body: "A photo for '" + task.Name + "' requires your approval."})
				}
			}
			out, err = instanceFull(ctx, tx, done.ID)
			return err
		})
		if err != nil {
			return nil, err
		}
		slog.Info("Task completed successfully", "instance", in.InstanceID, "user", owner)
		d.pushTo(ctx, pushes...)
		for _, m := range queued {
			d.Mail.Queue(m.to, m.subject, m.text, d.AppURL, "Approval")
		}
		// Real-time updates, and the notification event so the frontend refreshes its list
		d.emit("task_completed", map[string]any{"instance_id": in.InstanceID, "user_id": owner})
		d.emit("notification", map[string]any{"user_id": owner})
		return &instanceOut{out}, nil
	})

	registerUpload(api, d)

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "get_review_queue", Method: http.MethodGet, Path: "/tasks/review-queue", Tags: tags,
		Summary: "Get Review Queue", Description: "Get all tasks currently waiting for admin review.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body []schemas.TaskInstance }, error) {
		rows, err := d.DB.Q.ListInReview(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]schemas.TaskInstance, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.InstanceOf(row.TaskInstance, row.Task, row.User, row.Role))
		}
		return &struct{ Body []schemas.TaskInstance }{out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "review_task", Method: http.MethodPost, Path: "/tasks/{instance_id}/review", Tags: tags,
		Summary: "Review Task", Description: "Admin endpoint to approve or reject a task.",
	}, func(ctx context.Context, in *struct {
		InstanceID int64 `path:"instance_id"`
		Body       Review
	}) (*instanceOut, error) {
		slog.Info("Reviewing task instance", "instance", in.InstanceID, "approved", in.Body.IsApproved)
		var out schemas.TaskInstance
		taskName := "Unknown"
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			// Pre-fetch the task name for the notification messages
			if row, err := tx.GetInstanceFull(ctx, in.InstanceID); err == nil {
				taskName = row.Task.Name
			}
			done, err := ReviewInstance(ctx, tx, in.InstanceID, in.Body, d.Clock.Now())
			if err != nil {
				return err
			}
			out, err = instanceFull(ctx, tx, done.ID)
			return err
		})
		if err != nil {
			return nil, err
		}
		d.emit("task_reviewed", map[string]any{"instance_id": in.InstanceID, "user_id": out.UserID, "is_approved": in.Body.IsApproved})
		d.emit("notification", map[string]any{"user_id": out.UserID})
		// Push notification for the review outcome
		outcome, title := "approved", "Task Approved"
		if !in.Body.IsApproved {
			outcome, title = "rejected", "Task Rejected"
		}
		d.pushTo(ctx, pushMessage{User: out.UserID, Title: title, Body: "Your task '" + taskName + "' was " + outcome + "."})
		return &instanceOut{out}, nil
	})
}

// ValueErrorAt is a model rule's 422 at loc, for other packages' routes that validate task items.
func ValueErrorAt(err error, loc ...any) error { return valueError(err, loc...) }
