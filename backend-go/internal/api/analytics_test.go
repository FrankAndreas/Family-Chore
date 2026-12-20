package api_test

// tests/unit/test_analytics.py, and the day boundaries: a day is the family's day (the clock's zone), not the UTC day
// Python grouped by.

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func completedAt(s *apitest.Server, task, user int64, at time.Time) {
	s.T().Helper()
	s.Exec(`INSERT INTO task_instances (task_id, user_id, due_time, status, completed_at) VALUES (?, ?, ?, 'COMPLETED', ?)`,
		task, user, at.Format("2006-01-02 15:04:05.000000"), at.Format("2006-01-02 15:04:05.000000"))
}

func dayStr(at time.Time, back int) string { return at.AddDate(0, 0, -back).Format("2006-01-02") }

func TestWeeklyActivityReturnsCorrectData(t *testing.T) {
	s := apitest.New(t)
	user := s.AddPerson("AnalyticsUser", "Child")
	task := s.InsertTask(apitest.Task{Name: "Dummy Task", Description: "A test task", BasePoints: 10, DefaultDueTime: "17:00"})
	now := apitest.Today
	completedAt(s, task, user, now)                   // Today (included)
	completedAt(s, task, user, now.AddDate(0, 0, -1)) // Yesterday (included)
	completedAt(s, task, user, now.AddDate(0, 0, -8)) // 8 days ago (excluded)

	response := s.As(admin).Get("/analytics/weekly")
	wantStatus(t, response, 200)
	data := response.List()
	if len(data) != 7 { // Last 7 days
		t.Fatalf("days = %d", len(data))
	}
	today, yesterday := dayStr(now, 0), dayStr(now, 1)
	foundToday, foundYesterday := false, false
	for _, entry := range data {
		switch entry["date"] {
		case today:
			if entry["AnalyticsUser"] != 1.0 {
				t.Fatalf("today = %v", entry)
			}
			foundToday = true
		case yesterday:
			if entry["AnalyticsUser"] != 1.0 {
				t.Fatalf("yesterday = %v", entry)
			}
			foundYesterday = true
		default:
			if v, ok := entry["AnalyticsUser"]; ok && v != 0.0 {
				t.Fatalf("entry = %v", entry)
			}
		}
	}
	if !foundToday || !foundYesterday {
		t.Fatalf("days = %v", data)
	}
	if data[0]["date"] != dayStr(now, 6) || data[6]["date"] != today { // oldest first
		t.Fatalf("order = %v ... %v", data[0], data[6])
	}
}

func TestPointsDistributionReturnsCorrectData(t *testing.T) {
	s := apitest.New(t)
	high, low := s.AddPerson("UserHigh", "Child"), s.AddPerson("UserLow", "Child")
	s.Exec("UPDATE users SET current_points = 100, lifetime_points = 1000 WHERE id = ?", high)
	s.Exec("UPDATE users SET current_points = 50, lifetime_points = 200 WHERE id = ?", low)

	response := s.As(admin).Get("/analytics/distribution")
	wantStatus(t, response, 200)
	find := func(name string) map[string]any {
		for _, item := range response.List() {
			if item["name"] == name {
				return item
			}
		}
		return nil
	}
	if u := find("UserHigh"); u == nil || u["value"] != 1000.0 || u["role"] != "Child" {
		t.Fatalf("high = %v", u)
	}
	if u := find("UserLow"); u == nil || u["value"] != 200.0 {
		t.Fatalf("low = %v", u)
	}
}

