// Package notifications is the in-app notifications, the push subscriptions and what the reminder needs to know about
// who to tell (Python's services/notifications.py and routers/notifications.py).
package notifications

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
	"github.com/frankandreas/family-chore/backend-go/internal/settings"
)

// Create writes a notification (unread, created now). data is the optional JSON text of the notification.
func Create(ctx context.Context, tx *db.Queries, user int64, typ, title, message string, data *string, now time.Time) error {
	params := q.InsertNotificationParams{
		UserID: user, Type: typ, Title: title, Message: message, CreatedAt: stored.Time{Time: now},
	}
	if data != nil {
		params.Data = sql.NullString{String: *data, Valid: true}
	}
	return tx.InsertNotification(ctx, params)
}

// PendingDailyUsers are the active people with notifications on who have a daily task still PENDING that is due today
// (a UTC day, as the rest of the app counts it). No e-mail address is needed.
func PendingDailyUsers(ctx context.Context, d *db.DB, now time.Time) ([]q.User, error) {
	return d.Q.UsersWithPendingDailyTasks(ctx, schedule.StartOfDay(now))
}

// PendingDailyTaskNames are the names of the person's daily tasks still PENDING and due today: the condition
// PendingDailyUsers uses. Ordered by name; a name that two tasks share is listed twice.
func PendingDailyTaskNames(ctx context.Context, d *db.DB, user int64, now time.Time) ([]string, error) {
	return d.Q.PendingDailyTaskNames(ctx, q.PendingDailyTaskNamesParams{UserID: user, Since: schedule.StartOfDay(now)})
}

// FamilyLanguage is the family's default language (system setting default_language), "" when none is set.
func FamilyLanguage(ctx context.Context, tx *db.Queries) (string, error) {
	setting, found, err := settings.Get(ctx, tx, "default_language")
	if err != nil || !found {
		return "", err
	}
	return setting.Value, nil
}

// NotifiableAdmins are the active Admins with notifications on.
func NotifiableAdmins(ctx context.Context, d *db.DB) ([]q.User, error) {
	return d.Q.NotifiableAdmins(ctx)
}

// List is a person's notifications, the newest first.
func List(ctx context.Context, d *db.DB, user, skip, limit int64, unreadOnly bool) ([]q.Notification, error) {
	if unreadOnly {
		return d.Q.ListUnreadNotifications(ctx, q.ListUnreadNotificationsParams{UserID: user, RowLimit: limit, RowOffset: skip})
	}
	return d.Q.ListNotifications(ctx, q.ListNotificationsParams{UserID: user, RowLimit: limit, RowOffset: skip})
}

// MarkRead marks a person's notification read and returns it; found is false when it is not theirs or not there.
func MarkRead(ctx context.Context, tx *db.Queries, id, user int64) (n q.Notification, found bool, err error) {
	n, err = tx.GetNotificationOfUser(ctx, q.GetNotificationOfUserParams{ID: id, UserID: user})
	if errors.Is(err, sql.ErrNoRows) {
		return n, false, nil
	}
	if err != nil {
		return n, false, err
	}
	if err := tx.MarkNotificationRead(ctx, id); err != nil {
		return n, false, err
	}
	n.Read = sql.NullBool{Bool: true, Valid: true}
	return n, true, nil
}

// Subscribe stores a device's subscription for the person. A device that is known already stays one row and goes to
// the person asking (the phone changed hands).
func Subscribe(ctx context.Context, tx *db.Queries, user int64, endpoint, p256dh, auth string, now time.Time) (q.PushSubscription, error) {
	existing, err := tx.GetPushSubscriptionByEndpoint(ctx, endpoint)
	switch {
	case err == nil:
		if existing.UserID != user {
			if err := tx.SetPushSubscriptionUser(ctx, q.SetPushSubscriptionUserParams{UserID: user, ID: existing.ID}); err != nil {
				return existing, err
			}
			existing.UserID = user
		}
		return existing, nil
	case !errors.Is(err, sql.ErrNoRows):
		return existing, err
	}
	return tx.InsertPushSubscription(ctx, q.InsertPushSubscriptionParams{
		UserID: user, Endpoint: endpoint, P256dh: p256dh, Auth: auth, CreatedAt: stored.Time{Time: now},
	})
}
