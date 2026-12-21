package points_test

import (
	"math"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/points"
)

// Unit tests for the pure points calculation (Python's tests/unit/test_points_policy.py): no database.

func approx(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// calculate_streak_bonus

func TestStreakZero(t *testing.T) {
	// No streak -> 0 bonus
	if got := points.StreakBonus(0); got != 0.0 {
		t.Fatalf("StreakBonus(0) = %v", got)
	}
}

func TestStreakDayOne(t *testing.T) {
	// First day of streak -> 0 bonus (ramp starts on day 2)
	if got := points.StreakBonus(1); got != 0.0 {
		t.Fatalf("StreakBonus(1) = %v", got)
	}
}

func TestStreakDayTwo(t *testing.T) { approx(t, points.StreakBonus(2), 0.1) }

func TestStreakDayThree(t *testing.T) { approx(t, points.StreakBonus(3), 0.2) }

func TestStreakCapsAtDaySix(t *testing.T) { approx(t, points.StreakBonus(6), points.StreakBonusCap) }

func TestStreakBeyondCap(t *testing.T) { approx(t, points.StreakBonus(10), points.StreakBonusCap) }

// calculate_points

func TestFirstTaskNoStreak(t *testing.T) {
	// First task of day, no prior streak -> base*mult + daily_bonus
	result := points.Calculate(100, 1.5, 1, true)
	if result.BasePoints != 100 || result.RoleMultiplier != 1.5 || result.StreakBonus != 0.0 ||
		result.EffectiveMultiplier != 1.5 || result.DailyBonus != points.DailyBonusPoints {
		t.Fatalf("result = %+v", result)
	}
	if result.TotalAwarded != 155 { // int(100 * 1.5) + 5
		t.Fatalf("total = %d", result.TotalAwarded)
	}
	if !strings.Contains(result.DescriptionSuffix, "(+5 Daily Bonus)") || strings.Contains(result.DescriptionSuffix, "Streak") {
		t.Fatalf("suffix = %q", result.DescriptionSuffix)
	}
}

func TestSecondTaskSameDay(t *testing.T) {
	// Second task same day -> no daily bonus
	result := points.Calculate(100, 1.5, 1, false)
	if result.DailyBonus != 0 || result.TotalAwarded != 150 || result.DescriptionSuffix != "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestStreakDayThreeWithDailyBonus(t *testing.T) {
	// Day 3 streak + first task -> streak bonus + daily bonus
	result := points.Calculate(100, 1.5, 3, true)
	approx(t, result.StreakBonus, 0.2)
	approx(t, result.EffectiveMultiplier, 1.7)
	if result.DailyBonus != points.DailyBonusPoints || result.TotalAwarded != 175 { // int(100 * 1.7) + 5
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.DescriptionSuffix, "(+5 Daily Bonus)") ||
		!strings.Contains(result.DescriptionSuffix, "[Streak: 3 days]") {
		t.Fatalf("suffix = %q", result.DescriptionSuffix)
	}
	// Both parts, in this order, with one space
	if result.DescriptionSuffix != "(+5 Daily Bonus) [Streak: 3 days]" {
		t.Fatalf("suffix = %q", result.DescriptionSuffix)
	}
}

func TestStreakCappedAtMax(t *testing.T) {
	// Day 7 streak -> bonus capped at 0.5
	result := points.Calculate(100, 1.5, 7, true)
	approx(t, result.StreakBonus, points.StreakBonusCap)
	approx(t, result.EffectiveMultiplier, 2.0)
	if result.TotalAwarded != 205 { // int(100 * 2.0) + 5
		t.Fatalf("total = %d", result.TotalAwarded)
	}
}

func TestAdminRoleMultiplier(t *testing.T) {
	// Admin role (1.0x) with no streak -> base + daily bonus
	if got := points.Calculate(50, 1.0, 1, true).TotalAwarded; got != 55 {
		t.Fatalf("total = %d", got)
	}
}

func TestTeenagerRoleMultiplier(t *testing.T) {
	// Teenager role (1.2x) with day 2 streak
	result := points.Calculate(100, 1.2, 2, true)
	approx(t, result.StreakBonus, 0.1)
	approx(t, result.EffectiveMultiplier, 1.3)
	if result.TotalAwarded != 135 { // int(100 * 1.3) + 5
		t.Fatalf("total = %d", result.TotalAwarded)
	}
}

func TestFrozenDataclass(t *testing.T) {
	// A PointsBreakdown can't be changed: Go hands out a value, and changing the copy leaves the next result alone
	result := points.Calculate(100, 1.0, 1, true)
	result.TotalAwarded = 999
	if again := points.Calculate(100, 1.0, 1, true); again.TotalAwarded != 105 {
		t.Fatalf("total = %d", again.TotalAwarded)
	}
}

func TestConstantsExposed(t *testing.T) {
	if points.DailyBonusPoints != 5 {
		t.Fatal("daily bonus")
	}
	approx(t, points.StreakBonusPerDay, 0.1)
	approx(t, points.StreakBonusCap, 0.5)
}

func TestTheStreakBonusIsPythonsFloatSum(t *testing.T) {
	// 3 * 0.1 is 0.30000000000000004 in Python's floats and here; the stored multiplier carries the same digits
	three, tenth := 3.0, 0.1 // variables: constants would be added exactly
	if got := points.StreakBonus(4); got != three*tenth {
		t.Fatalf("StreakBonus(4) = %v", got)
	}
	if got := points.Calculate(10, 1.5, 4, false).EffectiveMultiplier; got != 1.5+three*tenth {
		t.Fatalf("multiplier = %v", got)
	}
}
