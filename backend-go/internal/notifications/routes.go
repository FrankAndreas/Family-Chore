package notifications

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
	"github.com/frankandreas/family-chore/backend-go/internal/mails"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
	"github.com/frankandreas/family-chore/backend-go/internal/ratelimit"
)

// testMailsPerDay is the cap on test mails per person and day (the app's UTC day), on top of the rate limit.
const testMailsPerDay = 5

// dailyCap counts test mails per person and day, in memory (a restart resets it).
type dailyCap struct {
	mu   sync.Mutex
	day  string
	sent map[int64]int
}

// allow counts one test mail of the person and says whether it is within the cap.
func (c *dailyCap) allow(user int64, now time.Time) bool {
	day := now.UTC().Format("2006-01-02")
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.day != day {
		c.day, c.sent = day, map[int64]int{}
	}
	if c.sent[user] >= testMailsPerDay {
		return false
	}
	c.sent[user]++
	return true
}

// Deps is what the routes need.
type Deps struct {
	DB    *db.DB
	Auth  *auth.Auth
	Clock clock.Clock
	// Push is the sender (nil: push is off); PublicKey is VAPID_PUBLIC_KEY, answered only while push is on.
	Push      push.Sender
	PublicKey string
	// Mail sends the mails (nil: mails are off).
	Mail *mailer.Mailer
	// Limiter is the 20 a minute per client and path (nil: none, TESTING=True), shared with the photo upload.
	Limiter *ratelimit.Limiter
	// AppURL is the public link of the app, for the mails (may be empty).
	AppURL string
}

// Notification is a notification as it is answered.
type Notification struct {
	Type      string  `json:"type"`
	Title     string  `json:"title"`
	Message   string  `json:"message"`
	Data      *string `json:"data" nullable:"true"`
	ID        int64   `json:"id"`
	UserID    int64   `json:"user_id"`
	Read      bool    `json:"read" default:"false"`
	CreatedAt string  `json:"created_at" format:"date-time"`
}

// Of is the row as it is answered.
func Of(n q.Notification) Notification {
	out := Notification{
		Type: n.Type, Title: n.Title, Message: n.Message, ID: n.ID, UserID: n.UserID, Read: n.Read.Bool,
		CreatedAt: n.CreatedAt.ISO(),
	}
	if n.Data.Valid {
		out.Data = &n.Data.String
	}
	return out
}

// PushSubscription is a subscription as it is answered.
type PushSubscription struct {
	Endpoint  string `json:"endpoint" doc:"The endpoint URL of the push service"`
	P256dh    string `json:"p256dh" doc:"The P-256 elliptic curve Diffie-Hellman public key"`
	Auth      string `json:"auth" doc:"The authentication secret"`
	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	CreatedAt string `json:"created_at" format:"date-time"`
}