func TestHeatmapReturnsCorrectDaysAndCounts(t *testing.T) {
	s := apitest.New(t)
	user := s.AddPerson("HeatmapUser", "Child")
	task := s.InsertTask(apitest.Task{Name: "Heatmap Task", Description: "For heatmap testing", BasePoints: 5, DefaultDueTime: "08:00"})
	now := apitest.Today
	completedAt(s, task, user, now)                    // today (included)
	completedAt(s, task, user, now.AddDate(0, 0, -5))  // 5 days ago (included in the default 30-day window)
	completedAt(s, task, user, now.AddDate(0, 0, -40)) // 40 days ago (excluded from the 30-day window)

	response := s.As(admin).Get("/analytics/heatmap?days=30")
	wantStatus(t, response, 200)
	var heatmapUser map[string]any
	for _, u := range response.JSON()["users"].([]any) {
		if u.(map[string]any)["nickname"] == "HeatmapUser" {
			heatmapUser = u.(map[string]any)
		}
	}
	if heatmapUser == nil {
		t.Fatalf("answer = %s", response.Body)
	}
	days := heatmapUser["days"].([]any)
	if len(days) != 30 {
		t.Fatalf("days = %d", len(days))
	}
	countOf := func(date string) any {
		for _, d := range days {
			if d.(map[string]any)["date"] == date {
				return d.(map[string]any)["count"]
			}
		}
		return nil
	}
	if countOf(dayStr(now, 0)) != 1.0 || countOf(dayStr(now, 5)) != 1.0 {
		t.Fatalf("days = %v", days)
	}
	// The 40-days-ago task should NOT appear in any of the 30 days
	total := 0.0
	for _, d := range days {
		total += d.(map[string]any)["count"].(float64)
	}
	if total != 2 {
		t.Fatalf("total = %v", total)
	}
	if days[0].(map[string]any)["date"] != dayStr(now, 29) {
		t.Fatalf("first day = %v", days[0])
	}
	// The window is 7 to 90 days
	for _, days := range []int{6, 91} {
		wantStatus(t, s.As(admin).Get(fmt.Sprintf("/analytics/heatmap?days=%d", days)), 422)
	}
	if got := len(s.As(admin).Get("/analytics/heatmap").JSON()["users"].([]any)[0].(map[string]any)["days"].([]any)); got != 30 {
		t.Fatalf("default days = %d", got)
	}
}

func TestSummaryReturnsStreaksAndTopPerformer(t *testing.T) {
	s := apitest.New(t)
	alice, bob := s.AddPerson("SummaryAlice", "Child"), s.AddPerson("SummaryBob", "Child")
	s.Exec("UPDATE users SET current_streak = 5 WHERE id = ?", alice)
	s.Exec("UPDATE users SET current_streak = 2 WHERE id = ?", bob)
	task := s.InsertTask(apitest.Task{Name: "Summary Task", Description: "For summary testing", BasePoints: 10, DefaultDueTime: "09:00"})
	// Alice completes 3 tasks this week, Bob completes 1
	for range 3 {
		completedAt(s, task, alice, apitest.Today)
	}
	completedAt(s, task, bob, apitest.Today)

	response := s.As(admin).Get("/analytics/summary")
	wantStatus(t, response, 200)
	data := response.JSON()
	if data["week_total_tasks"].(float64) < 4 { // at least our 4
		t.Fatalf("answer = %s", response.Body)
	}
	// Top performer should be Alice
	top := data["top_performer"].(map[string]any)
	if top["nickname"] != "SummaryAlice" || top["count"].(float64) < 3 {
		t.Fatalf("top = %v", top)
	}
	// Streaks should be ordered desc: Alice (5) before Bob (2)
	var order []string
	streaks := map[string]float64{}
	for _, entry := range data["streaks"].([]any) {
		e := entry.(map[string]any)
		order = append(order, e["nickname"].(string))
		streaks[e["nickname"].(string)] = e["current_streak"].(float64)
	}
	if streaks["SummaryAlice"] != 5 || streaks["SummaryBob"] != 2 || order[0] != "SummaryAlice" || order[1] != "SummaryBob" {
		t.Fatalf("streaks = %v", data["streaks"])
	}
}

func TestSummaryOfAnEmptyWeek(t *testing.T) {
	s := apitest.New(t)
	adminID(t, s)
	r := s.As(admin).Get("/analytics/summary")
	wantStatus(t, r, 200)
	if got := r.JSON(); got["week_total_tasks"] != 0.0 || got["top_performer"] != nil || len(got["streaks"].([]any)) != 1 {
		t.Fatalf("answer = %s", r.Body)
	}
}

