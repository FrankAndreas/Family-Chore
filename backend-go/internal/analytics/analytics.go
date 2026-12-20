// Package analytics is the read-only statistics of the family dashboard (Python's routers/analytics.py).
//
// A day is the UTC day, as Python's datetime.now(timezone.utc).date(), and completions are grouped by SQLite's date()
// of the stored text, as Python's func.date(...) does. The week is today and the six days before.
package analytics

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// Deps is what the routes need.
type Deps struct {
	DB    *db.DB
	Auth  *auth.Auth
	Clock clock.Clock
}

const dayLayout = "2006-01-02"

// PointsDistributionEntry is one person's share in the fairness chart.
type PointsDistributionEntry struct {
	Name  string `json:"name"`
	Value int64  `json:"value"`
	Role  string `json:"role"`
}

// HeatmapDay is a day's completions of one person.
type HeatmapDay struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

// UserHeatmap is the days of one person.
type UserHeatmap struct {
	UserID   int64        `json:"user_id"`
	Nickname string       `json:"nickname"`
	Days     []HeatmapDay `json:"days"`
}

// HeatmapResponse has every active person's days.
type HeatmapResponse struct {
	Users []UserHeatmap `json:"users"`
}

// StreakInfo is a person's streak.
type StreakInfo struct {
	Nickname      string `json:"nickname"`
	CurrentStreak int64  `json:"current_streak"`
}

// TopPerformer is who completed the most tasks this week.
type TopPerformer struct {
	Nickname string `json:"nickname"`
	Count    int64  `json:"count"`
}

// Summary is the dashboard's numbers.
type Summary struct {
	WeekTotalTasks int64         `json:"week_total_tasks"`
	TopPerformer   *TopPerformer `json:"top_performer"`
	Streaks        []StreakInfo  `json:"streaks"`
}

// HeatmapTaskDetail is one completed task of a day.
type HeatmapTaskDetail struct {
	TaskName    string `json:"task_name"`
	BasePoints  int64  `json:"base_points"`
	CompletedAt string `json:"completed_at"`
}

// HeatmapDayDetails is what one person completed on one day.
type HeatmapDayDetails struct {
	UserID   int64               `json:"user_id"`
	Nickname string              `json:"nickname"`
	Date     string              `json:"date"`
	Tasks    []HeatmapTaskDetail `json:"tasks"`
}

// strptime's "%Y-%m-%d": a four-digit year, a month and a day with or without the leading zero (a day may have a
// leading space).
var strptimeDate = regexp.MustCompile(`^(\d{4})-(1[0-2]|0[1-9]|[1-9])-(3[01]|[12]\d|0[1-9]|[1-9]| [1-9])$`)

