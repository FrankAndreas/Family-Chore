// Package users has the routes about the family's people: who is logged in, the lists, what a parent changes about a
// person here, deleting the data of someone the hub removed, and penalties (Python's routers/users.py and
// services/users.py). Name, login and parent/child come from the family hub.
package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
	"github.com/frankandreas/family-chore/backend-go/internal/schemas"
)

// Deps is what the routes need.
type Deps struct {
	DB   *db.DB
	Auth *auth.Auth
	Hub  *hub.Client
	// Clock is the app's time.
	Clock clock.Clock
	// Events broadcasts the live updates (nil: nobody listens), Push sends notifications (nil: push is off).
	Events events.Broker
	Push   push.Sender
}

// UserUpdate is what a parent (or the person) changes here: the e-mail address, notifications, and a child's game
// role. A key the body leaves out is left alone; email may be null to clear it.
type UserUpdate struct {
	Nickname             *string `json:"nickname,omitempty"`
	RoleID               *int64  `json:"role_id,omitempty"`
	Email                *string `json:"email,omitempty" nullable:"true"`
	NotificationsEnabled *bool   `json:"notifications_enabled,omitempty"`

	emailSet bool
}

// UnmarshalJSON notes whether the body had an email key: an explicit null clears the address, a missing key doesn't
// touch it (pydantic's exclude_unset).
func (u *UserUpdate) UnmarshalJSON(body []byte) error {
	type plain UserUpdate
	if err := json.Unmarshal(body, (*plain)(u)); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return err
	}
	_, u.emailSet = keys["email"]
	return nil
}

// HubLink is where browsers log in and out.
type HubLink struct {
	LoginURL  string `json:"login_url"`
	LogoutURL string `json:"logout_url"`
}

// PenaltyRequest is the body of a penalty.
type PenaltyRequest struct {
	Points int64  `json:"points" minimum:"1" doc:"Points to deduct (must be positive integer)"`
	Reason string `json:"reason" minLength:"1" maxLength:"500" doc:"Reason for penalty"`
}

// PenaltyResponse is the answer to a penalty.
type PenaltyResponse struct {
	Success         bool  `json:"success"`
	TransactionID   int64 `json:"transaction_id"`
	PointsDeducted  int64 `json:"points_deducted"`
	RemainingPoints int64 `json:"remaining_points"`
}

