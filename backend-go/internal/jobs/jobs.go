// Package jobs is the three scheduled jobs, run in the family's time zone (the system setting default_timezone):
// at 00:00 the day's tasks are made, at 02:00 the app makes its backup, at 07:00 the reminder push goes to everyone
// whose daily chores are still waiting.
package jobs

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/frankandreas/family-chore/backend-go/internal/backup"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
	"github.com/frankandreas/family-chore/backend-go/internal/mails"
	"github.com/frankandreas/family-chore/backend-go/internal/notifications"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
)

// Job is something that runs every day at Hour:Minute: on the family's clock, or UTC's when UTC is set.
type Job struct {
	Name         string
	UTC          bool
	Hour, Minute int
	Run          func(ctx context.Context) error
}

// Deps is what the jobs work with. Push may be nil (push off); Backups nil makes the backup job fail, logged.
type Deps struct {
	DB      *db.DB
	Clock   clock.Clock
	Push    push.Sender
	Backups *backup.Manager
	// Mail sends the mails (nil: mails are off).
	Mail *mailer.Mailer
	// AppURL is the address the family opens the app at: the link in the mails (empty: no link).
	AppURL string
}

// Names of the jobs.
const (
	DailyResetName = "daily-reset"
	BackupName     = "backup"
	ReminderName   = "reminder"
)

// RetentionDays is how long the app keeps its backups.
const RetentionDays = 7

// Standard are the app's jobs: 00:00 UTC the daily reset (the app's day is the UTC day, so the reset has work when the
// UTC date changes, not at the family's midnight), 02:00 the backup, 07:00 the reminder.
func Standard(d Deps) []Job {
	return []Job{
		{Name: DailyResetName, Hour: 0, UTC: true, Run: d.DailyReset},
		{Name: BackupName, Hour: 2, Run: d.Backup},
		{Name: ReminderName, Hour: 7, Run: d.Reminder},
	}
}

// DailyReset makes the day's task instances (and ends the streaks of those who missed a day) if that was not done on
// this UTC day. It runs at 00:00 UTC, not at local midnight. No push goes out with it (the reminder is the
// 07:00 job: at midnight a push reached everyone asleep).
func (d Deps) DailyReset(ctx context.Context) error {
	slog.Info("Daily reset (00:00 UTC): running...")
	count, err := schedule.ResetIfNeeded(ctx, d.DB, d.Clock.Now())
	if err != nil {
		return fmt.Errorf("Daily reset failed: %w", err)
	}
	if count > 0 {
		slog.Info("Daily reset (00:00 UTC): generated task instances", "count", count)
	} else {
		slog.Info("Daily reset (00:00 UTC): no new instances needed")
	}
	return nil
}

// Backup copies the database to the backups folder and deletes the copies older than a week.
func (d Deps) Backup(context.Context) error {
	return RunBackup(d.Backups)
}

// RunBackup is the backup job's work, also the manual backup's (POST /backups/run).
func RunBackup(m *backup.Manager) error {
	slog.Info("Running scheduled backup...")
	if m == nil {
		return fmt.Errorf("Backup job failed: backups are not set up")
	}
	path, err := m.Create()
	if err != nil {
		return fmt.Errorf("Backup job failed: %w", err)
	}
	slog.Info("Backup created", "path", path)
	deleted, err := m.Cleanup(RetentionDays)
	if err != nil {
		return fmt.Errorf("Backup job failed: %w", err)
	}
	if len(deleted) > 0 {
		slog.Info("Cleaned up old backups", "count", len(deleted))
	}
	return nil
}

// Reminder tells every active person with notifications on who still has a daily task PENDING at this moment: by
// push ("Your Daily Chores Await!") when push is on, and by mail, with the tasks' names, when mails are on and the
// person has an address. Push and mail do not depend on each other; the mails go out in the background.
func (d Deps) Reminder(ctx context.Context) error {
	pushOn := d.Push != nil && d.Push.Enabled()
	if !pushOn && !d.Mail.Configured() {
		slog.Info("Reminder: push and mail are off, nobody is told")
		return nil
	}
	people, err := notifications.PendingDailyUsers(ctx, d.DB, d.Clock.Now())
	if err != nil {
		return fmt.Errorf("Reminder job failed: %w", err)
	}
	if pushOn {
		for _, person := range people {
			// A failed push to one person doesn't keep the others from theirs
			if err := d.Push.SendToUser(ctx, person.ID, "Your Daily Chores Await!",
				"Hi "+person.Nickname+", you have uncompleted daily chores waiting for you."); err != nil {
				slog.Error("Reminder: Failed to send push", "nickname", person.Nickname, "error", err)
			}
		}
	}
	if d.Mail.Configured() {
		d.mailReminders(ctx, people)
	}
	slog.Info("Reminder: told people about their daily chores", "count", len(people))
	return nil
}

// mailReminders queues the reminder mail for those of the people who have an address. A failure for one person is
// logged (no address in it) and doesn't keep the others from theirs.
func (d Deps) mailReminders(ctx context.Context, people []q.User) {
	family, err := notifications.FamilyLanguage(ctx, d.DB.Q)
	if err != nil {
		slog.Error("Reminder: could not read the family language", "error", err)
	}
	now := d.Clock.Now()
	for _, person := range people {
		if !person.Email.Valid || person.Email.String == "" {
			continue
		}
		tasks, err := notifications.PendingDailyTaskNames(ctx, d.DB, person.ID, now)
		if err != nil {
			slog.Error("Reminder: could not read the tasks for a mail", "nickname", person.Nickname, "error", err)
			continue
		}
		if len(tasks) == 0 {
			continue
		}
		subject, text := mails.Reminder(mails.Lang(person.PreferredLanguage, family), person.Nickname, tasks, d.AppURL)
		d.Mail.Queue(person.Email.String, subject, text, d.AppURL, "Reminder")
	}
}
