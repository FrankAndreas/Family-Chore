// Package points is the pure points calculation of the game (Python's services/points_policy.py): no database, no side
// effects. A new rule (a weekend bonus, a tier) goes here, not into the code that stores the result.
package points

import "strconv"

// Breakdown is the result of a calculation.
type Breakdown struct {
	BasePoints          int64
	RoleMultiplier      float64
	StreakBonus         float64
	EffectiveMultiplier float64
	DailyBonus          int64
	TotalAwarded        int64
	// DescriptionSuffix is what the transaction's description adds: "(+5 Daily Bonus) [Streak: 3 days]".
	DescriptionSuffix string
}

const (
	// DailyBonusPoints are added to the first task of a day.
	DailyBonusPoints int64 = 5
	// StreakBonusPerDay is the multiplier a streak day past the first adds, up to StreakBonusCap.
	StreakBonusPerDay float64 = 0.1
	StreakBonusCap    float64 = 0.5
)

// StreakBonus is the streak's multiplier bonus: +0.1 per consecutive day past the first, capped at +0.5 (day 1 -> 0.0,
// day 2 -> 0.1, ... day 6 and on -> 0.5).
func StreakBonus(currentStreak int64) float64 {
	return min(StreakBonusCap, float64(max(0, currentStreak-1))*StreakBonusPerDay)
}

// Calculate is the points awarded for a task: int(base * (role multiplier + streak bonus)) plus the daily bonus for the
// first task of the day.
func Calculate(basePoints int64, roleMultiplier float64, currentStreak int64, firstTaskToday bool) Breakdown {
	var dailyBonus int64
	if firstTaskToday {
		dailyBonus = DailyBonusPoints
	}
	streakBonus := StreakBonus(currentStreak)
	effective := roleMultiplier + streakBonus
	// int() truncates toward zero, as Go's conversion does
	total := int64(float64(basePoints)*effective) + dailyBonus

	suffix := ""
	if dailyBonus > 0 {
		suffix = "(+" + strconv.FormatInt(dailyBonus, 10) + " Daily Bonus)"
	}
	if streakBonus > 0.0 {
		if suffix != "" {
			suffix += " "
		}
		suffix += "[Streak: " + strconv.FormatInt(currentStreak, 10) + " days]"
	}
	return Breakdown{
		BasePoints: basePoints, RoleMultiplier: roleMultiplier, StreakBonus: streakBonus,
		EffectiveMultiplier: effective, DailyBonus: dailyBonus, TotalAwarded: total, DescriptionSuffix: suffix,
	}
}
