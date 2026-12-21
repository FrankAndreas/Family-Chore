package tasks_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/tasks"
)

// Ports of tests/unit/test_crud.py (points, validation), test_crud_tasks.py (update, delete), test_task_review.py,
// test_import_tasks.py and test_family_claim.py. "Now" is the test clock, noon UTC on 2026-12-19.

var now = apitest.Today

func ptr[T any](v T) *T { return &v }

func complete(t *testing.T, s *apitest.Server, instance, user int64, skipOwnership bool) (q.TaskInstance, error) {
	t.Helper()
	var out q.TaskInstance
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		var err error
		out, err = tasks.CompleteInstance(t.Context(), tx, instance, user, skipOwnership, now)
		return err
	})
	return out, err
}

func review(t *testing.T, s *apitest.Server, instance int64, r tasks.Review) (q.TaskInstance, error) {
	t.Helper()
	var out q.TaskInstance
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		var err error
		out, err = tasks.ReviewInstance(t.Context(), tx, instance, r, now)
		return err
	})
	return out, err
}

type pointsRow struct{ Current, Lifetime int64 }

func pointsOf(t *testing.T, s *apitest.Server, user int64) pointsRow {
	t.Helper()
	var p pointsRow
	if err := s.DB.Conn.QueryRow("SELECT current_points, lifetime_points FROM users WHERE id = ?", user).Scan(&p.Current, &p.Lifetime); err != nil {
		t.Fatal(err)
	}
	return p
}

func domainError(t *testing.T, err error, status int, contains string) {
	t.Helper()
	var domain *apierr.Domain
	if !errors.As(err, &domain) {
		t.Fatalf("error = %v, want a domain error", err)
	}
	if domain.Status != status || !strings.Contains(domain.Detail, contains) {
		t.Fatalf("domain error = %d %q, want %d containing %q", domain.Status, domain.Detail, status, contains)
	}
}

// TestPointCalculation (test_crud.py)

func TestCompleteTaskCalculatesPointsCorrectly(t *testing.T) {
	// Points are calculated as base_points * multiplier
	s := apitest.New(t)
	teenager := s.RoleID("Teenager")
	s.Exec("UPDATE roles SET multiplier_value = 1.5 WHERE id = ?", teenager)
	user := s.InsertUser("TestTeen", "Teenager")
	task := s.InsertTask(apitest.Task{Name: "Test Task", Description: "Test", BasePoints: 10, RoleID: teenager, DefaultDueTime: "17:00"})
	instance := s.InsertInstance(task, user, now, "PENDING")

	completed, err := complete(t, s, instance, user, false)
	if err != nil {
		t.Fatal(err)
	}
	if completed.Status != "COMPLETED" {
		t.Fatalf("status = %q", completed.Status)
	}
	if got := pointsOf(t, s, user); got != (pointsRow{20, 20}) { // (10 * 1.5) + 5 daily bonus
		t.Fatalf("points = %+v", got)
	}
}

func TestCompleteTaskCreatesTransaction(t *testing.T) {
	// Completing a task creates a transaction record
	s := apitest.New(t)
	child := s.RoleID("Child")
	user := s.InsertUser("TestChild", "Child")
	task := s.InsertTask(apitest.Task{Name: "Chore", Description: "Test chore", BasePoints: 20, RoleID: child, DefaultDueTime: "18:00"})
	instance := s.InsertInstance(task, user, now, "PENDING")
	if _, err := complete(t, s, instance, user, false); err != nil {
		t.Fatal(err)
	}
	txn, err := s.DB.Q.EarnTransactionOfInstance(t.Context(), sql.NullInt64{Int64: instance, Valid: true})
	if err != nil {
		t.Fatalf("no transaction: %v", err)
	}
	if txn.Type != "EARN" || txn.BasePointsValue != 20 || txn.MultiplierUsed != 1.5 || // Child default
		txn.AwardedPoints != 35 { // (20 * 1.5) + 5 daily bonus
		t.Fatalf("transaction = %+v", txn)
	}
}