// PushSubscriptionCreate is the body of a subscription.
type PushSubscriptionCreate struct {
	Endpoint string `json:"endpoint" doc:"The endpoint URL of the push service"`
	P256dh   string `json:"p256dh" doc:"The P-256 elliptic curve Diffie-Hellman public key"`
	Auth     string `json:"auth" doc:"The authentication secret"`
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"notifications"}
	testMails := &dailyCap{}

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_mail_status", Method: http.MethodGet, Path: "/notifications/mail/status", Tags: tags,
		Summary: "Get Mail Status", Description: "Whether mails can be sent: the Resend key and the sender are set.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Configured bool `json:"configured"`
		}
	}, error) {
		out := &struct {
			Body struct {
				Configured bool `json:"configured"`
			}
		}{}
		out.Body.Configured = d.Mail.Configured()
		return out, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "send_test_mail", Method: http.MethodPost, Path: "/notifications/mail/test", Tags: tags,
		Summary:     "Send Test Mail",
		Description: "Send a test mail to the caller's own address (20 a minute per client, 5 a day per person).",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Message string `json:"message"`
		}
	}, error) {
		if err := d.Limiter.Check(auth.Request(ctx)); err != nil {
			return nil, err
		}
		if !d.Mail.Configured() {
			return nil, apierr.New(http.StatusBadRequest, "Mails are not set up on this server", nil)
		}
		// The address is read again: the login may be a little older than a change made on another page
		me, err := d.DB.Q.GetUser(ctx, auth.User(ctx).ID)
		if err != nil {
			return nil, err
		}
		if !me.Email.Valid || me.Email.String == "" {
			return nil, apierr.New(http.StatusBadRequest, "You have no e-mail address", nil)
		}
		// A failed language read is the German default, as in the reminder job
		family, err := FamilyLanguage(ctx, d.DB.Q)
		if err != nil {
			slog.Warn("Could not read the family language for the test mail", "kind", fmt.Sprintf("%T", err))
			family = ""
		}
		subject, text := mails.Test(mails.Lang(me.PreferredLanguage, family))
		if !testMails.allow(me.ID, d.Clock.Now()) {
			return nil, apierr.New(http.StatusTooManyRequests, "Too many test mails today", nil)
		}
		// The answer is the real result: this one mail is waited for (the mailer's timeout bounds it). Neither the
		// address, the key nor Resend's answer is in the detail.
		if err := d.Mail.SendNow(me.Email.String, subject, text, d.AppURL, "Test"); err != nil {
			if mailer.Refused(err) {
				return nil, apierr.New(http.StatusBadGateway, "The mail service refused the test mail", nil)
			}
			return nil, apierr.New(http.StatusBadGateway, "The mail service could not be reached", nil)
		}
		out := &struct {
			Body struct {
				Message string `json:"message"`
			}
		}{}
		out.Body.Message = "Test mail sent"
		return out, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_vapid_public_key", Method: http.MethodGet, Path: "/notifications/push/vapid-public-key", Tags: tags,
		Summary: "Get Vapid Public Key", Description: "Return the VAPID public key for frontend subscription.",
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			PublicKey string `json:"public_key"`
		}
	}, error) {
		out := &struct {
			Body struct {
				PublicKey string `json:"public_key"`
			}
		}{}
		// Empty without push: the Settings page shows push as not set up on this server
		if d.Push != nil && d.Push.Enabled() {
			out.Body.PublicKey = d.PublicKey
		}
		return out, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "subscribe_push", Method: http.MethodPost, Path: "/notifications/push/subscribe", Tags: tags,
		Summary: "Subscribe Push", Description: "Save a user's push subscription.",
	}, func(ctx context.Context, in *struct{ Body PushSubscriptionCreate }) (*struct{ Body PushSubscription }, error) {
		var sub q.PushSubscription
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			sub, err = Subscribe(ctx, tx, auth.User(ctx).ID, in.Body.Endpoint, in.Body.P256dh, in.Body.Auth, d.Clock.Now())
			return err
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body PushSubscription }{PushSubscription{
			Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth, ID: sub.ID, UserID: sub.UserID,
			CreatedAt: sub.CreatedAt.ISO(),
		}}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "unsubscribe_push", Method: http.MethodDelete, Path: "/notifications/push/unsubscribe", Tags: tags,
		Summary: "Unsubscribe Push", Description: "Remove a user's push subscription (only their own).",
	}, func(ctx context.Context, in *struct {
		Body struct {
			Endpoint string `json:"endpoint"`
		}
	}) (*struct {
		Body struct {
			Success bool `json:"success"`
		}
	}, error) {
		var removed int64
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			removed, err = tx.DeletePushSubscriptionOfUser(ctx, q.DeletePushSubscriptionOfUserParams{
				Endpoint: in.Body.Endpoint, UserID: auth.User(ctx).ID,
			})
			return err
		})
		if err != nil {
			return nil, err
		}
		if removed == 0 {
			return nil, apierr.New(http.StatusNotFound, "Subscription not found", nil)
		}
		out := &struct {
			Body struct {
				Success bool `json:"success"`
			}
		}{}
		out.Body.Success = true
		return out, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_user_notifications", Method: http.MethodGet, Path: "/notifications/{user_id}", Tags: tags,
		Summary: "Read User Notifications", Description: "Get notifications for a user (own data or admin).",
	}, func(ctx context.Context, in *struct {
		UserID     int64 `path:"user_id"`
		Skip       int64 `query:"skip" default:"0"`
		Limit      int64 `query:"limit" default:"50"`
		UnreadOnly bool  `query:"unread_only" default:"false"`
	}) (*struct{ Body []Notification }, error) {
		if auth.User(ctx).ID != in.UserID && !auth.IsAdmin(ctx) {
			return nil, apierr.New(http.StatusForbidden, "Not authorized", nil)
		}
		rows, err := List(ctx, d.DB, in.UserID, in.Skip, in.Limit, in.UnreadOnly)
		if err != nil {
			return nil, err
		}
		out := make([]Notification, 0, len(rows))
		for _, row := range rows {
			out = append(out, Of(row))
		}
		return &struct{ Body []Notification }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "mark_notification_read", Method: http.MethodPost, Path: "/notifications/{notification_id}/read",
		Tags: tags, Summary: "Mark Notification Read",
		Description: "Mark a notification as read (uses JWT-derived user identity).",
	}, func(ctx context.Context, in *struct {
		NotificationID int64 `path:"notification_id"`
	}) (*struct{ Body Notification }, error) {
		var n q.Notification
		var found bool
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			n, found, err = MarkRead(ctx, tx, in.NotificationID, auth.User(ctx).ID)
			return err
		})
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, apierr.New(http.StatusNotFound, "Notification not found", nil)
		}
		return &struct{ Body Notification }{Of(n)}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "mark_all_read", Method: http.MethodPost, Path: "/notifications/read-all", Tags: tags,
		Summary: "Mark All Read", Description: "Mark all notifications for the current user as read.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body bool }, error) {
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			return tx.MarkAllNotificationsRead(ctx, auth.User(ctx).ID)
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body bool }{true}, nil
	})
}
