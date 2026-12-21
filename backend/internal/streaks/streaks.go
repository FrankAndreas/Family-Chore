// Package streaks is the streak state machine (Python's services/streak_tracker.py): advancing a person's streak when
// they finish a task, and ending the streaks of those who missed a day.
package streaks

import (
	"context"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
)

// State is the part of a person the streak machine reads and changes.
type State struct {
	CurrentStreak int64
	LastTaskDate  stored.NullDate
}

// Update advances or resets the streak for a task finished on today, in u only: the caller stores it. It returns the new
// streak and whether this is the person's first task today.
func Update(u *State, today stored.Date) (int64, bool) {
	isFirst := !(u.LastTaskDate.Valid && u.LastTaskDate.V.Equal(today.Time))
	if isFirst {
		yesterday := today.Time.AddDate(0, 0, -1)
		if u.LastTaskDate.Valid && u.LastTaskDate.V.Equal(yesterday) {
			u.CurrentStreak++
		} else {
			u.CurrentStreak = 1
		}
		u.LastTaskDate = stored.NullDate{V: today, Valid: true}
	}
	return u.CurrentStreak, isFirst
}

// ResetExpired sets the streak to 0 for every person the hub lists who hasn't finished a task since yesterday (the day
// before reference's day, on reference's clock): the midnight reset. It returns how many people it reset. The caller owns the transaction.
func ResetExpired(ctx context.Context, tx *db.Queries, reference time.Time) (int64, error) {
	yesterday := stored.DayOf(reference).Time.AddDate(0, 0, -1)
	return tx.ResetExpiredStreaks(ctx, stored.NullDate{V: stored.Date{Time: yesterday}, Valid: true})
}