func TestCompleteTaskIdempotent(t *testing.T) {
	// Completing an already completed task doesn't award points twice
	s := apitest.New(t)
	admin := s.RoleID("Admin")
	user := s.InsertUser("Admin", "Admin")
	task := s.InsertTask(apitest.Task{Name: "Task", Description: "Test", BasePoints: 10, RoleID: admin, DefaultDueTime: "17:00"})
	instance := s.InsertInstance(task, user, now, "PENDING")
	// Act - complete twice
	for range 2 {
		if _, err := complete(t, s, instance, user, false); err != nil {
			t.Fatal(err)
		}
	}
	// Assert - points only awarded once
	if got := pointsOf(t, s, user); got != (pointsRow{15, 15}) { // (10 * 1.0) + 5 daily bonus
		t.Fatalf("points = %+v", got)
	}
	if n := s.Count("SELECT count(*) FROM transactions WHERE reference_instance_id = ?", instance); n != 1 {
		t.Fatalf("%d transactions", n)
	}
}

// TestInputValidation (test_crud.py)

func createWith(due string, points int64) tasks.TaskCreate {
	return tasks.TaskCreate{
		Name: "Task", Description: "Test", BasePoints: points, AssignedRoleID: ptr(int64(1)),
		ScheduleType: "daily", DefaultDueTime: due,
	}
}

