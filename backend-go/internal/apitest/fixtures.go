package apitest

import (
	"database/sql"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
)

// Rows the way Python's tests add them through the ORM: straight into the tables, no hub and no request.

// Task is a row of tasks. Zero values are Python's test defaults: description "D", schedule "daily".
type Task struct {
	Name           string
	Description    string
	BasePoints     int64
	RoleID         int64 // 0: the task is for everyone
	ScheduleType   string
	DefaultDueTime string
	MinDays        int64 // 0: NULL
	MaxDays        int64 // 0: NULL
	RequiresPhoto  bool
}

// RoleID is the id of the role named (the roles are seeded: Admin 1, Contributor 2, Teenager 3, Child 4).
func (s *Server) RoleID(name string) int64 {
	s.t.Helper()
	var id int64
	if err := s.DB.Conn.QueryRow("SELECT id FROM roles WHERE name = ?", name).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// Exec runs a statement on the database (a Python test's session.execute).
func (s *Server) Exec(query string, args ...any) {
	s.t.Helper()
	if _, err := s.DB.Conn.Exec(query, args...); err != nil {
		s.t.Fatal(err)
	}
}

// InsertUser adds an active person with a role, without the hub (Python's models.User(nickname=..., role_id=...)).
func (s *Server) InsertUser(nickname, role string) int64 {
	s.t.Helper()
	res, err := s.DB.Conn.Exec(`INSERT INTO users (role_id, nickname, current_points, lifetime_points, current_streak,
		notifications_enabled, is_active) VALUES (?, ?, 0, 0, 0, 1, 1)`, s.RoleID(role), nickname)
	if err != nil {
		s.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// InsertTask adds a task row and returns its id.
func (s *Server) InsertTask(task Task) int64 {
	s.t.Helper()
	if task.Description == "" {
		task.Description = "D"
	}
	if task.ScheduleType == "" {
		task.ScheduleType = "daily"
	}
	nullable := func(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: n != 0} }
	res, err := s.DB.Conn.Exec(`INSERT INTO tasks (name, description, base_points, assigned_role_id, schedule_type,
		default_due_time, recurrence_min_days, recurrence_max_days, requires_photo_verification)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, task.Name, task.Description, task.BasePoints, nullable(task.RoleID),
		task.ScheduleType, task.DefaultDueTime, nullable(task.MinDays), nullable(task.MaxDays), task.RequiresPhoto)
	if err != nil {
		s.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// InsertInstance adds a task instance due at due with the status and returns its id.
func (s *Server) InsertInstance(taskID, userID int64, due time.Time, status string) int64 {
	s.t.Helper()
	res, err := s.DB.Conn.Exec(`INSERT INTO task_instances (task_id, user_id, due_time, status) VALUES (?, ?, ?, ?)`,
		taskID, userID, stored.Time{Time: due}, status)
	if err != nil {
		s.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

// Count is the number of rows a query counts.
func (s *Server) Count(query string, args ...any) int {
	s.t.Helper()
	var n int
	if err := s.DB.Conn.QueryRow(query, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

// T is the test the server belongs to.
func (s *Server) T() *testing.T { return s.t }
