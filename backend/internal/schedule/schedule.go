// Package schedule makes the day's task instances (Python's services/scheduler.py): for a new task when it is created, for
// every task at the daily reset (start-up, midnight, a parent's button), and the record of the day the reset last ran.
//
// A day is the family's day: the date "now" has on the app's clock, which tells the family's time (Python used the UTC
// day). A due time is that day at the task's time, stored without a zone, as the page shows it.
package schedule

import (
	"context"
	"database/sql"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/pytext"
	"github.com/frankandreas/family-chore/backend-go/internal/settings"
	"github.com/frankandreas/family-chore/backend-go/internal/streaks"
)

const (
	lastResetKey         = "last_daily_reset"
	lastResetDescription = "Date of last daily task generation"
	// fallbackDue is the due time of a daily task whose time can't be read.
	fallbackHour, fallbackMinute = 17, 0
)

// StartOfDay is midnight of the day now is in (on now's clock), stored without a zone: the earliest due time that
// counts as today.
func StartOfDay(now time.Time) stored.Time {
	y, m, d := now.Date()
	return stored.Time{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// GenerateForTask makes today's instance of the task for each person it is for and who has none today yet, and returns
// how many it made. The caller owns the transaction.
func GenerateForTask(ctx context.Context, tx *db.Queries, task q.Task, now time.Time) (int, error) {
	// Skip weekly tasks if today is not the scheduled day
	if task.ScheduleType == "weekly" && task.DefaultDueTime != now.Weekday().String() {
		return 0, nil
	}
	// For recurring tasks, check if the cooldown period has elapsed since the last completion by ANY person
	if task.ScheduleType == "recurring" {
		last, err := tx.LastCompletionOfTask(ctx, task.ID)
		if err != nil && err != sql.ErrNoRows {
			return 0, err
		}
		if err == nil && last.Valid {
			if daysBetween(last.V.Time, now) < task.RecurrenceMinDays.Int64 {
				return 0, nil
			}
		}
	}

	// Only people the family hub lists (someone removed there gets no new tasks)
	var people []q.User
	var err error
	if task.AssignedRoleID.Valid && task.AssignedRoleID.Int64 != 0 {
		people, err = tx.ActiveUsersOfRole(ctx, task.AssignedRoleID.Int64)
	} else {
		people, err = tx.ActiveUsers(ctx)
	}
	if err != nil {
		return 0, err
	}

	start := StartOfDay(now)
	due := dueTime(task, now)
	created := 0
	for _, person := range people {
		// Deduplication: check regardless of status so we don't duplicate if they completed it and we run a reset again
		_, err := tx.InstanceSince(ctx, q.InstanceSinceParams{TaskID: task.ID, UserID: person.ID, DueTime: start})
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
		if err := tx.InsertInstance(ctx, q.InsertInstanceParams{TaskID: task.ID, UserID: person.ID, DueTime: due}); err != nil {
			return 0, err
		}
		created++
	}
	return created, nil
}

// dueTime is when the task is due on the day of now: a daily task at its time (17:00 where the text is no time), the
// others at the end of the day.
func dueTime(task q.Task, now time.Time) stored.Time {
	y, m, d := now.Date()
	hour, minute := 23, 59
	if task.ScheduleType == "daily" {
		h, mi, ok := pytext.HourMinute(task.DefaultDueTime)
		if ok && h >= 0 && h < 24 && mi >= 0 && mi < 60 {
			hour, minute = h, mi
		} else {
			hour, minute = fallbackHour, fallbackMinute
		}
	}
	return stored.Time{Time: time.Date(y, m, d, hour, minute, 0, 0, time.UTC)}
}

// daysBetween is the number of calendar days from the day of from to the day of to, both on to's clock.
func daysBetween(from, to time.Time) int64 {
	return int64(stored.DayOf(to).Sub(stored.DayOf(from.In(to.Location())).Time).Hours() / 24)
}

// GenerateDaily makes the instances of all daily, weekly and recurring tasks and returns how many. The caller owns the
// transaction.
func GenerateDaily(ctx context.Context, tx *db.Queries, now time.Time) (int, error) {
	tasks, err := tx.ListScheduledTasks(ctx)
	if err != nil {
		return 0, err
	}
	created := 0
	for _, task := range tasks {
		n, err := GenerateForTask(ctx, tx, task, now)
		if err != nil {
			return 0, err
		}
		created += n
	}
	return created, nil
}

// LastResetDate is the day of the last daily reset; false when there is none or it can't be read.
func LastResetDate(ctx context.Context, tx *db.Queries) (time.Time, bool, error) {
	setting, found, err := settings.Get(ctx, tx, lastResetKey)
	if err != nil || !found {
		return time.Time{}, false, err
	}
	var day stored.Date
	if err := day.Scan(setting.Value); err != nil {
		return time.Time{}, false, nil
	}
	return day.Time, true, nil
}

// SetLastResetDate records the day the reset ran.
func SetLastResetDate(ctx context.Context, tx *db.Queries, day time.Time) error {
	description := lastResetDescription
	_, err := settings.Set(ctx, tx, lastResetKey, stored.DayOf(day).String(), &description)
	return err
}

// IsResetNeeded says whether the last reset was before today (or never).
func IsResetNeeded(ctx context.Context, tx *db.Queries, now time.Time) (bool, error) {
	last, found, err := LastResetDate(ctx, tx)
	if err != nil || !found {
		return true, err
	}
	return last.Before(stored.DayOf(now).Time), nil
}

// PerformDailyResetIfNeeded does the reset if it hasn't run today: ends the streaks of those who missed a day, makes the
// instances and records the day. It returns how many instances it made. The caller owns the transaction.
func PerformDailyResetIfNeeded(ctx context.Context, tx *db.Queries, now time.Time) (int, error) {
	needed, err := IsResetNeeded(ctx, tx, now)
	if err != nil || !needed {
		return 0, err
	}
	if _, err := streaks.ResetExpired(ctx, tx, now); err != nil {
		return 0, err
	}
	count, err := GenerateDaily(ctx, tx, now)
	if err != nil {
		return 0, err
	}
	return count, SetLastResetDate(ctx, tx, now)
}

// ResetIfNeeded is PerformDailyResetIfNeeded in one transaction of its own: for the start-up and the midnight job. All of
// it happens or none (Python committed the streaks, the instances and the day apart).
func ResetIfNeeded(ctx context.Context, d *db.DB, now time.Time) (int, error) {
	var count int
	err := d.Tx(ctx, func(tx *db.Queries) error {
		var err error
		count, err = PerformDailyResetIfNeeded(ctx, tx, now)
		return err
	})
	return count, err
}