func TestTaskTimeValidation(t *testing.T) {
	// Task time must be in HH:MM format
	valid := createWith("17:00", 10)
	if err := valid.Validate(); err != nil || valid.DefaultDueTime != "17:00" {
		t.Fatalf("valid task: %v", err)
	}
	// Invalid times should raise validation error
	for _, bad := range []string{"25:00", "17:60"} {
		if err := createWith(bad, 10).Validate(); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
}

func TestTaskBasePointsMustBePositive(t *testing.T) {
	// Base points must be greater than 0
	if err := createWith("17:00", 1).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []int64{0, -10, 1001} {
		if err := createWith("17:00", bad).Validate(); err == nil {
			t.Fatalf("%d points were accepted", bad)
		}
	}
}

// task_setup of test_crud_tasks.py
func taskSetup(t *testing.T) (s *apitest.Server, user, role, task int64) {
	s = apitest.New(t)
	role = s.RoleID("Contributor")
	user = s.InsertUser("TaskUser", "Contributor")
	task = s.InsertTask(apitest.Task{Name: "Test Task", Description: "Do something", BasePoints: 100, RoleID: role, DefaultDueTime: "17:00"})
	return
}

func TestUpdateTask(t *testing.T) {
	s, _, _, task := taskSetup(t)
	var updated q.Task
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		var found bool
		var err error
		updated, found, err = tasks.Update(t.Context(), tx, task, tasks.TaskUpdate{Name: ptr("Updated Task"), BasePoints: ptr(int64(150))})
		if !found {
			t.Fatal("task not found")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Updated Task" || updated.BasePoints != 150 || updated.Description != "Do something" { // Unchanged
		t.Fatalf("updated = %+v", updated)
	}
	// Verify persistence
	stored, _ := s.DB.Q.GetTask(t.Context(), task)
	if stored.Name != "Updated Task" {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestUpdateTaskNotFound(t *testing.T) {
	s := apitest.New(t)
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		_, found, err := tasks.Update(t.Context(), tx, 9999, tasks.TaskUpdate{Name: ptr("Ghost")})
		if found {
			t.Fatal("found a task that isn't there")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func deleteTask(t *testing.T, s *apitest.Server, id int64) bool {
	t.Helper()
	var found bool
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		var err error
		found, err = tasks.Delete(t.Context(), tx, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestDeleteTask(t *testing.T) {
	s, user, _, task := taskSetup(t)
	// Create an instance to verify cascade delete
	instance := s.InsertInstance(task, user, now, "PENDING")
	// Delete task
	if !deleteTask(t, s, task) {
		t.Fatal("not deleted")
	}
	// Verify task is gone
	if n := s.Count("SELECT count(*) FROM tasks WHERE id = ?", task); n != 0 {
		t.Fatalf("%d tasks", n)
	}
	// Verify instance is gone (cascade)
	if n := s.Count("SELECT count(*) FROM task_instances WHERE id = ?", instance); n != 0 {
		t.Fatalf("%d instances", n)
	}
}

func TestDeleteTaskNotFound(t *testing.T) {
	s := apitest.New(t)
	if deleteTask(t, s, 9999) {
		t.Fatal("deleted a task that isn't there")
	}
}

func TestDeleteTaskNullsTransactionReferences(t *testing.T) {
	// B2: deleting a task nulls Transaction.reference_instance_id instead of leaving orphaned foreign keys
	s, user, _, task := taskSetup(t)
	instance := s.InsertInstance(task, user, now, "COMPLETED")
	s.Exec(`INSERT INTO transactions (user_id, type, base_points_value, multiplier_used, awarded_points, description,
		reference_instance_id, timestamp) VALUES (?, 'EARN', 100, 1.0, 100, 'Test Task', ?, ?)`, user, instance, "2026-12-19 12:00:00.000000")
	var txnID int64
	if err := s.DB.Conn.QueryRow("SELECT id FROM transactions").Scan(&txnID); err != nil {
		t.Fatal(err)
	}
	// Delete the task - should null-out the transaction reference
	if !deleteTask(t, s, task) {
		t.Fatal("not deleted")
	}
	// Transaction should still exist but with nulled reference
	var reference sql.NullInt64
	var awarded int64
	if err := s.DB.Conn.QueryRow("SELECT reference_instance_id, awarded_points FROM transactions WHERE id = ?", txnID).Scan(&reference, &awarded); err != nil {
		t.Fatalf("the transaction is gone: %v", err)
	}
	if reference.Valid || awarded != 100 {
		t.Fatalf("reference = %v, awarded = %d", reference, awarded)
	}
}

// test_task_review.py: the photo-review state machine

// photo_setup: a Child, a photo-verification task and a PENDING instance
func photoSetup(t *testing.T) (s *apitest.Server, user, instance int64) {
	s = apitest.New(t)
	user = s.InsertUser("PhotoKid", "Child")
	task := s.InsertTask(apitest.Task{
		Name: "CleanRoom", Description: "Clean your room and take a photo", BasePoints: 20, RoleID: s.RoleID("Child"),
		DefaultDueTime: "18:00", RequiresPhoto: true,
	})
	return s, user, s.InsertInstance(task, user, now, "PENDING")
}

func TestCompletePhotoTaskWithoutPhotoRaises(t *testing.T) {
	// Completing a photo-verification task without uploading a photo must raise
	s, user, instance := photoSetup(t)
	_, err := complete(t, s, instance, user, false)
	domainError(t, err, http.StatusBadRequest, "Photo upload required")
}

func TestCompletePhotoTaskWithPhotoGoesToInReview(t *testing.T) {
	// After uploading a photo, completing the task sets status to IN_REVIEW, no points
	s, user, instance := photoSetup(t)
	s.Exec("UPDATE task_instances SET completion_photo_url = '/uploads/fake.webp' WHERE id = ?", instance)
	result, err := complete(t, s, instance, user, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "IN_REVIEW" {
		t.Fatalf("status = %q", result.Status)
	}
	if got := pointsOf(t, s, user); got.Current != 0 {
		t.Fatalf("points = %+v", got)
	}
}

func TestApproveReviewAwardsPoints(t *testing.T) {
	// Admin approval of IN_REVIEW task completes it and awards points
	s, user, instance := photoSetup(t)
	s.Exec("UPDATE task_instances SET completion_photo_url = '/uploads/fake.webp', status = 'IN_REVIEW' WHERE id = ?", instance)
	result, err := review(t, s, instance, tasks.Review{IsApproved: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "COMPLETED" {
		t.Fatalf("status = %q", result.Status)
	}
	if got := pointsOf(t, s, user); got.Current <= 0 {
		t.Fatalf("points = %+v", got)
	}
}

func TestRejectReviewResetsToPendingAndClearsPhoto(t *testing.T) {
	// Admin rejection resets status to PENDING and clears the photo URL
	s, user, instance := photoSetup(t)
	s.Exec("UPDATE task_instances SET completion_photo_url = '/uploads/fake.webp', status = 'IN_REVIEW' WHERE id = ?", instance)
	result, err := review(t, s, instance, tasks.Review{IsApproved: false, RejectReason: ptr("Too blurry")})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "PENDING" || result.CompletionPhotoUrl.Valid {
		t.Fatalf("result = %+v", result)
	}
	if got := pointsOf(t, s, user); got.Current != 0 {
		t.Fatalf("points = %+v", got)
	}
}

func TestReviewNonInReviewTaskRaises(t *testing.T) {
	// Reviewing a task that is not IN_REVIEW must raise InvalidStateTransitionError
	s, _, instance := photoSetup(t)
	// instance is PENDING, not IN_REVIEW
	_, err := review(t, s, instance, tasks.Review{IsApproved: true})
	domainError(t, err, http.StatusBadRequest, "Task is not in review state, it is PENDING")
}

func TestReviewNonexistentTaskRaises(t *testing.T) {
	s, _, _ := photoSetup(t)
	_, err := review(t, s, 99999, tasks.Review{IsApproved: true})
	domainError(t, err, http.StatusNotFound, "Task not found")
}

// test_family_claim.py

func makeRole(t *testing.T, s *apitest.Server, name string, multiplier float64) int64 {
	t.Helper()
	res, err := s.DB.Conn.Exec("INSERT INTO roles (name, multiplier_value) VALUES (?, ?)", name, multiplier)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func makeUser(t *testing.T, s *apitest.Server, nickname string, role int64) int64 {
	t.Helper()
	res, err := s.DB.Conn.Exec(`INSERT INTO users (role_id, nickname, current_points, lifetime_points, current_streak,
		notifications_enabled, is_active) VALUES (?, ?, 0, 0, 0, 1, 1)`, role, nickname)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func createTask(t *testing.T, s *apitest.Server, c tasks.TaskCreate) q.Task {
	t.Helper()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	var task q.Task
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		var err error
		task, err = tasks.Create(t.Context(), tx, c)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestUserCanCompleteOwnTask(t *testing.T) {
	s := apitest.New(t)
	role := makeRole(t, s, "Parent_ab12", 1.0)
	user := makeUser(t, s, "Dad_ab12", role)
	task := createTask(t, s, tasks.TaskCreate{
		Name: "Dishes_ab12", Description: "Wash up", BasePoints: 10, AssignedRoleID: &role, ScheduleType: "daily", DefaultDueTime: "12:00",
	})
	instance := s.InsertInstance(task.ID, user, now, "PENDING")

	result, err := complete(t, s, instance, user, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "COMPLETED" || result.UserID != user {
		t.Fatalf("result = %+v", result)
	}
	txn, err := s.DB.Q.EarnTransactionOfInstance(t.Context(), sql.NullInt64{Int64: instance, Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	if txn.UserID != user || txn.AwardedPoints != 15 { // 10 base + 5 daily first-task bonus
		t.Fatalf("transaction = %+v", txn)
	}
}

func TestUserCannotCompleteAnotherUsersTask(t *testing.T) {
	s := apitest.New(t)
	roleP := makeRole(t, s, "Parent2_ab12", 1.0)
	roleT := makeRole(t, s, "Teen2_ab12", 1.5)
	userP := makeUser(t, s, "Dad2_ab12", roleP)
	userT := makeUser(t, s, "Son2_ab12", roleT)
	task := createTask(t, s, tasks.TaskCreate{
		Name: "HeavyLifting_ab12", Description: "Lift things", BasePoints: 10, AssignedRoleID: &roleP, ScheduleType: "daily", DefaultDueTime: "12:00",
	})
	// Instance assigned to parent
	instance := s.InsertInstance(task.ID, userP, now, "PENDING")
	_, err := complete(t, s, instance, userT, false)
	domainError(t, err, http.StatusForbidden, "You can only complete tasks assigned to you")
	// and nothing was awarded
	if got := pointsOf(t, s, userP); got.Current != 0 {
		t.Fatalf("points = %+v", got)
	}
}

// New: what the Python code does that its tests don't say

func TestAnUnknownInstanceIsATaskNotFoundDomainError(t *testing.T) {
	s := apitest.New(t)
	_, err := complete(t, s, 9999, 1, false)
	domainError(t, err, http.StatusNotFound, "Task not found")
}

func TestAwardStoresTheDayAndTheTransactionAsPythonDoes(t *testing.T) {
	s := apitest.New(t)
	teen := s.RoleID("Teenager")
	user := s.InsertUser("Kim", "Teenager")
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 100, RoleID: teen, DefaultDueTime: "12:00"})
	s.Exec("UPDATE users SET current_streak = 2, last_task_date = '2026-12-18' WHERE id = ?", user)
	instance := s.InsertInstance(task, user, now, "PENDING")
	if _, err := complete(t, s, instance, user, false); err != nil {
		t.Fatal(err)
	}
	// last_task_date is the day as text, as SQLAlchemy writes a Date, not a timestamp
	var day, kind string
	var streak int64
	if err := s.DB.Conn.QueryRow("SELECT CAST(last_task_date AS TEXT), typeof(last_task_date), current_streak FROM users WHERE id = ?", user).Scan(&day, &kind, &streak); err != nil {
		t.Fatal(err)
	}
	if day != "2026-12-19" || kind != "text" || streak != 3 {
		t.Fatalf("last_task_date = %q (%s), streak = %d", day, kind, streak)
	}
	var description, timestamp string
	var multiplier float64
	var awarded int64
	if err := s.DB.Conn.QueryRow(`SELECT description, multiplier_used, awarded_points, CAST(timestamp AS TEXT) FROM transactions
		WHERE reference_instance_id = ?`, instance).Scan(&description, &multiplier, &awarded, &timestamp); err != nil {
		t.Fatal(err)
	}
	// int(100 * (1.2 + 0.2)) + 5; the multiplier is the float sum
	three := 1.2
	if want := three + 0.2; multiplier != want || awarded != int64(100*want)+5 {
		t.Fatalf("multiplier = %v, awarded = %d", multiplier, awarded)
	}
	if description != "Completed task: Dishes (+5 Daily Bonus) [Streak: 3 days]" || timestamp != "2026-12-19 12:00:00.000000" {
		t.Fatalf("description = %q, timestamp = %q", description, timestamp)
	}
	var completedAt string
	if err := s.DB.Conn.QueryRow("SELECT CAST(completed_at AS TEXT) FROM task_instances WHERE id = ?", instance).Scan(&completedAt); err != nil || completedAt != "2026-12-19 12:00:00.000000" {
		t.Fatalf("completed_at = %q, %v", completedAt, err)
	}
}

func TestCompletingARecurringTaskCompletesTheOthersPending(t *testing.T) {
	s := apitest.New(t)
	alice := s.InsertUser("Alice", "Child")
	bob := s.InsertUser("Bob", "Child")
	task := s.InsertTask(apitest.Task{Name: "Trash", BasePoints: 15, ScheduleType: "recurring", DefaultDueTime: "x", MinDays: 3, MaxDays: 5})
	a := s.InsertInstance(task, alice, now, "PENDING")
	b := s.InsertInstance(task, bob, now, "PENDING")
	if _, err := complete(t, s, a, alice, false); err != nil {
		t.Fatal(err)
	}
	var status string
	var completedAt sql.NullString
	if err := s.DB.Conn.QueryRow("SELECT status, CAST(completed_at AS TEXT) FROM task_instances WHERE id = ?", b).Scan(&status, &completedAt); err != nil {
		t.Fatal(err)
	}
	if status != "COMPLETED" || completedAt.String != "2026-12-19 12:00:00.000000" {
		t.Fatalf("Bob's instance: %q %v", status, completedAt)
	}
	// Bob earned nothing for it
	if got := pointsOf(t, s, bob); got.Current != 0 {
		t.Fatalf("Bob's points = %+v", got)
	}
}

func TestAnAdminCompletesForSomeoneElseWithoutTheOwnershipCheck(t *testing.T) {
	s := apitest.New(t)
	kid := s.InsertUser("Kid", "Child")
	other := s.InsertUser("Other", "Child")
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 10, DefaultDueTime: "12:00"})
	instance := s.InsertInstance(task, kid, now, "PENDING")
	if _, err := complete(t, s, instance, other, true); err != nil {
		t.Fatal(err)
	}
	// The points go to the instance's person, whoever the admin named
	if got := pointsOf(t, s, kid); got.Current != 20 || pointsOf(t, s, other).Current != 0 { // 10 * 1.5 + 5
		t.Fatalf("kid = %+v", got)
	}
}

func TestSecondTaskOfTheDayHasNoDailyBonus(t *testing.T) {
	s := apitest.New(t)
	user := s.InsertUser("Kim", "Child")
	task := s.InsertTask(apitest.Task{Name: "A", BasePoints: 10, DefaultDueTime: "12:00"})
	task2 := s.InsertTask(apitest.Task{Name: "B", BasePoints: 10, DefaultDueTime: "12:00"})
	for _, tk := range []int64{task, task2} {
		if _, err := complete(t, s, s.InsertInstance(tk, user, now, "PENDING"), user, false); err != nil {
			t.Fatal(err)
		}
	}
	if got := pointsOf(t, s, user); got.Current != 20+15 {
		t.Fatalf("points = %+v", got)
	}
}

// test_import_tasks.py: TaskImportItem

func item(schedule, due string) tasks.ImportItem {
	return tasks.ImportItem{Name: "Dishes", Description: "Wash dishes", BasePoints: 10, ScheduleType: schedule, DefaultDueTime: due}
}

func validated(t *testing.T, i tasks.ImportItem) tasks.ImportItem {
	t.Helper()
	if err := i.Validate(); err != nil {
		t.Fatal(err)
	}
	return i
}

func TestValidDailyTask(t *testing.T) {
	// Standard daily task creation
	i := validated(t, item("daily", "20:00"))
	if i.ScheduleType != "daily" || i.DefaultDueTime != "20:00" {
		t.Fatalf("item = %+v", i)
	}
}

func TestValidWeeklyTaskDayName(t *testing.T) {
	i := validated(t, item("weekly", "Monday"))
	if i.ScheduleType != "weekly" || i.DefaultDueTime != "Monday" {
		t.Fatalf("item = %+v", i)
	}
}

func TestValidRecurringTask(t *testing.T) {
	i := item("recurring", "Any")
	i.RecurrenceMinDays, i.RecurrenceMaxDays = ptr(int64(7)), ptr(int64(10))
	i = validated(t, i)
	if i.ScheduleType != "recurring" || *i.RecurrenceMinDays != 7 || *i.RecurrenceMaxDays != 10 {
		t.Fatalf("item = %+v", i)
	}
}

func TestLocalizedDaily(t *testing.T) {
	// 'täglich' converts to 'daily'
	if i := validated(t, item("täglich", "08:00")); i.ScheduleType != "daily" {
		t.Fatalf("item = %+v", i)
	}
}

func TestLocalizedWeekly(t *testing.T) {
	// 'wöchentlich' converts to 'weekly'
	if i := validated(t, item("wöchentlich", "Saturday")); i.ScheduleType != "weekly" {
		t.Fatalf("item = %+v", i)
	}
}

func TestSmartConversionWeeklyTime(t *testing.T) {
	// A weekly task with HH:MM converts to recurring 7 days
	i := validated(t, item("weekly", "18:00"))
	if i.ScheduleType != "recurring" || *i.RecurrenceMinDays != 7 || *i.RecurrenceMaxDays != 7 {
		t.Fatalf("item = %+v", i)
	}
	// Time should remain preserved
	if i.DefaultDueTime != "18:00" {
		t.Fatalf("due = %q", i.DefaultDueTime)
	}
}

func TestInvalidDailyTime(t *testing.T) {
	// Invalid time format for a daily task
	bad := item("daily", "25:00")
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "Hour must be 0-23") {
		t.Fatalf("error = %v", err)
	}
	bad = item("daily", "Morning")
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "HH:MM format") {
		t.Fatalf("error = %v", err)
	}
}

func TestInvalidWeeklyDay(t *testing.T) {
	bad := item("weekly", "NotADay")
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "must be a day name") {
		t.Fatalf("error = %v", err)
	}
}

func TestInvalidRecurringMissingFields(t *testing.T) {
	// A recurring task missing min/max days
	bad := item("recurring", "Any")
	err := bad.Validate()
	if err == nil || !strings.Contains(err.Error(), "both recurrence_min_days and recurrence_max_days required") {
		t.Fatalf("error = %v", err)
	}
}

func TestNormalizeMixedCase(t *testing.T) {
	// Mixed case normalization for localized inputs
	if i := validated(t, item("TäGLiCh", "09:00")); i.ScheduleType != "daily" { // Should normalize
		t.Fatalf("item = %+v", i)
	}
}

func TestImportItemRefusalsAsThePythonSchemaHasThem(t *testing.T) {
	cases := map[string]tasks.ImportItem{}
	longName := item("daily", "09:00")
	longName.Name = strings.Repeat("x", 101)
	cases["name too long"] = longName
	empty := item("daily", "09:00")
	empty.Description = ""
	cases["empty description"] = empty
	zero := item("daily", "09:00")
	zero.BasePoints = 0
	cases["no points"] = zero
	other := item("monthly", "09:00")
	cases["unknown schedule"] = other
	backwards := item("recurring", "x")
	backwards.RecurrenceMinDays, backwards.RecurrenceMaxDays = ptr(int64(5)), ptr(int64(3))
	cases["min above max"] = backwards
	years := item("recurring", "x")
	years.RecurrenceMinDays, years.RecurrenceMaxDays = ptr(int64(1)), ptr(int64(366))
	cases["max above a year"] = years
	for name, i := range cases {
		if err := i.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// a weekly item that already says recurring days keeps being turned into 7 and 7
	weekly := item("weekly", "07:30")
	weekly.RecurrenceMinDays, weekly.RecurrenceMaxDays = ptr(int64(2)), ptr(int64(3))
	if i := validated(t, weekly); *i.RecurrenceMinDays != 7 || *i.RecurrenceMaxDays != 7 {
		t.Fatalf("item = %+v", i)
	}
}

func TestPythonsIntegersInATime(t *testing.T) {
	// Python's int() takes " 7", "+7" and "07"; the stored text stays as typed
	for _, due := range []string{"7:5", " 7: 5", "+7:+5", "07:05", "0_7:0_5"} {
		c := createWith(due, 10)
		if err := c.Validate(); err != nil {
			t.Errorf("%q: %v", due, err)
		}
	}
	for _, due := range []string{"7", "7:", ":5", "7:5:3", "a:b", "-1:00", "24:00", "7:60", "7.5:00", "1__0:00", "_7:00"} {
		if err := createWith(due, 10).Validate(); err == nil {
			t.Errorf("%q was accepted", due)
		}
	}
}

func TestTaskCreateModelRules(t *testing.T) {
	// TaskBase.validate_schedule_and_time
	weekly := tasks.TaskCreate{Name: "n", Description: "d", BasePoints: 1, ScheduleType: "weekly", DefaultDueTime: "Monday"}
	if err := weekly.Validate(); err != nil {
		t.Fatal(err)
	}
	weekly.DefaultDueTime = "monday"
	if err := weekly.Validate(); err == nil || !strings.Contains(err.Error(), "must be a day name: Monday, Tuesday, Wednesday, Thursday, Friday, Saturday, Sunday") {
		t.Fatalf("error = %v", err)
	}
	recurring := tasks.TaskCreate{Name: "n", Description: "d", BasePoints: 1, ScheduleType: "recurring", DefaultDueTime: "x"}
	if err := recurring.Validate(); err == nil || !strings.Contains(err.Error(), "both recurrence_min_days and recurrence_max_days must be specified") {
		t.Fatalf("error = %v", err)
	}
	recurring.RecurrenceMinDays, recurring.RecurrenceMaxDays = ptr(int64(5)), ptr(int64(3))
	if err := recurring.Validate(); err == nil || !strings.Contains(err.Error(), "recurrence_min_days must be less than or equal to recurrence_max_days") {
		t.Fatalf("error = %v", err)
	}
	recurring.RecurrenceMinDays = ptr(int64(3))
	if err := recurring.Validate(); err != nil {
		t.Fatal(err)
	}
	other := tasks.TaskCreate{Name: "n", Description: "d", BasePoints: 1, ScheduleType: "monthly", DefaultDueTime: "x"}
	if err := other.Validate(); err == nil || !strings.Contains(err.Error(), `schedule_type must be "daily", "weekly", or "recurring"`) {
		t.Fatalf("error = %v", err)
	}
}

func TestTaskUpdateModelRules(t *testing.T) {
	// TaskUpdate.validate_update_fields: only when schedule_type is sent
	ok := []tasks.TaskUpdate{
		{Name: ptr("x")},
		{ScheduleType: ptr("daily"), DefaultDueTime: ptr("08:00")},
		{ScheduleType: ptr("weekly"), DefaultDueTime: ptr("Friday")},
		{ScheduleType: ptr("recurring")},
		{ScheduleType: ptr("recurring"), RecurrenceMinDays: ptr(int64(2)), RecurrenceMaxDays: ptr(int64(2))},
		{ScheduleType: ptr("")},        // falsy: nothing to check
		{ScheduleType: ptr("monthly")}, // not checked either, as in Python
		{DefaultDueTime: ptr("whatever")},
	}
	for i, u := range ok {
		if err := u.Validate(); err != nil {
			t.Errorf("update %d: %v", i, err)
		}
	}
	bad := []tasks.TaskUpdate{
		{ScheduleType: ptr("daily")},
		{ScheduleType: ptr("daily"), DefaultDueTime: ptr("25:00")},
		{ScheduleType: ptr("weekly")},
		{ScheduleType: ptr("weekly"), DefaultDueTime: ptr("Funday")},
		{ScheduleType: ptr("recurring"), RecurrenceMinDays: ptr(int64(5)), RecurrenceMaxDays: ptr(int64(3))},
		{Name: ptr("")},
		{BasePoints: ptr(int64(0))},
		{BasePoints: ptr(int64(1001))},
		{RecurrenceMinDays: ptr(int64(0))},
		{RecurrenceMaxDays: ptr(int64(366))},
		{Description: ptr(strings.Repeat("x", 501))},
	}
	for i, u := range bad {
		if err := u.Validate(); err == nil {
			t.Errorf("bad update %d was accepted", i)
		}
	}
}

var _ = context.Background
var _ time.Time
