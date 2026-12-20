package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/jobs"
)

type sent struct {
	user        int64
	title, body string
}

type recorder struct {
	mu   sync.Mutex
	sent []sent
}

func (r *recorder) Enabled() bool { return true }
func (r *recorder) SendToUser(_ context.Context, user int64, title, body string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, sent{user, title, body})
	return nil
}

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func job(t *testing.T, list []jobs.Job, name string) jobs.Job {
	t.Helper()
	for _, j := range list {
		if j.Name == name {
			return j
		}
	}
	t.Fatalf("no job %q", name)
	return jobs.Job{}
}

// the day's runs of every job, going through the instants as the scheduler does
func runsBetween(t *testing.T, list []jobs.Job, loc *time.Location, from, to time.Time) map[string][]time.Time {
	t.Helper()
	runs := map[string][]time.Time{}
	for _, j := range list {
		for at := j.NextRun(from, loc); at.Before(to); at = j.NextRun(at, loc) {
			runs[j.Name] = append(runs[j.Name], at)
		}
	}
	return runs
}

func TestTheJobsRunAtTheirTimes(t *testing.T) {
	list := jobs.Standard(jobs.Deps{})
	want := map[string][2]int{"daily-reset": {0, 0}, "backup": {2, 0}, "reminder": {7, 0}}
	if len(list) != 3 {
		t.Fatalf("%d jobs", len(list))
	}
	for name, at := range want {
		j := job(t, list, name)
		if j.Hour != at[0] || j.Minute != at[1] {
			t.Errorf("%s runs at %02d:%02d, want %02d:%02d", name, j.Hour, j.Minute, at[0], at[1])
		}
	}
}

// Review Focus 3: the last Sunday of March and October. The reset runs once at 00:00 UTC, the backup (02:00) and the
// reminder (07:00) once each on the zone's clock.
func TestNextRunAcrossDST(t *testing.T) {
	loc := berlin(t)
	list := jobs.Standard(jobs.Deps{})
	for _, day := range []string{"2027-03-28", "2027-10-31"} {
		d, err := time.ParseInLocation("2006-01-02", day, loc)
		if err != nil {
			t.Fatal(err)
		}
		runs := runsBetween(t, list, loc, d.Add(-12*time.Hour), d.AddDate(0, 0, 1).Add(12*time.Hour))
		for _, j := range list {
			zone := loc
			if j.UTC {
				zone = time.UTC
			}
			var onTheDay []time.Time
			for _, at := range runs[j.Name] {
				if at.In(zone).Format("2006-01-02") == day {
					onTheDay = append(onTheDay, at)
				}
			}
			if len(onTheDay) != 1 {
				t.Fatalf("%s: %d runs on %s: %v", j.Name, len(onTheDay), day, onTheDay)
			}
			for i := 1; i < len(runs[j.Name]); i++ {
				if gap := runs[j.Name][i].Sub(runs[j.Name][i-1]); gap < 23*time.Hour || gap > 25*time.Hour {
					t.Errorf("%s: %v between runs", j.Name, gap)
				}
			}
			if j.UTC && (onTheDay[0].UTC().Hour() != 0 || onTheDay[0].UTC().Minute() != 0) {
				t.Errorf("%s runs at %s UTC", j.Name, onTheDay[0].UTC().Format("15:04"))
			}
		}
		// On the spring day 02:00 does not exist: the backup runs when the clocks say 03:00
		if day == "2027-03-28" {
			for _, r := range runs["backup"] {
				if at := r.In(loc); at.Format("2006-01-02") == day && (at.Hour() != 3 || at.Minute() != 0) {
					t.Errorf("the backup on %s runs at %s", day, at.Format("15:04"))
				}
			}
		}
	}
}

