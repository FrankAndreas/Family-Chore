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
	// EmailFromHub: the address comes from the family hub, so it can't be changed here
	EmailFromHub bool   `json:"email_from_hub"`
	Theme        string `json:"theme"`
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
		day := u.LastTaskDate.V.String()
		out.LastTaskDate = &day
	}
	return out
}

// UserOf is the person with their e-mail address (and whether the hub gave it) and look.
func UserOf(u db.User, r q.Role, emailFromHub bool) User {
	out := User{UserPublic: PublicOf(u, r), Theme: u.Theme.String, Email: str(u.Email), EmailFromHub: emailFromHub}
	if out.Theme == "" {
		out.Theme = DefaultTheme
	}
	return out
}

// Task is a chore template as it is answered.
type Task struct {
	Name                      string `json:"name"`
	Description               string `json:"description"`
	BasePoints                int64  `json:"base_points"`
	AssignedRoleID            *int64 `json:"assigned_role_id" nullable:"true"`
	ScheduleType              string `json:"schedule_type"`
	DefaultDueTime            string `json:"default_due_time"`
	RecurrenceMinDays         *int64 `json:"recurrence_min_days" nullable:"true"`
	RecurrenceMaxDays         *int64 `json:"recurrence_max_days" nullable:"true"`
	RequiresPhotoVerification bool   `json:"requires_photo_verification"`
	ID                        int64  `json:"id"`
}

// TaskInstance is one person's turn at a task, with the task and the person's public part (never the e-mail address).
type TaskInstance struct {
	TaskID             int64       `json:"task_id"`
	UserID             int64       `json:"user_id"`
	DueTime            string      `json:"due_time" format:"date-time"`
	Status             string      `json:"status"`
	ID                 int64       `json:"id"`
	CompletedAt        *string     `json:"completed_at" nullable:"true" format:"date-time"`
	CompletionPhotoURL *string     `json:"completion_photo_url" nullable:"true"`
	Task               *Task       `json:"task"`
	User               *UserPublic `json:"user"`
}

func nullInt(n sql.NullInt64) *int64 {
	if n.Valid {
		return &n.Int64
	}
	return nil
}

// TaskOf is the task as it is answered.
func TaskOf(t q.Task) Task {
	return Task{
		Name: t.Name, Description: t.Description, BasePoints: t.BasePoints, AssignedRoleID: nullInt(t.AssignedRoleID),
		ScheduleType: t.ScheduleType, DefaultDueTime: t.DefaultDueTime, RecurrenceMinDays: nullInt(t.RecurrenceMinDays),
		RecurrenceMaxDays: nullInt(t.RecurrenceMaxDays), RequiresPhotoVerification: t.RequiresPhotoVerification.Valid && t.RequiresPhotoVerification.Bool,
		ID: t.ID,
	}
}

// InstanceOf is the instance with its task and person.
func InstanceOf(i q.TaskInstance, t q.Task, u db.User, r q.Role) TaskInstance {
	task, user := TaskOf(t), PublicOf(u, r)
	out := TaskInstance{
		TaskID: i.TaskID, UserID: i.UserID, DueTime: i.DueTime.ISO(), Status: i.Status, ID: i.ID,
		CompletionPhotoURL: str(i.CompletionPhotoUrl), Task: &task, User: &user,
	}
	if i.CompletedAt.Valid {
		at := i.CompletedAt.V.ISO()
		out.CompletedAt = &at
	}
	return out
}
