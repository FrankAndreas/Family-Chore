package schedule_test

import (
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
)

// Ports of tests/unit/test_crud_scheduler.py, the generation tests of test_crud_tasks.py and test_crud.py, and the daily
// reset tests of test_crud_system.py. "Now" is the test clock (Saturday 2026-12-19 12:00 UTC); Python read the real one.

var now = apitest.Today

func weekday() string { return now.Weekday().String() }

func wrongDay() string {
	if weekday() != "Tuesday" {
		return "Tuesday"
	}
	return "Wednesday"
}

func generateDaily(t *testing.T, s *apitest.Server) int {
	t.Helper()
	n, err := schedule.GenerateDaily(t.Context(), s.DB.Q, now)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func generateFor(t *testing.T, s *apitest.Server, taskID int64) int {
	t.Helper()
	task, err := s.DB.Q.GetTask(t.Context(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	n, err := schedule.GenerateForTask(t.Context(), s.DB.Q, task, now)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// scheduler_setup: two Contributors, U1 and U2
func schedulerSetup(t *testing.T) (s *apitest.Server, u1, u2, role int64) {
	s = apitest.New(t)
	return s, s.InsertUser("U1", "Contributor"), s.InsertUser("U2", "Contributor"), s.RoleID("Contributor")
}

func TestGenerateDailyInstancesDailyTask(t *testing.T) {
	s, _, _, role := schedulerSetup(t)
	s.InsertTask(apitest.Task{Name: "Daily", BasePoints: 10, ScheduleType: "daily", DefaultDueTime: "10:00", RoleID: role})
	// Should create 2 instances (one for each user in role)
	if count := generateDaily(t, s); count != 2 {
		t.Fatalf("count = %d", count)
	}
	// Run again -> should be 0 (idempotency)
	if count := generateDaily(t, s); count != 0 {
		t.Fatalf("count = %d", count)
	}
}

func TestGenerateDailyInstancesWeeklySkip(t *testing.T) {
	// Weekly task for a day that is not today
	s, _, _, _ := schedulerSetup(t)
	s.InsertTask(apitest.Task{Name: "WeeklyWrong", BasePoints: 10, ScheduleType: "weekly", DefaultDueTime: wrongDay()})
	if count := generateDaily(t, s); count != 0 {
		t.Fatalf("count = %d", count)
	}
}

func TestGenerateDailyInstancesWeeklyHit(t *testing.T) {
	// Weekly task for TODAY: generated for ALL users since no role assigned (the two of the fixture)
	s, _, _, _ := schedulerSetup(t)
	s.InsertTask(apitest.Task{Name: "WeeklyRight", BasePoints: 10, ScheduleType: "weekly", DefaultDueTime: weekday()})
	if count := generateDaily(t, s); count != 2 {
		t.Fatalf("count = %d", count)
	}
}

func TestGenerateDailyInstancesRecurring(t *testing.T) {
	// Recurring with cooldown
	s, u1, _, _ := schedulerSetup(t)
	task := s.InsertTask(apitest.Task{Name: "Recurring", BasePoints: 10, ScheduleType: "recurring", DefaultDueTime: "X", MinDays: 2})
	// 1. First run -> 2 instances (U1, U2)
	if count := generateDaily(t, s); count != 2 {
		t.Fatalf("count = %d", count)
	}
	// 2. Complete U1's instance TODAY
	s.Exec("UPDATE task_instances SET status = 'COMPLETED', completed_at = ? WHERE task_id = ? AND user_id = ?",
		"2026-12-19 12:00:00.000000", task, u1)
	// If completed TODAY, diff is 0 days. 0 < 2 -> Skip.
	if count := generateDaily(t, s); count != 0 {
		t.Fatalf("count = %d", count)
	}
	// 4. Modify completion date to 3 days ago
	s.Exec("UPDATE task_instances SET completed_at = ?, due_time = ? WHERE task_id = ? AND user_id = ?",
		"2026-12-16 12:00:00.000000", "2026-12-16 00:00:00.000000", task, u1)
	// U2 still has a PENDING instance from step 1, so it is skipped; only U1 gets a new one
	if count := generateDaily(t, s); count != 1 {
		t.Fatalf("count = %d", count)
	}
}

// TestDailyReset (test_crud.py)

func TestGenerateDailyInstancesCreatesForAssignedRole(t *testing.T) {
	// Daily reset creates instances for users with assigned role
	s := apitest.New(t)
	s.InsertUser("Child1", "Child")
	s.InsertUser("Child2", "Child")
	s.InsertTask(apitest.Task{Name: "Daily Chore", Description: "Test", BasePoints: 10, RoleID: s.RoleID("Child"), DefaultDueTime: "17:00"})
	if count := generateDaily(t, s); count != 2 { // One for each child
		t.Fatalf("count = %d", count)
	}
	if n := s.Count("SELECT count(*) FROM task_instances"); n != 2 {
		t.Fatalf("%d instances", n)
	}
}

func TestGenerateDailyInstancesPreventsDuplicates(t *testing.T) {
	// Daily reset doesn't create duplicate instances for same day
	s := apitest.New(t)
	s.InsertUser("Teen", "Teenager")
	s.InsertTask(apitest.Task{Name: "Homework", Description: "Daily homework", BasePoints: 15, RoleID: s.RoleID("Teenager"), DefaultDueTime: "20:00"})
	count1, count2 := generateDaily(t, s), generateDaily(t, s)
	if count1 != 1 || count2 != 0 { // No duplicates created
		t.Fatalf("counts = %d, %d", count1, count2)
	}
	if n := s.Count("SELECT count(*) FROM task_instances"); n != 1 {
		t.Fatalf("%d instances", n)
	}
}

// task_setup of test_crud_tasks.py: a Contributor TaskUser and a daily task for the role
func taskSetup(t *testing.T) (s *apitest.Server, user, role int64) {
	s = apitest.New(t)
	return s, s.InsertUser("TaskUser", "Contributor"), s.RoleID("Contributor")
}

func TestGenerateInstancesWeeklyWrongDay(t *testing.T) {
	// A weekly task for a day that is NOT today
	s, _, _ := taskSetup(t)
	task := s.InsertTask(apitest.Task{Name: "Weekly Task", Description: "Once a week", BasePoints: 200, ScheduleType: "weekly", DefaultDueTime: wrongDay()})
	generateFor(t, s, task)
	if n := s.Count("SELECT count(*) FROM task_instances WHERE task_id = ?", task); n != 0 {
		t.Fatalf("%d instances", n)
	}
}

func TestGenerateInstancesWeeklyCorrectDay(t *testing.T) {
	s, user, role := taskSetup(t)
	task := s.InsertTask(apitest.Task{Name: "Weekly Task Today", Description: "Do it now", BasePoints: 200, ScheduleType: "weekly", DefaultDueTime: weekday(), RoleID: role})
	// This should generate an instance
	generateFor(t, s, task)
	var got []int64
	rows, err := s.DB.Conn.Query("SELECT user_id FROM task_instances WHERE task_id = ?", task)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		got = append(got, id)
	}
	if len(got) != 1 || got[0] != user {
		t.Fatalf("instances for %v, want [%d]", got, user)
	}
}

func TestGenerateInstancesRecurringCooldown(t *testing.T) {
	s, _, role := taskSetup(t)
	// Recurring task with 3 days min cooldown
	task := s.InsertTask(apitest.Task{Name: "recurring", Description: "desc", BasePoints: 10, ScheduleType: "recurring", DefaultDueTime: "ignored", MinDays: 3, RoleID: role})
	// 1. First generation - should succeed (no history)
	if count := generateFor(t, s, task); count != 1 {
		t.Fatalf("count = %d", count)
	}
	// Mark as completed YESTERDAY
	s.Exec("UPDATE task_instances SET status = 'COMPLETED', completed_at = ? WHERE task_id = ?",
		now.AddDate(0, 0, -1).Format("2006-01-02 15:04:05.000000"), task)
	// 2. Second generation - should fail (1 day < 3 days)
	if count := generateFor(t, s, task); count != 0 {
		t.Fatalf("count = %d", count)
	}
	// Update completion to 4 days ago
	s.Exec("UPDATE task_instances SET completed_at = ? WHERE task_id = ?", now.AddDate(0, 0, -4).Format("2006-01-02 15:04:05.000000"), task)
	// 3. Third generation - should succeed (4 days >= 3 days). The old instance's due_time is moved to the past too, so
	// it doesn't block new generation.
	s.Exec("UPDATE task_instances SET due_time = ? WHERE task_id = ?", now.AddDate(0, 0, -4).Format("2006-01-02 15:04:05.000000"), task)
	if count := generateFor(t, s, task); count != 1 {
		t.Fatalf("count = %d", count)
	}
}

func TestGetAllPendingTasks(t *testing.T) {
	// Only pending tasks for today/future should be returned
	s, _, _ := taskSetup(t)
	task := s.InsertTask(apitest.Task{Name: "Active Task", Description: "d", BasePoints: 10, DefaultDueTime: "12:00"})
	generateFor(t, s, task)
	pending, err := s.DB.Q.ListAllPending(t.Context(), schedule.StartOfDay(now))
	if err != nil {
		t.Fatal(err)
	}
	// At least the one we just created
	if len(pending) < 1 {
		t.Fatal("no pending tasks")
	}
	// Mark one as completed
	first := pending[0].TaskInstance.ID
	s.Exec("UPDATE task_instances SET status = 'COMPLETED' WHERE id = ?", first)
	pending, err = s.DB.Q.ListAllPending(t.Context(), schedule.StartOfDay(now))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range pending {
		if row.TaskInstance.ID == first {
			t.Fatal("the completed instance is still pending")
		}
	}
}

// TestSystemSettings: the daily reset (test_crud_system.py)

func TestDailyResetLogic(t *testing.T) {
	s := apitest.New(t)
	// 1. No reset date initially -> Reset Needed
	if needed, err := schedule.IsResetNeeded(t.Context(), s.DB.Q, now); err != nil || !needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
	// 2. Perform reset. We need a task to verify it actually does something, and someone to assign to
	role := s.RoleID("Contributor")
	s.InsertTask(apitest.Task{Name: "Daily", Description: "D", BasePoints: 10, ScheduleType: "daily", DefaultDueTime: "12:00", RoleID: role})
	s.InsertUser("U", "Contributor")
	count, err := schedule.PerformDailyResetIfNeeded(t.Context(), s.DB.Q, now)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	// Verify Date recorded
	last, ok, err := schedule.LastResetDate(t.Context(), s.DB.Q)
	if err != nil || !ok || last.Format("2006-01-02") != now.Format("2006-01-02") {
		t.Fatalf("last reset = %v, %v, %v", last, ok, err)
	}
	// 3. Check again -> Should NOT be needed
	if needed, err := schedule.IsResetNeeded(t.Context(), s.DB.Q, now); err != nil || needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
	// 4. Perform again -> Should do nothing
	if count, err := schedule.PerformDailyResetIfNeeded(t.Context(), s.DB.Q, now); err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
}

func TestDailyResetFutureDate(t *testing.T) {
	// If reset date is tomorrow (time travel?), reset shouldn't happen today
	s := apitest.New(t)
	if err := schedule.SetLastResetDate(t.Context(), s.DB.Q, now.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if needed, err := schedule.IsResetNeeded(t.Context(), s.DB.Q, now); err != nil || needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
}

func TestDailyResetPastDate(t *testing.T) {
	// If reset date is yesterday, reset should happen
	s := apitest.New(t)
	if err := schedule.SetLastResetDate(t.Context(), s.DB.Q, now.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	if needed, err := schedule.IsResetNeeded(t.Context(), s.DB.Q, now); err != nil || !needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
}

// New: what Python's behaviour needs the Go side to say outright

func TestTheResetDateIsStoredAsPythonStoresIt(t *testing.T) {
	s := apitest.New(t)
	if err := schedule.SetLastResetDate(t.Context(), s.DB.Q, now); err != nil {
		t.Fatal(err)
	}
	var value, description string
	if err := s.DB.Conn.QueryRow(`SELECT value, description FROM system_settings WHERE "key" = 'last_daily_reset'`).Scan(&value, &description); err != nil {
		t.Fatal(err)
	}
	if value != "2026-12-19" || description != "Date of last daily task generation" {
		t.Fatalf("stored %q, %q", value, description)
	}
}

func TestAnUnreadableResetDateMeansNoReset(t *testing.T) {
	// Python: a value that is no date is "never reset"
	s := apitest.New(t)
	s.Exec(`INSERT INTO system_settings ("key", value) VALUES ('last_daily_reset', 'yesterday')`)
	if _, ok, err := schedule.LastResetDate(t.Context(), s.DB.Q); err != nil || ok {
		t.Fatalf("ok = %v, %v", ok, err)
	}
	if needed, _ := schedule.IsResetNeeded(t.Context(), s.DB.Q, now); !needed {
		t.Fatal("no reset needed")
	}
}

func TestResetIfNeededDoesTheWholeReset(t *testing.T) {
	// The start-up and the midnight job: expired streaks, the instances, the date; the second call does nothing
	s := apitest.New(t)
	person := s.InsertUser("Streaky", "Child")
	s.Exec("UPDATE users SET current_streak = 4, last_task_date = '2026-12-10' WHERE id = ?", person)
	s.InsertTask(apitest.Task{Name: "Daily", BasePoints: 10, DefaultDueTime: "12:00"})
	count, err := schedule.ResetIfNeeded(t.Context(), s.DB, now)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if n := s.Count("SELECT current_streak FROM users WHERE id = ?", person); n != 0 {
		t.Fatalf("streak = %d", n)
	}
	if count, err := schedule.ResetIfNeeded(t.Context(), s.DB, now); err != nil || count != 0 {
		t.Fatalf("second count = %d, %v", count, err)
	}
	if n := s.Count("SELECT count(*) FROM task_instances"); n != 1 {
		t.Fatalf("%d instances", n)
	}
}

func TestAResetThatFailsLeavesNothingHalfDone(t *testing.T) {
	// Python committed the streaks, the instances and the date apart; here they are one transaction
	s := apitest.New(t)
	person := s.InsertUser("Streaky", "Child")
	s.Exec("UPDATE users SET current_streak = 4, last_task_date = '2026-12-10' WHERE id = ?", person)
	s.InsertTask(apitest.Task{Name: "Daily", BasePoints: 10, DefaultDueTime: "12:00"})
	// The date can't be written: a trigger refuses it
	s.Exec(`CREATE TRIGGER refuse BEFORE INSERT ON system_settings WHEN NEW."key" = 'last_daily_reset'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	if _, err := schedule.ResetIfNeeded(t.Context(), s.DB, now); err == nil {
		t.Fatal("no error")
	}
	if n := s.Count("SELECT current_streak FROM users WHERE id = ?", person); n != 4 {
		t.Fatalf("streak = %d", n)
	}
	if n := s.Count("SELECT count(*) FROM task_instances"); n != 0 {
		t.Fatalf("%d instances", n)
	}
}

func TestADailyTaskTimeThatIsNoTimeFallsBackTo1700(t *testing.T) {
	// Python's `except ValueError`: a stored time that doesn't parse is 17:00
	s := apitest.New(t)
	s.InsertUser("Kim", "Child")
	for _, bad := range []string{"soon", "17:00:00", "", "7", "25:00", "12:75"} {
		task := s.InsertTask(apitest.Task{Name: "T" + bad, BasePoints: 10, DefaultDueTime: bad})
		generateFor(t, s, task)
		var due string
		if err := s.DB.Conn.QueryRow("SELECT CAST(due_time AS TEXT) FROM task_instances WHERE task_id = ?", task).Scan(&due); err != nil {
			t.Fatal(err)
		}
		if due != "2026-12-19 17:00:00.000000" {
			t.Fatalf("%q: due_time = %q", bad, due)
		}
	}
}

func TestInstanceTimesAreStoredInPythonsFormat(t *testing.T) {
	// daily: the task's time today; weekly and recurring: 23:59; all with the fraction, naive UTC
	s := apitest.New(t)
	s.InsertUser("Kim", "Child")
	daily := s.InsertTask(apitest.Task{Name: "A", BasePoints: 10, DefaultDueTime: "08:05"})
	weekly := s.InsertTask(apitest.Task{Name: "B", BasePoints: 10, ScheduleType: "weekly", DefaultDueTime: weekday()})
	recurring := s.InsertTask(apitest.Task{Name: "C", BasePoints: 10, ScheduleType: "recurring", DefaultDueTime: "x", MinDays: 1})
	generateDaily(t, s)
	for task, want := range map[int64]string{daily: "2026-12-19 08:05:00.000000", weekly: "2026-12-19 23:59:00.000000", recurring: "2026-12-19 23:59:00.000000"} {
		var due, status string
		var completed *string
		if err := s.DB.Conn.QueryRow("SELECT CAST(due_time AS TEXT), status, CAST(completed_at AS TEXT) FROM task_instances WHERE task_id = ?", task).Scan(&due, &status, &completed); err != nil {
			t.Fatal(err)
		}
		if due != want || status != "PENDING" || completed != nil {
			t.Fatalf("task %d: %q %q %v", task, due, status, completed)
		}
	}
}

func TestTheDayIsTheFamilysDay(t *testing.T) {
	// 00:30 on Sunday in Berlin is still Saturday in UTC: the family's Sunday counts
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	late := time.Date(2026, 12, 20, 0, 30, 0, 0, berlin) // 2026-12-19 23:30 UTC
	s := apitest.New(t)
	kim := s.InsertUser("Kim", "Child")
	sat := s.InsertTask(apitest.Task{Name: "Sat", BasePoints: 10, ScheduleType: "weekly", DefaultDueTime: "Saturday"})
	sun := s.InsertTask(apitest.Task{Name: "Sun", BasePoints: 10, ScheduleType: "weekly", DefaultDueTime: "Sunday"})
	s.InsertTask(apitest.Task{Name: "Beds", BasePoints: 10, ScheduleType: "daily", DefaultDueTime: "18:00"})
	for id, want := range map[int64]int{sat: 0, sun: 1} {
		task, _ := s.DB.Q.GetTask(t.Context(), id)
		if count, err := schedule.GenerateForTask(t.Context(), s.DB.Q, task, late); err != nil || count != want {
			t.Fatalf("%s: count = %d, %v; want %d", task.Name, count, err, want)
		}
	}
	if got := schedule.StartOfDay(late).Format("2006-01-02 15:04:05"); got != "2026-12-20 00:00:00" {
		t.Errorf("StartOfDay = %s", got)
	}
	// Yesterday's reset is not today's: the reset runs and records the family's date
	if err := schedule.SetLastResetDate(t.Context(), s.DB.Q, time.Date(2026, 12, 19, 12, 0, 0, 0, berlin)); err != nil {
		t.Fatal(err)
	}
	if _, err := schedule.ResetIfNeeded(t.Context(), s.DB, late); err != nil {
		t.Fatal(err)
	}
	if n := s.Count("SELECT count(*) FROM task_instances WHERE due_time = '2026-12-20 18:00:00.000000'"); n != 1 {
		t.Errorf("%d instances of the daily task due 2026-12-20 18:00, want 1", n)
	}
	if n := s.Count(`SELECT count(*) FROM system_settings WHERE "key" = 'last_daily_reset' AND value = '2026-12-20'`); n != 1 {
		t.Error("last_daily_reset is not 2026-12-20")
	}
	// and a recurring task finished at 23:30 yesterday counts one day back, not none
	rec := s.InsertTask(apitest.Task{Name: "Car", BasePoints: 10, ScheduleType: "recurring", DefaultDueTime: "any", MinDays: 1})
	if _, err := s.DB.Conn.Exec(`INSERT INTO task_instances (task_id, user_id, status, due_time, completed_at)
		VALUES (?, ?, 'COMPLETED', '2026-12-19 23:59:00.000000', '2026-12-19 22:30:00.000000')`, rec, kim); err != nil {
		t.Fatal(err)
	}
	task, _ := s.DB.Q.GetTask(t.Context(), rec)
	if count, err := schedule.GenerateForTask(t.Context(), s.DB.Q, task, late); err != nil || count != 1 {
		t.Fatalf("recurring: count = %d, %v; want 1", count, err)
	}
}

var _ q.Task
