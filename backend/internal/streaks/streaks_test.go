package streaks_test

import (
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/streaks"
)

// Tests for the streak state machine (Python's tests/unit/test_streak_tracker.py).

func day(y int, m time.Month, d int) stored.Date {
	return stored.DateOf(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
}

func wantDay(t *testing.T, got stored.NullDate, want stored.Date) {
	t.Helper()
	if !got.Valid || got.V.String() != want.String() {
		t.Fatalf("last_task_date = %v, want %s", got, want)
	}
}

// TestUpdateUserStreak

// user is a fresh Child with no streak history.
func user() *streaks.State { return &streaks.State{} }

func TestFirstEverTaskStartsStreak(t *testing.T) {
	// First task ever -> streak=1, is_first=True
	u := user()
	streak, isFirst := streaks.Update(u, day(2025, 1, 1))
	if streak != 1 || !isFirst || u.CurrentStreak != 1 {
		t.Fatalf("streak = %d, isFirst = %v, user = %+v", streak, isFirst, u)
	}
	wantDay(t, u.LastTaskDate, day(2025, 1, 1))
}

func TestSecondTaskSameDayNoChange(t *testing.T) {
	// Second task on the same day -> streak unchanged, is_first=False
	u := user()
	streaks.Update(u, day(2025, 1, 1))
	streak, isFirst := streaks.Update(u, day(2025, 1, 1))
	if streak != 1 || isFirst || u.CurrentStreak != 1 {
		t.Fatalf("streak = %d, isFirst = %v, user = %+v", streak, isFirst, u)
	}
}

func TestConsecutiveDayIncrements(t *testing.T) {
	// Task on the next day -> streak increments
	u := user()
	streaks.Update(u, day(2025, 1, 1))
	streak, isFirst := streaks.Update(u, day(2025, 1, 2))
	if streak != 2 || !isFirst || u.CurrentStreak != 2 {
		t.Fatalf("streak = %d, isFirst = %v, user = %+v", streak, isFirst, u)
	}
}

func TestMultiDayConsecutive(t *testing.T) {
	// 3 consecutive days -> streak=3
	u := user()
	streaks.Update(u, day(2025, 1, 1))
	streaks.Update(u, day(2025, 1, 2))
	if streak, _ := streaks.Update(u, day(2025, 1, 3)); streak != 3 {
		t.Fatalf("streak = %d", streak)
	}
}

func TestMissedDayResetsStreak(t *testing.T) {
	// Skipping a day resets streak to 1
	u := user()
	streaks.Update(u, day(2025, 1, 1))
	if u.CurrentStreak != 1 {
		t.Fatalf("streak = %d", u.CurrentStreak)
	}
	// Skip Jan 2 entirely
	streak, isFirst := streaks.Update(u, day(2025, 1, 3))
	if streak != 1 || !isFirst {
		t.Fatalf("streak = %d, isFirst = %v", streak, isFirst)
	}
}

func TestMissedMultipleDaysResets(t *testing.T) {
	// Skipping several days still resets to 1
	u := user()
	streaks.Update(u, day(2025, 1, 1))
	streaks.Update(u, day(2025, 1, 2))
	if u.CurrentStreak != 2 {
		t.Fatalf("streak = %d", u.CurrentStreak)
	}
	if streak, _ := streaks.Update(u, day(2025, 1, 10)); streak != 1 {
		t.Fatalf("streak = %d", streak)
	}
}

func TestLastTaskDateUpdatesOnlyOnFirst(t *testing.T) {
	// last_task_date should only change on the first task of the day
	u := user()
	streaks.Update(u, day(2025, 1, 1))
	wantDay(t, u.LastTaskDate, day(2025, 1, 1))
	// Second task same day - date stays
	streaks.Update(u, day(2025, 1, 1))
	wantDay(t, u.LastTaskDate, day(2025, 1, 1))
}

func TestAMonthEndIsOneDayBeforeTheNextMonth(t *testing.T) {
	// Not in the Python file: "yesterday" is calendar arithmetic, also over a month and a year
	u := user()
	streaks.Update(u, day(2024, 12, 31))
	if streak, _ := streaks.Update(u, day(2025, 1, 1)); streak != 2 {
		t.Fatalf("streak = %d", streak)
	}
	streaks.Update(u, day(2025, 2, 28))
	if streak, _ := streaks.Update(u, day(2025, 3, 1)); streak != 2 {
		t.Fatalf("streak = %d", streak)
	}
}

// TestResetExpiredStreaks

// twoUsers makes two people with active streaks: ActiveChild played on Jan 1, StaleTeen on Dec 31.
func twoUsers(t *testing.T, s *apitest.Server) (child, teen int64) {
	t.Helper()
	res, err := s.DB.Conn.Exec(`INSERT INTO users (nickname, role_id, current_points, lifetime_points, current_streak,
		last_task_date, is_active) VALUES ('ActiveChild', 4, 0, 0, 5, '2025-01-01', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	child, _ = res.LastInsertId()
	res, err = s.DB.Conn.Exec(`INSERT INTO users (nickname, role_id, current_points, lifetime_points, current_streak,
		last_task_date, is_active) VALUES ('StaleTeen', 3, 0, 0, 3, '2024-12-31', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	teen, _ = res.LastInsertId()
	return child, teen
}

func streakOf(t *testing.T, s *apitest.Server, id int64) int64 {
	t.Helper()
	var n int64
	if err := s.DB.Conn.QueryRow("SELECT current_streak FROM users WHERE id = ?", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var midnightJan2 = time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)

func TestResetsStaleStreak(t *testing.T) {
	// User who last played 2+ days ago gets reset
	s := apitest.New(t)
	_, teen := twoUsers(t, s)
	count, err := streaks.ResetExpired(t.Context(), s.DB.Q, midnightJan2)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if got := streakOf(t, s, teen); got != 0 {
		t.Fatalf("streak = %d", got)
	}
}

func TestPreservesRecentStreak(t *testing.T) {
	// User who played yesterday keeps their streak
	s := apitest.New(t)
	child, _ := twoUsers(t, s)
	if _, err := streaks.ResetExpired(t.Context(), s.DB.Q, midnightJan2); err != nil {
		t.Fatal(err)
	}
	if got := streakOf(t, s, child); got != 5 {
		t.Fatalf("streak = %d", got)
	}
}

func TestNoResetsWhenAllActive(t *testing.T) {
	// When all users played yesterday, count is 0
	s := apitest.New(t)
	_, teen := twoUsers(t, s)
	// Move teen to yesterday
	if _, err := s.DB.Conn.Exec("UPDATE users SET last_task_date = '2025-01-01' WHERE id = ?", teen); err != nil {
		t.Fatal(err)
	}
	count, err := streaks.ResetExpired(t.Context(), s.DB.Q, midnightJan2)
	if err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
}

func TestResetsNullLastTaskDate(t *testing.T) {
	// User with no last_task_date but current_streak > 0 gets reset
	s := apitest.New(t)
	res, err := s.DB.Conn.Exec(`INSERT INTO users (nickname, role_id, current_points, lifetime_points, current_streak,
		last_task_date, is_active) VALUES ('Orphan', 1, 0, 0, 2, NULL, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	orphan, _ := res.LastInsertId()
	count, err := streaks.ResetExpired(t.Context(), s.DB.Q, time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if got := streakOf(t, s, orphan); got != 0 {
		t.Fatalf("streak = %d", got)
	}
}

func TestAHiddenPersonKeepsTheirStreak(t *testing.T) {
	// Not in the Python file's tests, but in its query: only people the hub lists are reset
	s := apitest.New(t)
	_, teen := twoUsers(t, s)
	if _, err := s.DB.Conn.Exec("UPDATE users SET is_active = 0 WHERE id = ?", teen); err != nil {
		t.Fatal(err)
	}
	if count, err := streaks.ResetExpired(t.Context(), s.DB.Q, midnightJan2); err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if got := streakOf(t, s, teen); got != 3 {
		t.Fatalf("streak = %d", got)
	}
}

func TestTheReferenceDayIsTheUTCDay(t *testing.T) {
	// 01:30 on Jan 3 in Berlin is 00:30 on Jan 3 UTC; Python's reference was UTC. Yesterday is Jan 2: a Jan 1 player
	// is stale, a Jan 2 player isn't.
	s := apitest.New(t)
	child, teen := twoUsers(t, s)
	if _, err := s.DB.Conn.Exec("UPDATE users SET last_task_date = '2025-01-02' WHERE id = ?", child); err != nil {
		t.Fatal(err)
	}
	berlin := time.FixedZone("CET", 3600)
	if count, err := streaks.ResetExpired(t.Context(), s.DB.Q, time.Date(2025, 1, 3, 1, 30, 0, 0, berlin)); err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if streakOf(t, s, child) != 5 || streakOf(t, s, teen) != 0 {
		t.Fatal("wrong people reset")
	}
}

func TestYesterdayIsTheFamilysYesterday(t *testing.T) {
	// 00:30 on Jan 2 in Berlin is Jan 1 in UTC: someone who last played Dec 31 missed Jan 1 and loses the streak
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := apitest.New(t)
	child, teen := twoUsers(t, s)
	if _, err := streaks.ResetExpired(t.Context(), s.DB.Q, time.Date(2025, 1, 2, 0, 30, 0, 0, berlin)); err != nil {
		t.Fatal(err)
	}
	if streakOf(t, s, teen) != 0 || streakOf(t, s, child) != 5 {
		t.Fatalf("streaks = %d, %d; want 0, 5", streakOf(t, s, teen), streakOf(t, s, child))
	}
}