func TestHeatmapDayDetailsReturnsTaskNames(t *testing.T) {
	s := apitest.New(t)
	user := s.AddPerson("DetailUser", "Child")
	a := s.InsertTask(apitest.Task{Name: "Wash Dishes", Description: "Detail test A", BasePoints: 10, DefaultDueTime: "08:00"})
	b := s.InsertTask(apitest.Task{Name: "Vacuum Room", Description: "Detail test B", BasePoints: 15, DefaultDueTime: "09:00"})
	now := apitest.Today
	completedAt(s, a, user, now)
	completedAt(s, b, user, now)

	today := now.Format("2006-01-02")
	response := s.As(admin).Get(fmt.Sprintf("/analytics/heatmap/details?user_id=%d&date=%s", user, today))
	wantStatus(t, response, 200)
	data := response.JSON()
	if data["nickname"] != "DetailUser" || data["date"] != today || len(data["tasks"].([]any)) != 2 {
		t.Fatalf("answer = %s", response.Body)
	}
	points := map[string]float64{}
	for _, task := range data["tasks"].([]any) {
		points[task.(map[string]any)["task_name"].(string)] = task.(map[string]any)["base_points"].(float64)
		if task.(map[string]any)["completed_at"] != "2026-12-19T12:00:00" {
			t.Fatalf("task = %v", task)
		}
	}
	if points["Wash Dishes"] != 10 || points["Vacuum Room"] != 15 {
		t.Fatalf("points = %v", points)
	}
}

func TestHeatmapDetailsInvalidDateReturns400(t *testing.T) {
	// An invalid date string should return 400, not silently return empty results
	s := apitest.New(t)
	user := s.AddPerson("DateCheckUser", "Child")
	resp := s.As(admin).Get(fmt.Sprintf("/analytics/heatmap/details?user_id=%d&date=not-a-date", user))
	wantStatus(t, resp, 400)
	if detail, _ := resp.Detail().(string); !contains(detail, "YYYY-MM-DD") {
		t.Fatalf("detail = %v", resp.Detail())
	}
}

func TestHeatmapDetailsUnknownUserReturns404(t *testing.T) {
	s := apitest.New(t)
	wantStatus(t, s.As(admin).Get("/analytics/heatmap/details?user_id=99999&date=2024-01-01"), 404)
}

// What the day boundaries are.

func TestADayIsTheFamilysDayNearMidnight(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := apitest.New(t)
	user := s.AddPerson("Night", "Child")
	task := s.InsertTask(apitest.Task{Name: "T", BasePoints: 1, DefaultDueTime: "10:00"})
	// 00:30 on the 20th in Berlin (23:30 UTC on the 19th): the week is the 14th to the 20th
	s.Clock.Set(time.Date(2026, 12, 20, 0, 30, 0, 0, berlin))
	completedAt(s, task, user, time.Date(2026, 12, 19, 23, 15, 0, 0, time.UTC))  // 00:15 on the 20th: the last day
	completedAt(s, task, user, time.Date(2026, 12, 13, 23, 0, 0, 0, time.UTC))   // 00:00 on the 14th: the first day
	completedAt(s, task, user, time.Date(2026, 12, 13, 22, 59, 59, 0, time.UTC)) // 23:59:59 on the 13th: before the week
	weekly := s.As(admin).Get("/analytics/weekly").List()
	if weekly[0]["date"] != "2026-12-14" || weekly[6]["date"] != "2026-12-20" || weekly[0]["Night"] != 1.0 || weekly[6]["Night"] != 1.0 {
		t.Fatalf("weekly = %v", weekly)
	}
	summary := s.As(admin).Get("/analytics/summary").JSON()
	if summary["week_total_tasks"] != 2.0 || summary["top_performer"].(map[string]any)["count"] != 2.0 {
		t.Fatalf("summary = %v", summary)
	}
	heat := s.As(admin).Get("/analytics/heatmap?days=7").JSON()["users"].([]any)[0].(map[string]any)["days"].([]any)
	first, last := heat[0].(map[string]any), heat[6].(map[string]any)
	if first["date"] != "2026-12-14" || first["count"] != 1.0 || last["date"] != "2026-12-20" || last["count"] != 1.0 {
		t.Fatalf("heatmap = %v", heat)
	}
	// The details of a cell are that family day's tasks, with completed_at still the UTC instant
	details := func(date string) []any {
		return s.As(admin).Get(fmt.Sprintf("/analytics/heatmap/details?user_id=%d&date=%s", user, date)).JSON()["tasks"].([]any)
	}
	if got := details("2026-12-20"); len(got) != 1 || got[0].(map[string]any)["completed_at"] != "2026-12-19T23:15:00" {
		t.Fatalf("details of the 20th = %v", got)
	}
	if got := details("2026-12-19"); len(got) != 0 {
		t.Fatalf("details of the 19th = %v", got)
	}
	if got := details("2026-12-13"); len(got) != 1 {
		t.Fatalf("details of the 13th = %v", got)
	}
}