// validDay says whether datetime.strptime(s, "%Y-%m-%d") reads s.
func validDay(s string) bool {
	m := strptimeDate.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(strings.TrimSpace(m[3]))
	if y < 1 {
		return false
	}
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	return t.Day() == d && int(t.Month()) == mo
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"analytics"}
	today := func() time.Time { return d.Clock.Now().UTC() }

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_weekly_activity", Method: http.MethodGet, Path: "/analytics/weekly", Tags: tags,
		Summary: "Get Weekly Activity", Description: "Returns task completion counts for the last 7 days, grouped by user.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body []map[string]any }, error) {
		sevenDaysAgo := today().AddDate(0, 0, -6)
		results, err := d.DB.Q.CompletedPerDayAndPerson(ctx, sevenDaysAgo.Format(dayLayout))
		if err != nil {
			return nil, err
		}
		// Initialize data structure for the last 7 days
		dataMap := map[string]map[string]int64{}
		var days []string
		for i := range 7 {
			day := sevenDaysAgo.AddDate(0, 0, i).Format(dayLayout)
			dataMap[day] = map[string]int64{}
			days = append(days, day)
		}
		// Fill in the query results
		for _, r := range results {
			if counts, ok := dataMap[r.Day]; ok {
				counts[r.Nickname] = r.Cnt
			}
		}
		// Format for frontend (the days are in order already)
		out := make([]map[string]any, 0, 7)
		for _, day := range days {
			entry := map[string]any{"date": day}
			for nickname, n := range dataMap[day] {
				entry[nickname] = n
			}
			out = append(out, entry)
		}
		return &struct{ Body []map[string]any }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_points_distribution", Method: http.MethodGet, Path: "/analytics/distribution", Tags: tags,
		Summary:     "Get Points Distribution",
		Description: "Returns the distribution of lifetime points among all users.\nUseful for 'Fairness' pie charts.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body []PointsDistributionEntry }, error) {
		rows, err := d.DB.Q.ActiveUsersWithRole(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]PointsDistributionEntry, 0, len(rows))
		for _, row := range rows {
			out = append(out, PointsDistributionEntry{Name: row.User.Nickname, Value: row.User.LifetimePoints, Role: row.Role.Name})
		}
		return &struct{ Body []PointsDistributionEntry }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_heatmap_data", Method: http.MethodGet, Path: "/analytics/heatmap", Tags: tags,
		Summary:     "Get Heatmap Data",
		Description: "Returns per-user, per-day task completion counts for heatmap visualisation.",
	}, func(ctx context.Context, in *struct {
		Days int64 `query:"days" default:"30" minimum:"7" maximum:"90" doc:"Number of days of history"`
	}) (*struct{ Body HeatmapResponse }, error) {
		start := today().AddDate(0, 0, -int(in.Days-1))
		dateRange := make([]string, 0, in.Days)
		for i := range int(in.Days) {
			dateRange = append(dateRange, start.AddDate(0, 0, i).Format(dayLayout))
		}
		results, err := d.DB.Q.CompletedPerPersonAndDay(ctx, start.Format(dayLayout))
		if err != nil {
			return nil, err
		}
		// Index results by (user_id, date_str)
		counts := map[int64]map[string]int64{}
		for _, r := range results {
			if counts[r.UserID] == nil {
				counts[r.UserID] = map[string]int64{}
			}
			counts[r.UserID][r.Day] = r.Cnt
		}
		// Build response for every active user (the family hub lists them)
		users, err := d.DB.Q.ActiveUsers(ctx)
		if err != nil {
			return nil, err
		}
		out := HeatmapResponse{Users: make([]UserHeatmap, 0, len(users))}
		for _, user := range users {
			days := make([]HeatmapDay, 0, len(dateRange))
			for _, day := range dateRange {
				days = append(days, HeatmapDay{Date: day, Count: counts[user.ID][day]})
			}
			out.Users = append(out.Users, UserHeatmap{UserID: user.ID, Nickname: user.Nickname, Days: days})
		}
		return &struct{ Body HeatmapResponse }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_analytics_summary", Method: http.MethodGet, Path: "/analytics/summary", Tags: tags,
		Summary:     "Get Analytics Summary",
		Description: "Returns aggregated summary stats: total tasks this week, top performer, and streaks.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body Summary }, error) {
		weekStart := today().AddDate(0, 0, -6).Format(dayLayout)
		total, err := d.DB.Q.CompletedSince(ctx, weekStart)
		if err != nil {
			return nil, err
		}
		perUser, err := d.DB.Q.CompletedPerNickname(ctx, weekStart)
		if err != nil {
			return nil, err
		}
		out := Summary{WeekTotalTasks: total, Streaks: []StreakInfo{}}
		if len(perUser) > 0 {
			out.TopPerformer = &TopPerformer{Nickname: perUser[0].Nickname, Count: perUser[0].Cnt}
		}
		// Streak leaderboard (all users, sorted desc)
		users, err := d.DB.Q.ActiveUsersByStreak(ctx)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			out.Streaks = append(out.Streaks, StreakInfo{Nickname: u.Nickname, CurrentStreak: u.CurrentStreak})
		}
		return &struct{ Body Summary }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "get_heatmap_day_details", Method: http.MethodGet, Path: "/analytics/heatmap/details", Tags: tags,
		Summary:     "Get Heatmap Day Details",
		Description: "Returns the list of completed tasks for a specific user on a specific date.\nUsed when clicking a heatmap cell.",
	}, func(ctx context.Context, in *struct {
		UserID int64  `query:"user_id" required:"true" doc:"User ID"`
		Date   string `query:"date" doc:"Date in YYYY-MM-DD format"`
	}) (*struct{ Body HeatmapDayDetails }, error) {
		// An empty date is a date that is there (Huma would call it missing): Python answers 400 for it
		if !auth.Request(ctx).URL.Query().Has("date") {
			return nil, &apierr.Error{Status: http.StatusUnprocessableEntity, Detail: []apierr.ValidationItem{
				{Type: "missing", Loc: []any{"query", "date"}, Msg: "Field required"},
			}}
		}
		if auth.User(ctx).ID != in.UserID && !auth.IsAdmin(ctx) {
			return nil, apierr.New(http.StatusForbidden, "Not authorized", nil)
		}
		if !validDay(in.Date) {
			return nil, apierr.New(http.StatusBadRequest, "date must be in YYYY-MM-DD format", nil)
		}
		user, err := d.DB.Q.GetUser(ctx, in.UserID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, apierr.New(http.StatusNotFound, "User not found", nil)
			}
			return nil, err
		}
		rows, err := d.DB.Q.CompletedOnDay(ctx, q.CompletedOnDayParams{UserID: in.UserID, Day: in.Date})
		if err != nil {
			return nil, err
		}
		out := HeatmapDayDetails{UserID: in.UserID, Nickname: user.Nickname, Date: in.Date, Tasks: make([]HeatmapTaskDetail, 0, len(rows))}
		for _, row := range rows {
			completed := ""
			if row.TaskInstance.CompletedAt.Valid {
				completed = row.TaskInstance.CompletedAt.V.ISO()
			}
			out.Tasks = append(out.Tasks, HeatmapTaskDetail{TaskName: row.Task.Name, BasePoints: row.Task.BasePoints, CompletedAt: completed})
		}
		return &struct{ Body HeatmapDayDetails }{out}, nil
	})
}
