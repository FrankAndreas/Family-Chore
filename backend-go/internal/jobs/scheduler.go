package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/clock"
)

// Next is the first time after the instant that it is hour:minute on the clock of loc. A time that doesn't exist on a
// day the clocks go forward (02:00 on the last Sunday of March in Berlin) is the moment the clocks show instead (03:00);
// one that happens twice when they go back is taken once. A job that ran at its time is after it: the next is
// tomorrow's.
func Next(after time.Time, loc *time.Location, hour, minute int) time.Time {
	day := after.In(loc)
	for range 4 { // a day or two is enough; the loop only guards against a zone that jumps oddly
		candidate := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
		if candidate.After(after) {
			return candidate
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
}

// NextRun is the job's next run after the instant: on the clock of loc, or UTC's for a UTC job.
func (j Job) NextRun(after time.Time, loc *time.Location) time.Time {
	if j.UTC {
		loc = time.UTC
	}
	return Next(after, loc, j.Hour, j.Minute)
}

// Scheduler runs the jobs at their times at their times (in the zone Loc, or UTC for a UTC job), one at a time, in the order of their times.
type Scheduler struct {
	Loc   *time.Location
	Clock clock.Clock
	Jobs  []Job
	// Sleep waits for d (nil: a timer), and returns ctx's error when ctx ends first. Tests move their clock here.
	Sleep func(ctx context.Context, d time.Duration) error
	Log   *slog.Logger
}

// Run runs the jobs until ctx ends. A job that fails or panics is logged and the others go on.
func (s *Scheduler) Run(ctx context.Context) {
	log := s.Log
	if log == nil {
		log = slog.Default()
	}
	sleep := s.Sleep
	if sleep == nil {
		sleep = sleepFor
	}
	cursor := s.Clock.Now()
	for {
		// The next time any job is due, and the jobs due then
		var at time.Time
		for _, j := range s.Jobs {
			if next := j.NextRun(cursor, s.Loc); at.IsZero() || next.Before(at) {
				at = next
			}
		}
		if at.IsZero() {
			return
		}
		for s.Clock.Now().Before(at) {
			if err := sleep(ctx, at.Sub(s.Clock.Now())); err != nil {
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		for _, j := range s.Jobs {
			if j.NextRun(cursor, s.Loc).Equal(at) {
				run(ctx, log, j)
			}
		}
		cursor = at
	}
}

func run(ctx context.Context, log *slog.Logger, j Job) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("Scheduled job panicked", "job", j.Name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	// A job that has begun is finished, also when the app is told to stop: the stop gives it its few seconds
	if err := j.Run(context.WithoutCancel(ctx)); err != nil {
		log.Error("Scheduled job failed", "job", j.Name, "error", err)
	}
}

func sleepFor(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