func TestDetailsDateIsADay(t *testing.T) {
	s := apitest.New(t)
	user := s.AddPerson("Match", "Child")
	task := s.InsertTask(apitest.Task{Name: "T", BasePoints: 1, DefaultDueTime: "10:00"})
	completedAt(s, task, user, time.Date(2026, 1, 5, 23, 59, 59, 0, time.UTC))
	details := func(date string) *apitest.Response {
		return s.As(admin).Get(fmt.Sprintf("/analytics/heatmap/details?user_id=%d&date=%s", user, url.QueryEscape(date)))
	}
	if got := details("2026-01-05").JSON()["tasks"].([]any); len(got) != 1 {
		t.Fatalf("tasks = %v", got)
	}
	if got := details("2026-01-06").JSON()["tasks"].([]any); len(got) != 0 {
		t.Fatalf("tasks = %v", got)
	}
	// strptime reads "2026-1-5" and "2026-01- 5": the same day (Python matched the text and found nothing)
	for _, date := range []string{"2026-1-5", "2026-01- 5"} {
		r := details(date)
		wantStatus(t, r, 200)
		if got := r.JSON()["tasks"].([]any); len(got) != 1 {
			t.Fatalf("%q: tasks = %v", date, got)
		}
	}
	for _, date := range []string{"2026-02-30", "2026-13-01", "26-01-05", "2026-01-05T00:00", "", " 2026-01-05", "0000-01-01"} {
		wantStatus(t, details(date), 400)
	}
	// Who may look
	kim := s.AddPerson("Kim", "Child")
	wantError(t, s.As("Kim").Get(fmt.Sprintf("/analytics/heatmap/details?user_id=%d&date=2026-01-05", user)), 403, "Not authorized")
	wantStatus(t, s.As("Kim").Get(fmt.Sprintf("/analytics/heatmap/details?user_id=%d&date=2026-01-05", kim)), 200)
	wantStatus(t, s.As(admin).Get("/analytics/heatmap/details?user_id=1"), 422)
	// The 403 comes before the date check and the 400 before the unknown person
	wantError(t, s.As("Kim").Get(fmt.Sprintf("/analytics/heatmap/details?user_id=%d&date=bad", user)), 403, "Not authorized")
	wantStatus(t, s.As(admin).Get("/analytics/heatmap/details?user_id=99999&date=bad"), 400)
}

func TestAnalyticsNeedALogin(t *testing.T) {
	s := apitest.New(t)
	for _, path := range []string{"/analytics/weekly", "/analytics/distribution", "/analytics/heatmap", "/analytics/summary", "/analytics/heatmap/details?user_id=1&date=2026-01-01"} {
		wantStatus(t, s.Do("GET", path, nil), 401)
	}
}

func TestTheHeatmapDaysAcrossTheSpringClockChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := apitest.New(t)
	user := s.AddPerson("Spring", "Child")
	task := s.InsertTask(apitest.Task{Name: "T", BasePoints: 1, DefaultDueTime: "10:00"})
	s.Clock.Set(time.Date(2027, 4, 2, 12, 0, 0, 0, berlin))
	completedAt(s, task, user, time.Date(2027, 3, 28, 22, 30, 0, 0, time.UTC)) // 00:30 on the 29th, summer time
	completedAt(s, task, user, time.Date(2027, 3, 27, 23, 30, 0, 0, time.UTC)) // 00:30 on the 28th, winter time
	heat := s.As(admin).Get("/analytics/heatmap?days=7").JSON()["users"].([]any)[0].(map[string]any)["days"].([]any)
	var got []string
	for _, d := range heat {
		day := d.(map[string]any)
		got = append(got, fmt.Sprintf("%s:%v", day["date"], day["count"]))
	}
	want := "[2027-03-27:0 2027-03-28:1 2027-03-29:1 2027-03-30:0 2027-03-31:0 2027-04-01:0 2027-04-02:0]"
	if fmt.Sprint(got) != want {
		t.Fatalf("heatmap = %v\nwant      %s", got, want)
	}
}