// The app's day is the UTC day: the reset runs when the UTC date changes, whatever the family's zone says
func TestResetJobRunsAtUTCMidnight(t *testing.T) {
	loc := berlin(t)
	reset := job(t, jobs.Standard(jobs.Deps{}), "daily-reset")
	after := time.Date(2027, 1, 14, 22, 30, 0, 0, time.UTC) // 23:30 in Berlin
	want := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	if got := reset.NextRun(after, loc); !got.Equal(want) {
		t.Fatalf("next reset = %s, want %s", got.UTC(), want)
	}
	// and running it at that moment makes that day's instances where there were none
	s := apitest.New(t)
	s.InsertUser("Kim", "Child")
	s.InsertTask(apitest.Task{Name: "Beds", RoleID: s.RoleID("Child"), DefaultDueTime: "18:00"})
	s.Clock.Set(want)
	d := jobs.Deps{DB: s.DB, Clock: s.Clock}
	if err := d.DailyReset(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := s.Count("SELECT count(*) FROM task_instances WHERE date(due_time) = '2027-01-15'"); n != 1 {
		t.Fatalf("%d instances for 2027-01-15, want 1", n)
	}
}

func TestNextIsTheFirstRunAfterTheInstant(t *testing.T) {
	loc := berlin(t)
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ after, want string }{
		{"2026-12-19 06:59:59", "2026-12-19 07:00:00"},
		{"2026-12-19 07:00:00", "2026-12-20 07:00:00"}, // exactly at the time: that run is done
		{"2026-12-19 07:00:01", "2026-12-20 07:00:00"},
		{"2026-12-31 23:59:59", "2027-01-01 07:00:00"},
		{"2026-12-19 00:00:00", "2026-12-19 07:00:00"},
	} {
		if got := jobs.Next(at(c.after), loc, 7, 0); !got.Equal(at(c.want)) {
			t.Errorf("Next(%s) = %s, want %s", c.after, got.In(loc), c.want)
		}
	}
	// the zone decides the day, not UTC: 23:30 UTC on the 18th is 00:30 on the 19th in Berlin
	utc := time.Date(2026, 12, 18, 23, 30, 0, 0, time.UTC)
	if got := jobs.Next(utc, loc, 0, 0); !got.Equal(at("2026-12-20 00:00:00")) {
		t.Errorf("Next(00:30 Berlin) = %s", got.In(loc))
	}
}

func TestMidnightJobCreatesTasksWithoutPush(t *testing.T) {
	s := apitest.New(t)
	rec := &recorder{}
	kim := s.InsertUser("Kim", "Child")
	s.InsertTask(apitest.Task{Name: "Beds", RoleID: s.RoleID("Child"), DefaultDueTime: "18:00"})
	list := jobs.Standard(jobs.Deps{DB: s.DB, Clock: s.Clock, Push: rec})
	if err := job(t, list, "daily-reset").Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := s.Count("SELECT count(*) FROM task_instances WHERE user_id = ? AND status = 'PENDING'", kim); n != 1 {
		t.Fatalf("%d instances made, want 1", n)
	}
	if len(rec.sent) != 0 {
		t.Fatalf("pushes at midnight: %v", rec.sent)
	}
	// Run again the same day: nothing new, still no push
	if err := job(t, list, "daily-reset").Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := s.Count("SELECT count(*) FROM task_instances"); n != 1 || len(rec.sent) != 0 {
		t.Fatalf("%d instances, pushes %v", n, rec.sent)
	}
}

func TestReminderAt0700PushesStillPending(t *testing.T) {
	s := apitest.New(t)
	rec := &recorder{}
	kim, lea, max, off := s.InsertUser("Kim", "Child"), s.InsertUser("Lea", "Child"), s.InsertUser("Max", "Child"), s.InsertUser("Off", "Child")
	s.Exec("UPDATE users SET notifications_enabled = 0 WHERE id = ?", off)
	s.InsertTask(apitest.Task{Name: "Beds", RoleID: s.RoleID("Child"), DefaultDueTime: "18:00"})
	list := jobs.Standard(jobs.Deps{DB: s.DB, Clock: s.Clock, Push: rec})
	if err := job(t, list, "daily-reset").Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Lea did hers before seven (done, so no reminder), Max's is waiting for a parent's review (not pending)
	s.Exec("UPDATE task_instances SET status = 'COMPLETED' WHERE user_id = ?", lea)
	s.Exec("UPDATE task_instances SET status = 'PENDING_REVIEW' WHERE user_id = ?", max)
	if err := job(t, list, "reminder").Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []sent{{kim, "Your Daily Chores Await!", "Hi Kim, you have uncompleted daily chores waiting for you."}}
	if fmt.Sprint(rec.sent) != fmt.Sprint(want) {
		t.Fatalf("pushes = %v, want %v", rec.sent, want)
	}
}

