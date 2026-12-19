// Package schemas has the answers of the API that more than one area gives: a role and a person (Python's schemas.py).
package schemas

import (
	"database/sql"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// DefaultTheme is the look of a person the hub sent none for (and of the family dashboard until a parent picks one).
const DefaultTheme = "aurora"

// Role is a game role and the multiplier of its points.
type Role struct {
	Name            string  `json:"name"`
	MultiplierValue float64 `json:"multiplier_value"`
	ID              int64   `json:"id"`
}

// UserPublic is a person as any logged-in family member sees them: no e-mail address.
type UserPublic struct {
	Nickname             string  `json:"nickname"`
	RoleID               int64   `json:"role_id"`
	ID                   int64   `json:"id"`
	CurrentPoints        int64   `json:"current_points"`
	LifetimePoints       int64   `json:"lifetime_points"`
	CurrentGoalRewardID  *int64  `json:"current_goal_reward_id" nullable:"true"`
	PreferredLanguage    *string `json:"preferred_language" nullable:"true"`
	CurrentStreak        int64   `json:"current_streak"`
	Color                *string `json:"color" nullable:"true"`
	LastTaskDate         *string `json:"last_task_date" nullable:"true" format:"date"`
	NotificationsEnabled bool    `json:"notifications_enabled"`
	Role                 Role    `json:"role"`
}

// User is a person as the person themselves or an Admin sees them: with the e-mail address and the look.
type User struct {
	UserPublic
	Email *string `json:"email" nullable:"true"`
	Theme string  `json:"theme"`
}

func str(n sql.NullString) *string {
	if n.Valid {
		return &n.String
	}
	return nil
}

// RoleOf is the role as it is answered.
func RoleOf(r q.Role) Role { return Role{Name: r.Name, MultiplierValue: r.MultiplierValue, ID: r.ID} }

// PublicOf is the person without their e-mail address.
func PublicOf(u db.User, r q.Role) UserPublic {
	out := UserPublic{
		Nickname: u.Nickname, RoleID: u.RoleID, ID: u.ID, CurrentPoints: u.CurrentPoints,
		LifetimePoints: u.LifetimePoints, CurrentStreak: u.CurrentStreak,
		PreferredLanguage: str(u.PreferredLanguage),
		Color:             str(u.Color),
		// A person's notifications are on unless the column says no (Python's default)
		NotificationsEnabled: !u.NotificationsEnabled.Valid || u.NotificationsEnabled.Bool,
		Role:                 RoleOf(r),
	}
	if u.CurrentGoalRewardID.Valid {
		out.CurrentGoalRewardID = &u.CurrentGoalRewardID.Int64
	}
	if u.LastTaskDate.Valid {
		day := u.LastTaskDate.Time.Format("2006-01-02")
		out.LastTaskDate = &day
	}
	return out
}

// UserOf is the person with their e-mail address and look.
func UserOf(u db.User, r q.Role) User {
	out := User{UserPublic: PublicOf(u, r), Theme: u.Theme.String, Email: str(u.Email)}
	if out.Theme == "" {
		out.Theme = DefaultTheme
	}
	return out
}
