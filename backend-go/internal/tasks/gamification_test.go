package tasks_test

import (
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/streaks"
	"github.com/frankandreas/family-chore/backend-go/internal/tasks"
)

// Port of tests/unit/test_gamification.py. Python's award_points_for_task is tasks.AwardPoints (one owner of the point
// logic); the parent has role 1, the teen 3 and the child 4.

func utc(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, time.UTC) }

func award(t *testing.T, s *apitest.Server, instance int64, at time.Time) {
	t.Helper()
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		inst, err := tx.GetInstance(t.Context(), instance)
		if err != nil {
			return err
		}
		_, err = tasks.AwardPoints(t.Context(), tx, inst, at)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func streakAndDate(t *testing.T, s *apitest.Server, user int64) (int64, *string) {
	t.Helper()
	var streak int64
	var last *string
	if err := s.DB.Conn.QueryRow("SELECT current_streak, CAST(last_task_date AS TEXT) FROM users WHERE id = ?", user).Scan(&streak, &last); err != nil {
		t.Fatal(err)
	}
	return streak, last
}

// awardedPoints looks up awarded_points from the Transaction linked to a TaskInstance.
func awardedPoints(t *testing.T, s *apitest.Server, instance int64) int64 {
	t.Helper()
	var n int64
	err := s.DB.Conn.QueryRow("SELECT awarded_points FROM transactions WHERE reference_instance_id = ? LIMIT 1", instance).Scan(&n)
	if err != nil {
		return 0
	}
	return n
}

func setupTestUsers(s *apitest.Server) (parent, teen, child int64) {
	return s.InsertUser("Parent", "Admin"), s.InsertUser("Teen", "Teenager"), s.InsertUser("Child", "Child")
}

func dailyTask(s *apitest.Server, name string) int64 {
	return s.InsertTask(apitest.Task{Name: name, Description: "yes", DefaultDueTime: "12:00", BasePoints: 100, ScheduleType: "daily"})
}

func TestStreakFirstTask(t *testing.T) {
	// Completing the first task should start a streak and award daily bonus
	s := apitest.New(t)
	_, _, child := setupTestUsers(s)
	task := dailyTask(s, "Streak 1")
	instance := s.InsertInstance(task, child, utc(2025, 1, 1, 12), "PENDING")
	at := utc(2025, 1, 1, 12)

	// Pre-condition
	if streak, last := streakAndDate(t, s, child); streak != 0 || last != nil {
		t.Fatalf("streak = %d, last = %v", streak, last)
	}
	award(t, s, instance, at)

	streak, last := streakAndDate(t, s, child)
	if streak != 1 || last == nil || *last != "2025-01-01" {
		t.Fatalf("streak = %d, last = %v", streak, last)
	}
	// base * mult + daily_bonus: 100 * 1.5 (role) + 5 = 155
	if got := awardedPoints(t, s, instance); got != 155 {
		t.Fatalf("awarded = %d", got)
	}
}

func TestStreakSameDay(t *testing.T) {
	// Completing a second task on the same day shouldn't increase streak or award daily bonus
	s := apitest.New(t)
	_, _, child := setupTestUsers(s)
	inst1 := s.InsertInstance(dailyTask(s, "T1"), child, utc(2025, 1, 1, 12), "PENDING")
	inst2 := s.InsertInstance(dailyTask(s, "T2"), child, utc(2025, 1, 1, 12), "PENDING")

	award(t, s, inst1, utc(2025, 1, 1, 10))
	// Should be streak 1
	if streak, _ := streakAndDate(t, s, child); streak != 1 {
		t.Fatalf("streak = %d", streak)
	}
	if got := awardedPoints(t, s, inst1); got != 155 {
		t.Fatalf("awarded = %d", got)
	}

	award(t, s, inst2, utc(2025, 1, 1, 14))
	// Should STILL be streak 1, no daily bonus
	if streak, _ := streakAndDate(t, s, child); streak != 1 {
		t.Fatalf("streak = %d", streak)
	}
	if got := awardedPoints(t, s, inst2); got != 150 {
		t.Fatalf("awarded = %d", got)
	}
}

func TestStreakConsecutiveDays(t *testing.T) {
	// Completing tasks on consecutive days should increment streak and multiplier up to 0.5
	s := apitest.New(t)
	_, _, child := setupTestUsers(s)
	for day := 1; day <= 7; day++ {
		inst := s.InsertInstance(dailyTask(s, "T"+string(rune('0'+day))), child, utc(2025, 1, day, 12), "PENDING")
		award(t, s, inst, utc(2025, 1, day, 12))

		// Expected multiplier: +0.1 per streak day past 1, max +0.5 (day 1: 105, day 2: 115, day 6 and 7: 155)
		if streak, _ := streakAndDate(t, s, child); streak != int64(day) {
			t.Fatalf("day %d: streak = %d", day, streak)
		}
		expectedBonus := min(0.5, float64(day-1)*0.1)
		expected := int64(100*(1.5+expectedBonus)) + 5
		if got := awardedPoints(t, s, inst); got != expected {
			t.Fatalf("day %d: awarded = %d, want %d", day, got, expected)
		}
	}
}

func TestStreakMissedDay(t *testing.T) {
	// Missing a day should reset streak to 1
	s := apitest.New(t)
	_, _, child := setupTestUsers(s)
	inst1 := s.InsertInstance(dailyTask(s, "T1"), child, utc(2025, 1, 1, 12), "PENDING")
	inst2 := s.InsertInstance(dailyTask(s, "T2"), child, utc(2025, 1, 1, 12), "PENDING")

	// Day 1
	award(t, s, inst1, utc(2025, 1, 1, 12))
	if streak, _ := streakAndDate(t, s, child); streak != 1 {
		t.Fatalf("streak = %d", streak)
	}
	// Day 3 (Missed day 2)
	award(t, s, inst2, utc(2025, 1, 3, 12))
	if streak, _ := streakAndDate(t, s, child); streak != 1 {
		t.Fatalf("streak = %d", streak)
	}
	if got := awardedPoints(t, s, inst2); got != 155 { // Streak broke, so back to base + daily_bonus
		t.Fatalf("awarded = %d", got)
	}
}

func TestResetExpiredStreaks(t *testing.T) {
	// The cronjob function should zero out expired streaks
	s := apitest.New(t)
	_, teen, child := setupTestUsers(s)
	// Child played yesterday (Jan 1). Streak holds. Teen played Dec 31 (2 days ago). Streak expires.
	s.Exec("UPDATE users SET last_task_date = '2025-01-01', current_streak = 5 WHERE id = ?", child)
	s.Exec("UPDATE users SET last_task_date = '2024-12-31', current_streak = 5 WHERE id = ?", teen)

	var resets int64
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) (err error) {
		resets, err = streaks.ResetExpired(t.Context(), tx, utc(2025, 1, 2, 0))
		return err
	})
	if err != nil || resets != 1 {
		t.Fatalf("resets = %d, %v", resets, err)
	}
	if streak, _ := streakAndDate(t, s, child); streak != 5 { // Safe (was yesterday)
		t.Fatalf("child streak = %d", streak)
	}
	if streak, _ := streakAndDate(t, s, teen); streak != 0 { // Reset (2 days ago)
		t.Fatalf("teen streak = %d", streak)
	}
}

func TestATaskFinishedAfterMidnightCountsForTheFamilysDay(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := apitest.New(t)
	_, _, child := setupTestUsers(s)
	inst := s.InsertInstance(dailyTask(s, "Beds"), child, apitest.Today, "PENDING")
	award(t, s, inst, time.Date(2026, 12, 20, 0, 30, 0, 0, berlin)) // 2026-12-19 23:30 UTC
	if _, last := streakAndDate(t, s, child); last == nil || *last != "2026-12-20" {
		t.Fatalf("last_task_date = %v, want 2026-12-20", last)
	}
	// completed_at stays the UTC instant
	if n := s.Count("SELECT count(*) FROM task_instances WHERE id = ? AND completed_at = '2026-12-19 23:30:00.000000'", inst); n != 1 {
		t.Error("completed_at is not the UTC instant 2026-12-19 23:30:00.000000")
	}
}