type pageParams struct {
	Skip  int64 `query:"skip" default:"0"`
	Limit int64 `query:"limit" default:"100"`
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"Users"}

	huma.Register(api, huma.Operation{
		OperationID: "hub_link", Method: http.MethodGet, Path: "/hub", Tags: tags,
		Summary: "Hub Link",
		Description: "Where browsers log in (the family hub's address at home) and out: at home the hub's logout page, " +
			"which ends the login for every app; from outside Cloudflare Access's logout (spec 2026-10-30).",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body HubLink }, error) {
		out := HubLink{LoginURL: d.Hub.PublicURL(), LogoutURL: d.Hub.PublicURL() + "/logout"}
		if auth.IsOutside(auth.Request(ctx)) {
			out.LogoutURL = "/cdn-cgi/access/logout"
		}
		return &struct{ Body HubLink }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_me", Method: http.MethodGet, Path: "/users/me", Tags: tags, Summary: "Read Me",
		Description: "Who is logged in (the family hub's login).",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body schemas.User }, error) {
		who := auth.Who(ctx)
		return &struct{ Body schemas.User }{schemas.UserOf(who.User, who.Role, d.Auth.People.EmailFromHub(who.User.ID))}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_users", Method: http.MethodGet, Path: "/users/", Tags: tags, Summary: "Read Users",
	}, func(ctx context.Context, in *pageParams) (*struct{ Body []schemas.UserPublic }, error) {
		rows, err := d.DB.Q.ListActiveUsers(ctx, q.ListActiveUsersParams{Limit: in.Limit, Offset: in.Skip})
		if err != nil {
			return nil, err
		}
		out := make([]schemas.UserPublic, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.PublicOf(row.User, row.Role))
		}
		return &struct{ Body []schemas.UserPublic }{out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "read_users_admin", Method: http.MethodGet, Path: "/users/admin", Tags: tags,
		Summary: "Read Users Admin", Description: "Admin-only: returns full user list including email addresses.",
	}, func(ctx context.Context, in *pageParams) (*struct{ Body []schemas.User }, error) {
		if err := d.askTheHub(ctx); err != nil {
			return nil, err
		}
		rows, err := d.DB.Q.ListActiveUsers(ctx, q.ListActiveUsersParams{Limit: in.Limit, Offset: in.Skip})
		if err != nil {
			return nil, err
		}
		out := make([]schemas.User, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.UserOf(row.User, row.Role, d.Auth.People.EmailFromHub(row.User.ID)))
		}
		return &struct{ Body []schemas.User }{out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "read_removed_users", Method: http.MethodGet, Path: "/users/removed", Tags: tags,
		Summary:     "Read Removed Users",
		Description: "Admin-only: people the family hub no longer lists, hidden with their points until deleted here.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body []schemas.User }, error) {
		if err := d.askTheHub(ctx); err != nil {
			return nil, err
		}
		rows, err := d.DB.Q.ListRemovedUsers(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]schemas.User, 0, len(rows))
		for _, row := range rows {
			out = append(out, schemas.UserOf(row.User, row.Role, d.Auth.People.EmailFromHub(row.User.ID)))
		}
		return &struct{ Body []schemas.User }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "update_user", Method: http.MethodPut, Path: "/users/{user_id}", Tags: tags,
		Summary: "Update User",
		Description: "Update what only this app knows about a person: e-mail, notifications, and a child's game role. " +
			"The name and whether someone is a parent (Admin) come from the family hub.",
	}, func(ctx context.Context, in *struct {
		UserID int64 `path:"user_id"`
		Body   UserUpdate
	}) (*struct{ Body schemas.User }, error) {
		return d.update(ctx, in.UserID, in.Body)
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "delete_user", Method: http.MethodDelete, Path: "/users/{user_id}", Tags: tags,
		Summary:     "Delete User",
		Description: "Admin only: deletes the points and history of someone the family hub no longer lists.",
	}, func(ctx context.Context, in *struct {
		UserID int64 `path:"user_id"`
	}) (*struct{ Body map[string]bool }, error) {
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			target, err := tx.GetUser(ctx, in.UserID)
			if errors.Is(err, sql.ErrNoRows) {
				return apierr.New(http.StatusNotFound, "User not found", nil)
			}
			if err != nil {
				return err
			}
			// Only people the hub no longer lists: an active family member's data is never deleted by mistake
			if target.IsActive {
				return apierr.New(http.StatusConflict, "still_in_hub", nil)
			}
			return deleteUser(ctx, tx, target.ID)
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body map[string]bool }{map[string]bool{"success": true}}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "penalize_user", Method: http.MethodPost, Path: "/users/{user_id}/penalize", Tags: tags,
		Summary: "Penalize User", Description: "Admin endpoint to deduct points from a user.",
	}, func(ctx context.Context, in *struct {
		UserID int64 `path:"user_id"`
		Body   PenaltyRequest
	}) (*struct{ Body PenaltyResponse }, error) {
		out, err := d.penalize(ctx, in.UserID, in.Body)
		if err != nil {
			return nil, err
		}
		return &struct{ Body PenaltyResponse }{out}, nil
	})
}

// askTheHub refreshes the people from the hub with the request's login: the people lists show the hub's current state,
// not the one of up to a minute ago.
func (d Deps) askTheHub(ctx context.Context) error {
	login, _ := auth.RequestLogin(auth.Request(ctx))
	if login == nil {
		return nil
	}
	if _, err := d.Auth.People.Refresh(ctx, *login, true); errors.Is(err, hub.ErrUnavailable) {
		return apierr.New(http.StatusServiceUnavailable, "hub_unavailable", nil)
	} else {
		return err
	}
}

// specialUse are the names email-validator refuses as the part after the @ (its SPECIAL_USE_DOMAIN_NAMES, version 2.x),
// themselves and everything below them.
var specialUse = []string{"arpa", "invalid", "local", "localhost", "onion", "test"}

