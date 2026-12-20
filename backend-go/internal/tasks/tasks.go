// Package tasks has the task routes and the completing and reviewing of task instances (Python's routers/tasks.py,
// services/tasks.py and services/gamification.py, and the task parts of crud.py).
package tasks

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/points"
	"github.com/frankandreas/family-chore/backend-go/internal/streaks"
)

// Review is the body of a parent's decision on a photo.
type Review struct {
	IsApproved   bool    `json:"is_approved"`
	RejectReason *string `json:"reject_reason,omitempty" nullable:"true"`
}

func nullInt(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func flag(b bool) sql.NullBool { return sql.NullBool{Bool: b, Valid: true} }

// Create stores the task (Python's crud.create_task). It makes no instances: see schedule.GenerateForTask.
func Create(ctx context.Context, tx *db.Queries, c TaskCreate) (q.Task, error) {
	return tx.InsertTask(ctx, q.InsertTaskParams{
		Name: c.Name, Description: c.Description, BasePoints: c.BasePoints, AssignedRoleID: nullInt(c.AssignedRoleID),
		ScheduleType: c.ScheduleType, DefaultDueTime: c.DefaultDueTime, RecurrenceMinDays: nullInt(c.RecurrenceMinDays),
		RecurrenceMaxDays: nullInt(c.RecurrenceMaxDays), RequiresPhotoVerification: flag(c.RequiresPhotoVerification),
	})
}

// Update changes the fields the update has; false when there is no such task.
func Update(ctx context.Context, tx *db.Queries, id int64, u TaskUpdate) (q.Task, bool, error) {
	cur, err := tx.GetTask(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return q.Task{}, false, nil
	}
	if err != nil {
		return q.Task{}, false, err
	}
	p := q.UpdateTaskParams{
		Name: cur.Name, Description: cur.Description, BasePoints: cur.BasePoints, AssignedRoleID: cur.AssignedRoleID,
		ScheduleType: cur.ScheduleType, DefaultDueTime: cur.DefaultDueTime, RecurrenceMinDays: cur.RecurrenceMinDays,
		RecurrenceMaxDays: cur.RecurrenceMaxDays, RequiresPhotoVerification: cur.RequiresPhotoVerification, ID: id,
	}
	if u.has("name", u.Name != nil) && u.Name != nil {
		p.Name = *u.Name
	}
	if u.has("description", u.Description != nil) && u.Description != nil {
		p.Description = *u.Description
	}
	if u.has("base_points", u.BasePoints != nil) && u.BasePoints != nil {
		p.BasePoints = *u.BasePoints
	}
	if u.has("assigned_role_id", u.AssignedRoleID != nil) {
		p.AssignedRoleID = nullInt(u.AssignedRoleID)
	}
	if u.has("schedule_type", u.ScheduleType != nil) && u.ScheduleType != nil {
		p.ScheduleType = *u.ScheduleType
	}
	if u.has("default_due_time", u.DefaultDueTime != nil) && u.DefaultDueTime != nil {
		p.DefaultDueTime = *u.DefaultDueTime
	}
	if u.has("recurrence_min_days", u.RecurrenceMinDays != nil) {
		p.RecurrenceMinDays = nullInt(u.RecurrenceMinDays)
	}
	if u.has("recurrence_max_days", u.RecurrenceMaxDays != nil) {
		p.RecurrenceMaxDays = nullInt(u.RecurrenceMaxDays)
	}
	if u.has("requires_photo_verification", u.RequiresPhotoVerification != nil) && u.RequiresPhotoVerification != nil {
		p.RequiresPhotoVerification = flag(*u.RequiresPhotoVerification)
	}
	updated, err := tx.UpdateTask(ctx, p)
	return updated, err == nil, err
}

// Delete removes the task and its instances; the transactions that pointed at those instances keep their points and
// lose the link. False when there is no such task.
func Delete(ctx context.Context, tx *db.Queries, id int64) (bool, error) {
	if _, err := tx.GetTask(ctx, id); errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := tx.DetachTransactionsOfTask(ctx, id); err != nil {
		return false, err
	}
	if err := tx.DeleteInstancesOfTask(ctx, id); err != nil {
		return false, err
	}
	return true, tx.DeleteTask(ctx, id)
}

func taskNotFound() error     { return apierr.NewDomain(http.StatusNotFound, "Task not found") }
func badState(m string) error { return apierr.NewDomain(http.StatusBadRequest, m) }

// CompleteInstance is a person finishing a task (Python's services/tasks.complete_task_instance): a task that needs a
// photo goes to review (or is refused without the photo), any other pays out. An instance that is done is left as it is.
// actualUserID must own the instance unless skipOwnership (a parent). The caller owns the transaction.
func CompleteInstance(ctx context.Context, tx *db.Queries, id, actualUserID int64, skipOwnership bool, now time.Time) (q.TaskInstance, error) {
	inst, err := tx.GetInstance(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return q.TaskInstance{}, taskNotFound()
	}
	if err != nil {
		return q.TaskInstance{}, err
	}
	if inst.Status == "COMPLETED" {
		return inst, nil // Already done
	}
	if !skipOwnership && inst.UserID != actualUserID {
		return q.TaskInstance{}, apierr.NewDomain(http.StatusForbidden, "You can only complete tasks assigned to you")
	}
	task, err := tx.GetTask(ctx, inst.TaskID)
	if err != nil {
		return q.TaskInstance{}, err
	}
	// If the task requires a photo, check that it is uploaded; then it waits for a parent, no points yet
	if task.RequiresPhotoVerification.Valid && task.RequiresPhotoVerification.Bool {
		if !inst.CompletionPhotoUrl.Valid || inst.CompletionPhotoUrl.String == "" {
			return q.TaskInstance{}, badState("Photo upload required before completing this task.")
		}
		if err := tx.SetInstanceInReview(ctx, id); err != nil {
			return q.TaskInstance{}, err
		}
		return tx.GetInstance(ctx, id)
	}
	return AwardPoints(ctx, tx, inst, now)
}

// ReviewInstance is a parent's decision on a photo: approved pays out, rejected sends the task back to PENDING with the
// photo cleared and tells the person. The caller owns the transaction.
func ReviewInstance(ctx context.Context, tx *db.Queries, id int64, r Review, now time.Time) (q.TaskInstance, error) {
	inst, err := tx.GetInstance(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return q.TaskInstance{}, taskNotFound()
	}
	if err != nil {
		return q.TaskInstance{}, err
	}
	if inst.Status != "IN_REVIEW" {
		return q.TaskInstance{}, badState("Task is not in review state, it is " + inst.Status)
	}
	if r.IsApproved {
		return AwardPoints(ctx, tx, inst, now)
	}
	if err := tx.RejectInstance(ctx, id); err != nil {
		return q.TaskInstance{}, err
	}
	task, err := tx.GetTask(ctx, inst.TaskID)
	if err != nil {
		return q.TaskInstance{}, err
	}
	reason := "No reason provided"
	if r.RejectReason != nil && *r.RejectReason != "" {
		reason = *r.RejectReason
	}
	err = tx.InsertNotification(ctx, q.InsertNotificationParams{
		UserID: inst.UserID, Type: "SYSTEM", Title: "Chore Rejected", CreatedAt: stored.Time{Time: now},
		Message: "Your photo for '" + task.Name + "' was rejected. Reason: " + reason,
	})
	if err != nil {
		return q.TaskInstance{}, err
	}
	return tx.GetInstance(ctx, id)
}

// AwardPoints finishes the instance: advances the person's streak, calculates the points, stores the transaction and
// the person's totals, and for a recurring task finishes the other people's pending instances of it (Python's
// gamification.award_points_for_task). The caller owns the transaction.
func AwardPoints(ctx context.Context, tx *db.Queries, inst q.TaskInstance, now time.Time) (q.TaskInstance, error) {
	today := stored.DayOf(now) // the family's day, before the time is stored as UTC
	now = now.UTC()
	task, err := tx.GetTask(ctx, inst.TaskID)
	if err != nil {
		return q.TaskInstance{}, err
	}
	person, err := tx.GetUserWithRole(ctx, inst.UserID)
	if err != nil {
		return q.TaskInstance{}, err
	}
	user := person.User

	// 1. Streak
	state := streaks.State{CurrentStreak: user.CurrentStreak, LastTaskDate: user.LastTaskDate}
	streak, isFirst := streaks.Update(&state, today)
	// 2. Points (pure)
	breakdown := points.Calculate(task.BasePoints, person.Role.MultiplierValue, streak, isFirst)
	// 3. Persistence
	at := stored.Time{Time: now}
	if err := tx.CompleteInstance(ctx, q.CompleteInstanceParams{CompletedAt: stored.NullTime{V: at, Valid: true}, ID: inst.ID}); err != nil {
		return q.TaskInstance{}, err
	}
	description := "Completed task: " + task.Name
	if breakdown.DescriptionSuffix != "" {
		description += " " + breakdown.DescriptionSuffix
	}
	if _, err := tx.InsertTransaction(ctx, q.InsertTransactionParams{
		UserID: user.ID, Type: "EARN", BasePointsValue: breakdown.BasePoints, MultiplierUsed: breakdown.EffectiveMultiplier,
		AwardedPoints: breakdown.TotalAwarded, Description: sql.NullString{String: description, Valid: true},
		ReferenceInstanceID: sql.NullInt64{Int64: inst.ID, Valid: true}, Timestamp: at,
	}); err != nil {
		return q.TaskInstance{}, err
	}
	if err := tx.SetUserEarnings(ctx, q.SetUserEarningsParams{
		CurrentStreak: state.CurrentStreak, LastTaskDate: state.LastTaskDate,
		CurrentPoints: user.CurrentPoints + breakdown.TotalAwarded, LifetimePoints: user.LifetimePoints + breakdown.TotalAwarded,
		ID: user.ID,
	}); err != nil {
		return q.TaskInstance{}, err
	}
	// For recurring tasks, mark all other pending instances as completed
	if task.ScheduleType == "recurring" {
		err := tx.CompleteOtherPendingOfTask(ctx, q.CompleteOtherPendingOfTaskParams{
			CompletedAt: stored.NullTime{V: at, Valid: true}, TaskID: task.ID, ID: inst.ID,
		})
		if err != nil {
			return q.TaskInstance{}, err
		}
	}
	return tx.GetInstance(ctx, inst.ID)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