func TestReminderCompletedThroughTheApiBeforeSevenGetsNone(t *testing.T) {
	s := apitest.New(t)
	rec := &recorder{}
	s.AddPerson("Kim", "Child")
	s.InsertTask(apitest.Task{Name: "Beds", RoleID: s.RoleID("Child"), DefaultDueTime: "18:00"})
	list := jobs.Standard(jobs.Deps{DB: s.DB, Clock: s.Clock, Push: rec})
	if err := job(t, list, "daily-reset").Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	var instance int64
	if err := s.DB.Conn.QueryRow("SELECT id FROM task_instances").Scan(&instance); err != nil {
		t.Fatal(err)
	}
	if r := s.As("Kim").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil); r.Status != 200 {
		t.Fatalf("complete: %d %s", r.Status, r.Body)
	}
	if err := job(t, list, "reminder").Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(rec.sent) != 0 {
		t.Fatalf("pushes = %v", rec.sent)
	}
}

func TestReminderWithPushOffDoesNothing(t *testing.T) {
	s := apitest.New(t)
	s.InsertUser("Kim", "Child")
	for _, list := range [][]jobs.Job{jobs.Standard(jobs.Deps{DB: s.DB, Clock: s.Clock}), jobs.Standard(jobs.Deps{DB: s.DB, Clock: s.Clock, Push: off{}})} {
		if err := job(t, list, "reminder").Run(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

type off struct{}

func (off) Enabled() bool { return false }
func (off) SendToUser(context.Context, int64, string, string) error {
	panic("a disabled sender must not be asked to send")
}

func TestBackupJobCopiesTheDatabaseAndCleansOld(t *testing.T) {
	s := apitest.New(t)
	old := filepath.Join(s.Backups.Dir, "chorespec_mvp_20200101_000000.db")
	if err := os.WriteFile(old, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * 24 * time.Hour)
	os.Chtimes(old, past, past)
	list := jobs.Standard(jobs.Deps{DB: s.DB, Clock: s.Clock, Backups: s.Backups})
	if err := job(t, list, "backup").Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(s.Backups.Dir, "chorespec_mvp_*.db"))
	if len(files) != 1 || files[0] == old {
		t.Fatalf("backups = %v, want one new and the 10-day-old one gone", files)
	}
}

// the loop: a fake clock the sleep moves on; each job runs once a day, in order
func TestSchedulerRunsEachJobOnceADayAtItsTime(t *testing.T) {
	loc := berlin(t)
	start := time.Date(2027, 3, 27, 12, 0, 0, 0, loc)
	clk := clock.NewFixed(start)
	var mu sync.Mutex
	var log []string
	record := func(name string) func(context.Context) error {
		return func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			log = append(log, clk.Now().In(loc).Format("01-02 15:04")+" "+name)
			return nil
		}
	}
	list := []jobs.Job{
		{Name: "daily-reset", Hour: 0, UTC: true, Run: record("reset")},
		{Name: "backup", Hour: 2, Run: func(context.Context) error { record("backup")(nil); return errors.New("broken") }}, // a failing job
		{Name: "reminder", Hour: 7, Run: record("reminder")},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sched := &jobs.Scheduler{Loc: loc, Clock: clk, Jobs: list, Sleep: func(ctx context.Context, d time.Duration) error {
		if clk.Now().Add(d).After(start.AddDate(0, 0, 2)) {
			cancel()
			return ctx.Err()
		}
		clk.Advance(d)
		return nil
	}}
	done := make(chan struct{})
	go func() { sched.Run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the scheduler does not stop")
	}
	want := []string{
		"03-28 01:00 reset", "03-28 03:00 backup", "03-28 07:00 reminder", // reset: 00:00 UTC; the spring day has no 02:00
		"03-29 02:00 reset", "03-29 02:00 backup", "03-29 07:00 reminder",
	}
	if fmt.Sprint(log) != fmt.Sprint(want) {
		t.Fatalf("runs = %v\nwant   %v", log, want)
	}
}