// localPart is what email-validator takes before the @ (no quoted form): letters, digits and these signs.
var localPart = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+/=?^_`{|}~.-]+$")

var (
	// domainLabel is a part of a domain: letters, digits and hyphens, not beginning or ending with a hyphen.
	domainLabel = regexp.MustCompile(`^[A-Za-z0-9\p{L}](?:[A-Za-z0-9\p{L}-]*[A-Za-z0-9\p{L}])?$`)
	allDigits   = regexp.MustCompile(`^[0-9]+$`)
)

// emailOf is the address pydantic's EmailStr keeps (email-validator without the deliverability check): the address
// part, its domain in lower case; a domain needs a period and may not be a special-use name; no quoted local part.
// The error is the text of its 422.
func emailOf(raw string) (string, error) {
	addr, err := mail.ParseAddress(raw)
	if err != nil {
		return "", errors.New("value is not a valid email address: " + err.Error())
	}
	local, domain, found := strings.Cut(addr.Address, "@")
	if !found || strings.Contains(domain, "@") {
		return "", errors.New("value is not a valid email address: The part after the @-sign contains invalid characters: '@'.")
	}
	if !localPart.MatchString(local) || strings.Contains(local, "..") {
		return "", errors.New("value is not a valid email address: The email address contains invalid characters before the @-sign.")
	}
	domain = strings.ToLower(domain)
	if !strings.Contains(domain, ".") {
		return "", errors.New("value is not a valid email address: The part after the @-sign is not valid. It should have a period.")
	}
	labels := strings.Split(domain, ".")
	for _, label := range labels {
		if !domainLabel.MatchString(label) {
			return "", errors.New("value is not a valid email address: The part after the @-sign contains invalid characters.")
		}
	}
	if allDigits.MatchString(labels[len(labels)-1]) {
		return "", errors.New("value is not a valid email address: The part after the @-sign is not valid. It is not within a valid top-level domain.")
	}
	for _, name := range specialUse {
		if domain == name || strings.HasSuffix(domain, "."+name) {
			return "", errors.New("value is not a valid email address: The part after the @-sign is a special-use or reserved name that cannot be used with email.")
		}
	}
	return local + "@" + domain, nil
}

func (d Deps) update(ctx context.Context, userID int64, body UserUpdate) (*struct{ Body schemas.User }, error) {
	current := auth.Who(ctx)
	// The body is validated before the handler's own refusals (FastAPI)
	// An address the hub gave is not changed here: the key is ignored
	fromHub := d.Auth.People.EmailFromHub(userID)
	if fromHub {
		body.emailSet = false
	}
	var email sql.NullString
	if body.emailSet && body.Email != nil {
		address, err := emailOf(*body.Email)
		if err != nil {
			return nil, apierr.Invalid(err.Error(), "body", "email")
		}
		email = sql.NullString{String: address, Valid: true}
	}
	// Only an Admin or the person themselves can update their profile
	if current.User.ID != userID && !current.Admin {
		return nil, apierr.New(http.StatusForbidden, "Not authorized", nil)
	}
	var out schemas.User
	err := d.DB.Tx(ctx, func(tx *db.Queries) error {
		target, err := tx.GetUserWithRole(ctx, userID)
		if errors.Is(err, sql.ErrNoRows) {
			return apierr.New(http.StatusNotFound, "User not found", nil)
		}
		if err != nil {
			return err
		}
		if body.Nickname != nil && *body.Nickname != target.User.Nickname {
			return apierr.New(http.StatusBadRequest, "name_from_hub", nil)
		}
		roleID := target.User.RoleID
		role := target.Role
		if body.RoleID != nil && *body.RoleID != target.User.RoleID {
			// Role updates are Admin-only, and only a child's game role: parents are Admin through the hub
			if !current.Admin {
				return apierr.New(http.StatusForbidden, "Only Admins can change roles", nil)
			}
			if target.Role.Name == auth.AdminRoleName {
				return apierr.New(http.StatusBadRequest, "role_from_hub", nil)
			}
			newRole, err := tx.GetRole(ctx, *body.RoleID)
			if errors.Is(err, sql.ErrNoRows) {
				return apierr.New(http.StatusNotFound, "Role not found", nil)
			}
			if err != nil {
				return err
			}
			if newRole.Name == auth.AdminRoleName {
				return apierr.New(http.StatusBadRequest, "admin_from_hub", nil)
			}
			roleID, role = newRole.ID, newRole
		}
		user := target.User
		user.RoleID = roleID
		if body.emailSet {
			user.Email = email
		}
		if body.NotificationsEnabled != nil {
			user.NotificationsEnabled = sql.NullBool{Bool: *body.NotificationsEnabled, Valid: true}
		}
		err = tx.UpdateUserProfile(ctx, q.UpdateUserProfileParams{
			Nickname: user.Nickname, RoleID: user.RoleID, Email: user.Email,
			NotificationsEnabled: user.NotificationsEnabled, ID: user.ID,
		})
		out = schemas.UserOf(user, role, fromHub)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &struct{ Body schemas.User }{out}, nil
}

// deleteUser deletes a person and everything that points at them, in the order the foreign keys allow.
func deleteUser(ctx context.Context, tx *db.Queries, id int64) error {
	for _, step := range []func(context.Context, int64) error{
		// What history keeps pointing at their task instances stays, without the pointer
		tx.DetachTransactionsOfUsersInstances, tx.DeleteTransactionsOfUser, tx.DeleteTaskInstancesOfUser,
		tx.DeleteNotificationsOfUser, tx.DeletePushSubscriptionsOfUser, tx.DeleteUser,
	} {
		if err := step(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// penalize deducts points from a person and writes the PENALTY transaction (Python's apply_penalty), then tells them:
// a notification, a push and the live events.
func (d Deps) penalize(ctx context.Context, userID int64, penalty PenaltyRequest) (PenaltyResponse, error) {
	slog.Info("Penalizing user", "user", userID, "points", penalty.Points, "reason", penalty.Reason)
	now := stored.Time{Time: d.Clock.Now()}
	var out PenaltyResponse
	message := "You lost " + strconv.FormatInt(penalty.Points, 10) + " points. Reason: " + penalty.Reason
	err := d.DB.Tx(ctx, func(tx *db.Queries) error {
		user, err := tx.GetUser(ctx, userID)
		if errors.Is(err, sql.ErrNoRows) {
			return apierr.NewDomain(http.StatusNotFound, "User not found")
		}
		if err != nil {
			return err
		}
		remaining := max(user.CurrentPoints-penalty.Points, 0)
		if err := tx.SetUserPoints(ctx, q.SetUserPointsParams{CurrentPoints: remaining, ID: user.ID}); err != nil {
			return err
		}
		id, err := tx.InsertTransaction(ctx, q.InsertTransactionParams{
			UserID: user.ID, Type: "PENALTY", BasePointsValue: penalty.Points, MultiplierUsed: 1.0,
			AwardedPoints: -penalty.Points, Description: sql.NullString{String: penalty.Reason, Valid: true},
			Timestamp: now,
		})
		if err != nil {
			return err
		}
		out = PenaltyResponse{
			Success: true, TransactionID: id, PointsDeducted: penalty.Points, RemainingPoints: remaining,
		}
		// Notify the user in-app
		return tx.InsertNotification(ctx, q.InsertNotificationParams{
			UserID: user.ID, Type: "SYSTEM", Title: "Points Deducted", Message: message, CreatedAt: now,
		})
	})
	if err != nil {
		return PenaltyResponse{}, err
	}
	// Push notification, beside the request: a slow push service must not hold the answer
	push.Later(ctx, d.Push, push.Message{User: userID, Title: "Points Deducted", Body: message})
	// Broadcast the live events
	if d.Events != nil {
		d.Events.Broadcast(map[string]any{"type": "user_penalized", "data": map[string]any{
			"user_id": userID, "points_deducted": out.PointsDeducted, "remaining_points": out.RemainingPoints,
			"reason": penalty.Reason,
		}})
		d.Events.Broadcast(map[string]any{"type": "notification", "data": map[string]any{"user_id": userID}})
	}
	return out, nil
}
