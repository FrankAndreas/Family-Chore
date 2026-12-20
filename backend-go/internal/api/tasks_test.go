package api_test

// The task routes (tests/unit/test_router_tasks.py; the Python client is logged in as the admin) and what the routes do
// that its tests don't say: who may complete and review, the notifications, the live events and the pushes.

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func taskBody(over map[string]any) map[string]any {
	body := map[string]any{
		"name": "APITask", "description": "Desc", "base_points": 100, "schedule_type": "daily", "default_due_time": "12:00",
	}
	for k, v := range over {
		body[k] = v
	}
	return body
}

func createTaskVia(t *testing.T, s *apitest.Server, over map[string]any) map[string]any {
	t.Helper()
	r := s.As(admin).Do("POST", "/tasks/", taskBody(over))
	wantStatus(t, r, 200)
	return r.JSON()
}

func id(m map[string]any) int64 { return int64(m["id"].(float64)) }

func TestCreateTaskApi(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Do("POST", "/tasks/", map[string]any{
		"name": "APITask", "description": "Desc", "base_points": 100, "assigned_role_id": s.RoleID("Contributor"),
		"schedule_type": "daily", "default_due_time": "12:00",
	})
	wantStatus(t, resp, 200)
	if resp.JSON()["name"] != "APITask" {
		t.Fatalf("task = %s", resp.Body)
	}
}

func TestGetTasksApi(t *testing.T) {
	s := apitest.New(t)
	wantStatus(t, s.As(admin).Get("/tasks/"), 200)
}

func TestUpdateTaskApi(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	// Create
	created := createTaskVia(t, s, map[string]any{"name": "ToUpdate", "base_points": 10, "assigned_role_id": s.RoleID("Admin"), "default_due_time": "10:00"})
	// Update
	resp := a.Do("PUT", fmt.Sprintf("/tasks/%d", id(created)), map[string]any{"name": "UpdatedName", "description": "Desc"})
	wantStatus(t, resp, 200)
	if resp.JSON()["name"] != "UpdatedName" {
		t.Fatalf("task = %s", resp.Body)
	}
	// Update non-existent
	wantStatus(t, a.Do("PUT", "/tasks/9999", map[string]any{"name": "Ghost"}), 404)
}

func TestDeleteTaskApi(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	created := createTaskVia(t, s, map[string]any{"name": "ToDelete", "base_points": 10, "assigned_role_id": s.RoleID("Admin"), "default_due_time": "10:00"})
	// Delete
	wantStatus(t, a.Do("DELETE", fmt.Sprintf("/tasks/%d", id(created)), nil), 200)
	// Verify gone
	for _, task := range a.Get("/tasks/").List() {
		if id(task) == id(created) {
			t.Fatal("the task is still listed")
		}
	}
	// Delete non-existent
	wantStatus(t, a.Do("DELETE", "/tasks/9999", nil), 404)
}

func TestExportTasksApi(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Get("/tasks/export")
	wantStatus(t, resp, 200)
	data := resp.JSON()
	if _, ok := data["tasks"]; !ok || data["version"] != "1.0" {
		t.Fatalf("export = %s", resp.Body)
	}
}

func TestImportTasksApi(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	payload := map[string]any{
		"tasks": []any{map[string]any{
			"name": "ImportedTask", "description": "Desc", "base_points": 50,
			"assigned_role": "Contributor", // Role name lookup
			"schedule_type": "daily", "default_due_time": "09:00",
		}},
		"skip_duplicates": true,
	}
	resp := a.Do("POST", "/tasks/import", payload)
	wantStatus(t, resp, 200)
	data := resp.JSON()
	if data["success"] != true || !slices.Contains(textsOf(data["created"]), "ImportedTask") {
		t.Fatalf("import = %s", resp.Body)
	}
	// Test duplicate skip
	resp = a.Do("POST", "/tasks/import", payload)
	wantStatus(t, resp, 200)
	if !slices.Contains(textsOf(resp.JSON()["skipped"]), "ImportedTask") {
		t.Fatalf("import = %s", resp.Body)
	}
}

// textsOf turns a JSON list of texts into one.
func textsOf(v any) []string {
	out := []string{}
	for _, item := range v.([]any) {
		out = append(out, item.(string))
	}
	return out
}

func TestCompleteTaskInstanceApi(t *testing.T) {
	s := apitest.New(t)
	// Setup: User, Task, Instance (the first role is Admin's, as in Python)
	role := s.RoleID("Admin")
	task := s.InsertTask(apitest.Task{Name: "InstTask", Description: "D", BasePoints: 10, RoleID: role, DefaultDueTime: "12:00"})
	user := s.InsertUser("InstUser", "Admin")
	instance := s.InsertInstance(task, user, apitest.Today, "PENDING")
	// Complete
	resp := s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil)
	wantStatus(t, resp, 200)
	if resp.JSON()["status"] != "COMPLETED" {
		t.Fatalf("instance = %s", resp.Body)
	}
	// Verify points
	if n := count(t, s, "SELECT current_points FROM users WHERE id = ?", user); n <= 0 {
		t.Fatalf("points = %d", n)
	}
	// Complete non-existent
	wantStatus(t, s.As(admin).Do("POST", "/tasks/9999/complete", nil), 404)
}

func TestGetUserDailyTasks(t *testing.T) {
	s := apitest.New(t)
	// We need a user ID: the admin's own
	users := s.As(admin).Get("/users/").List()
	resp := s.As(admin).Get(fmt.Sprintf("/tasks/daily/%d", id(users[0])))
	wantStatus(t, resp, 200)
	if got := resp.List(); got == nil {
		t.Fatalf("answer = %s", resp.Body)
	}
	if strings.TrimSpace(string(resp.Body)) != "[]" {
		t.Fatalf("empty list is %s, want []", resp.Body)
	}
}

func TestGetPendingTasks(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Get("/tasks/pending")
	wantStatus(t, resp, 200)
	if strings.TrimSpace(string(resp.Body)) != "[]" {
		t.Fatalf("answer = %s", resp.Body)
	}
}

func TestUploadPhotoForbiddenForOtherUser(t *testing.T) {
	t.Skip("POST /tasks/{id}/upload-photo comes with Task 4 (photos), which ports this test")
}

func TestPendingTasksDoNotShowTheAssigneesEmail(t *testing.T) {
	// The family dashboard lists every pending task with its person, for any logged-in person (also a child): the
	// person's e-mail address and look are not theirs to see
	s := apitest.New(t)
	role := s.RoleID("Admin")
	task := s.InsertTask(apitest.Task{Name: "Private", Description: "D", BasePoints: 5, RoleID: role, DefaultDueTime: "12:00"})
	user := s.InsertUser("WithMail", "Admin")
	s.Exec("UPDATE users SET email = 'with.mail@example.com', theme = 'pastel' WHERE id = ?", user)
	s.InsertInstance(task, user, apitest.Today, "PENDING")

	resp := s.As(admin).Get("/tasks/pending")
	wantStatus(t, resp, 200)
	var person map[string]any
	for _, item := range resp.List() {
		if int64(item["user_id"].(float64)) == user {
			person = asMap(t, item["user"])
		}
	}
	if person["nickname"] != "WithMail" {
		t.Fatalf("person = %v", person)
	}
	if _, ok := person["email"]; ok {
		t.Fatal("the e-mail address is shown")
	}
	if _, ok := person["theme"]; ok {
		t.Fatal("the look is shown")
	}
}

// New: the routes' own rules

func TestTheTaskRoutesAreBehindTheLogin(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("Kim", "Child")
	for _, route := range [][2]string{
		{"POST", "/tasks/"}, {"PUT", "/tasks/1"}, {"DELETE", "/tasks/1"}, {"GET", "/tasks/review-queue"},
		{"POST", "/tasks/1/review"}, {"GET", "/tasks/export"}, {"POST", "/tasks/import"}, {"POST", "/daily-reset/"},
	} {
		wantError(t, s.As("Kim").Do(route[0], route[1], map[string]any{}), 403, "Not enough permissions")
		wantError(t, s.Do(route[0], route[1], map[string]any{}), 401, "not_logged_in")
	}
	for _, path := range []string{"/tasks/", "/tasks/pending", fmt.Sprintf("/tasks/daily/%d", kid)} {
		wantStatus(t, s.As("Kim").Get(path), 200)
		wantError(t, s.Do("GET", path, nil), 401, "not_logged_in")
	}
	wantError(t, s.Do("POST", "/tasks/1/complete", nil), 401, "not_logged_in")
}

func TestATaskIsAnsweredAsPythonAnswersIt(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Do("POST", "/tasks/", map[string]any{"name": "Bare", "description": "D", "base_points": 7, "default_due_time": "08:30"})
	wantStatus(t, resp, 200)
	want := map[string]any{
		"name": "Bare", "description": "D", "base_points": 7.0, "assigned_role_id": nil, "schedule_type": "daily",
		"default_due_time": "08:30", "recurrence_min_days": nil, "recurrence_max_days": nil,
		"requires_photo_verification": false, "id": 1.0,
	}
	if got := resp.JSON(); !reflect.DeepEqual(got, want) {
		t.Fatalf("task = %v\nwant   %v", got, want)
	}
	// the stored row has 0 for the flag, not NULL
	if n := count(t, s, "SELECT count(*) FROM tasks WHERE requires_photo_verification = 0"); n != 1 {
		t.Fatalf("flag stored wrongly (%d rows)", n)
	}
	// and a list is [] when empty and ordered by id
	createTaskVia(t, s, map[string]any{"name": "Second"})
	if got := s.As(admin).Get("/tasks/").List(); len(got) != 2 || got[1]["name"] != "Second" {
		t.Fatalf("tasks = %v", got)
	}
}

func TestATaskThatBreaksTheRulesIs422(t *testing.T) {
	s := apitest.New(t)
	for name, over := range map[string]map[string]any{
		"empty name":      {"name": ""},
		"long name":       {"name": strings.Repeat("x", 101)},
		"no description":  {"description": ""},
		"no points":       {"base_points": 0},
		"too many points": {"base_points": 1001},
		"bad time":        {"default_due_time": "25:00"},
		"bad minute":      {"default_due_time": "17:60"},
		"words":           {"default_due_time": "Morning"},
		"unknown":         {"schedule_type": "monthly"},
		"weekly no day":   {"schedule_type": "weekly", "default_due_time": "12:00"},
		"recurring bare":  {"schedule_type": "recurring"},
		"backwards":       {"schedule_type": "recurring", "recurrence_min_days": 5, "recurrence_max_days": 3},
		"year":            {"schedule_type": "recurring", "recurrence_min_days": 0, "recurrence_max_days": 3},
		"null name":       {"name": nil},
	} {
		r := s.As(admin).Do("POST", "/tasks/", taskBody(over))
		if r.Status != 422 {
			t.Errorf("%s: status %d: %s", name, r.Status, r.Body)
		}
	}
	// missing keys
	r := s.As(admin).Do("POST", "/tasks/", map[string]any{"name": "x"})
	wantStatus(t, r, 422)
	if n := count(t, s, "SELECT count(*) FROM tasks"); n != 0 {
		t.Fatalf("%d tasks were stored", n)
	}
	// The model rule's answer: FastAPI's value_error at the body
	r = s.As(admin).Do("POST", "/tasks/", taskBody(map[string]any{"default_due_time": "25:00"}))
	item := asMap(t, asList(t, r.Detail())[0])
	if item["type"] != "value_error" || !reflect.DeepEqual(item["loc"], []any{"body"}) ||
		item["msg"] != "Value error, For daily tasks, default_due_time must be in HH:MM format (00:00-23:59)" {
		t.Fatalf("detail = %v", item)
	}
}

func TestCreatingATaskMakesTodaysInstancesAndSaysSo(t *testing.T) {
	broker := &recordingBroker{}
	s := apitest.New(t, apitest.WithEvents(broker))
	alice := s.AddPerson("Alice", "Child")
	s.AddPerson("Bea", "Teenager")
	created := createTaskVia(t, s, map[string]any{"name": "Dishes", "assigned_role_id": s.RoleID("Child"), "default_due_time": "18:30"})
	// one instance, for the Child, due today at the task's time
	var user int64
	var due, status string
	if err := s.DB.Conn.QueryRow("SELECT user_id, CAST(due_time AS TEXT), status FROM task_instances").Scan(&user, &due, &status); err != nil {
		t.Fatal(err)
	}
	if user != alice || due != "2026-12-19 18:30:00.000000" || status != "PENDING" || count(t, s, "SELECT count(*) FROM task_instances") != 1 {
		t.Fatalf("instance: %d %q %q", user, due, status)
	}
	last := broker.messages[len(broker.messages)-1]
	if !reflect.DeepEqual(last, map[string]any{"type": "task_created", "data": map[string]any{"task_id": id(created), "name": "Dishes"}}) {
		t.Fatalf("events = %v", broker.messages)
	}
}

func TestAPersonHiddenByTheHubGetsNoNewTask(t *testing.T) {
	s := apitest.New(t)
	lena := s.AddPerson("Lena", "Child")
	s.Exec("UPDATE users SET is_active = 0 WHERE id = ?", lena)
	createTaskVia(t, s, map[string]any{"assigned_role_id": s.RoleID("Child")})
	if n := count(t, s, "SELECT count(*) FROM task_instances"); n != 0 {
		t.Fatalf("%d instances", n)
	}
}

func TestUpdatingATaskTouchesOnlyWhatWasSent(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	created := createTaskVia(t, s, map[string]any{
		"assigned_role_id": s.RoleID("Child"), "schedule_type": "recurring", "default_due_time": "x",
		"recurrence_min_days": 2, "recurrence_max_days": 4, "requires_photo_verification": true,
	})
	url := fmt.Sprintf("/tasks/%d", id(created))
	// nothing sent, nothing changed
	r := a.Do("PUT", url, map[string]any{})
	wantStatus(t, r, 200)
	if got := r.JSON(); !reflect.DeepEqual(got, created) {
		t.Fatalf("task = %v, was %v", got, created)
	}
	// a null clears what may be empty
	r = a.Do("PUT", url, map[string]any{"assigned_role_id": nil, "recurrence_max_days": nil, "requires_photo_verification": false})
	wantStatus(t, r, 200)
	got := r.JSON()
	if got["assigned_role_id"] != nil || got["recurrence_max_days"] != nil || got["recurrence_min_days"] != 2.0 || got["requires_photo_verification"] != false {
		t.Fatalf("task = %v", got)
	}
	// the other keys of the body are ignored, as unknown ones; the id can't be changed
	r = a.Do("PUT", url, map[string]any{"id": 77, "color": "red", "base_points": 12})
	if got := r.JSON(); got["id"] != created["id"] || got["base_points"] != 12.0 {
		t.Fatalf("task = %v", got)
	}
	// a null where the column can't be empty is refused (Python's 500)
	for _, key := range []string{"name", "description", "base_points", "schedule_type", "default_due_time", "requires_photo_verification"} {
		wantStatus(t, a.Do("PUT", url, map[string]any{key: nil}), 422)
	}
	// the model rule of the update, and the fields' own
	wantStatus(t, a.Do("PUT", url, map[string]any{"schedule_type": "daily"}), 422)
	wantStatus(t, a.Do("PUT", url, map[string]any{"base_points": 0}), 422)
	wantStatus(t, a.Do("PUT", url, map[string]any{"name": ""}), 422)
	// 404 is for a valid body only: FastAPI validates first
	wantStatus(t, a.Do("PUT", "/tasks/9999", map[string]any{"base_points": 0}), 422)
	wantStatus(t, a.Do("PUT", "/tasks/abc", map[string]any{}), 422)
}

func TestDeletingATaskKeepsThePointsAndSaysSo(t *testing.T) {
	broker := &recordingBroker{}
	s := apitest.New(t, apitest.WithEvents(broker))
	kid := s.AddPerson("Kim", "Child")
	task := createTaskVia(t, s, map[string]any{"name": "Dishes"})
	var instance int64
	if err := s.DB.Conn.QueryRow("SELECT id FROM task_instances WHERE user_id = ?", kid).Scan(&instance); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, s.As("Kim").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil), 200)
	resp := s.As(admin).Do("DELETE", fmt.Sprintf("/tasks/%d", id(task)), nil)
	wantStatus(t, resp, 200)
	if !reflect.DeepEqual(resp.JSON(), map[string]any{"message": fmt.Sprintf("Task %d deleted successfully", id(task))}) {
		t.Fatalf("answer = %s", resp.Body)
	}
	if n := count(t, s, "SELECT count(*) FROM transactions WHERE reference_instance_id IS NULL AND awarded_points = 155"); n != 1 {
		t.Fatalf("the transaction lost its points or kept its link (%d)", n)
	}
	last := broker.messages[len(broker.messages)-1]
	if !reflect.DeepEqual(last, map[string]any{"type": "task_deleted", "data": map[string]any{"task_id": id(task)}}) {
		t.Fatalf("events = %v", broker.messages)
	}
	wantError(t, s.As(admin).Do("DELETE", fmt.Sprintf("/tasks/%d", id(task)), nil), 404, "Task not found")
}

func TestTheDailyViewIsOwnOrAdmin(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	lee := s.AddPerson("Lee", "Child")
	s.Exec("UPDATE users SET email = 'kim@example.com' WHERE id = ?", kim)
	task := s.InsertTask(apitest.Task{Name: "Dishes", Description: "Wash", BasePoints: 10, DefaultDueTime: "18:00"})
	today := s.InsertInstance(task, kim, apitest.Today, "PENDING")
	s.InsertInstance(task, kim, apitest.Today.AddDate(0, 0, -1), "PENDING") // yesterday's
	s.InsertInstance(task, kim, apitest.Today.Add(time.Hour), "COMPLETED")  // done
	s.InsertInstance(task, lee, apitest.Today, "PENDING")                   // someone else's
	url := fmt.Sprintf("/tasks/daily/%d", kim)
	resp := s.As("Kim").Get(url)
	wantStatus(t, resp, 200)
	list := resp.List()
	if len(list) != 1 || id(list[0]) != today {
		t.Fatalf("daily view = %s", resp.Body)
	}
	// shaped as TaskInstance with its task and the person's public part
	item := list[0]
	if item["due_time"] != "2026-12-19T12:00:00" || item["completed_at"] != nil || item["completion_photo_url"] != nil || item["status"] != "PENDING" {
		t.Fatalf("instance = %v", item)
	}
	task2 := asMap(t, item["task"])
	if task2["name"] != "Dishes" || task2["description"] != "Wash" {
		t.Fatalf("task = %v", task2)
	}
	person := asMap(t, item["user"])
	if person["nickname"] != "Kim" || asMap(t, person["role"])["name"] != "Child" {
		t.Fatalf("user = %v", person)
	}
	if _, ok := person["email"]; ok {
		t.Fatal("the e-mail address is shown")
	}
	// an Admin sees anyone's; someone else, not
	wantStatus(t, s.As(admin).Get(url), 200)
	wantError(t, s.As("Lee").Get(url), 403, "Not authorized")
	// a person nobody knows has an empty view
	if r := s.As(admin).Get("/tasks/daily/99999"); r.Status != 200 || strings.TrimSpace(string(r.Body)) != "[]" {
		t.Fatalf("answer = %d %s", r.Status, r.Body)
	}
}

func TestPendingIsEveryonesToday(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	lee := s.AddPerson("Lee", "Teenager")
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 10, DefaultDueTime: "18:00"})
	a := s.InsertInstance(task, kim, apitest.Today, "PENDING")
	b := s.InsertInstance(task, lee, apitest.Today.Add(2*time.Hour), "PENDING")
	s.InsertInstance(task, lee, apitest.Today.AddDate(0, 0, -1), "PENDING")
	s.InsertInstance(task, lee, apitest.Today, "IN_REVIEW")
	var got []int64
	for _, item := range s.As("Kim").Get("/tasks/pending").List() {
		got = append(got, id(item))
	}
	if !reflect.DeepEqual(got, []int64{a, b}) {
		t.Fatalf("pending = %v", got)
	}
}

// Completing

func photoTask(t *testing.T, s *apitest.Server, who int64) (task, instance int64) {
	t.Helper()
	task = s.InsertTask(apitest.Task{Name: "CleanRoom", BasePoints: 20, DefaultDueTime: "18:00", RequiresPhoto: true})
	return task, s.InsertInstance(task, who, apitest.Today, "PENDING")
}

func notificationsOf(t *testing.T, s *apitest.Server, user int64) [][4]string {
	t.Helper()
	rows, err := s.DB.Conn.Query("SELECT type, title, message, CAST(created_at AS TEXT) FROM notifications WHERE user_id = ? ORDER BY id", user)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][4]string
	for rows.Next() {
		var n [4]string
		if err := rows.Scan(&n[0], &n[1], &n[2], &n[3]); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

func TestACompletedTaskPaysTellsAndBroadcasts(t *testing.T) {
	broker := &recordingBroker{}
	s := apitest.New(t, apitest.WithEvents(broker))
	kim := s.AddPerson("Kim", "Child")
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 20, DefaultDueTime: "18:00"})
	instance := s.InsertInstance(task, kim, apitest.Today, "PENDING")
	resp := s.As("Kim").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil)
	wantStatus(t, resp, 200)
	got := resp.JSON()
	if got["status"] != "COMPLETED" || got["completed_at"] != "2026-12-19T12:00:00" || asMap(t, got["task"])["name"] != "Dishes" {
		t.Fatalf("instance = %s", resp.Body)
	}
	if user := asMap(t, got["user"]); user["current_points"] != 35.0 || user["current_streak"] != 1.0 || user["last_task_date"] != "2026-12-19" {
		t.Fatalf("user = %v", user)
	}
	// the notification, as Python words it
	want := [][4]string{{"TASK_COMPLETED", "Task Completed!", "You earned 35 points for 'Dishes'.", "2026-12-19 12:00:00.000000"}}
	if got := notificationsOf(t, s, kim); !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v", got)
	}
	n := len(broker.messages)
	if !reflect.DeepEqual(broker.messages[n-2:], []map[string]any{
		{"type": "task_completed", "data": map[string]any{"instance_id": instance, "user_id": kim}},
		{"type": "notification", "data": map[string]any{"user_id": kim}},
	}) {
		t.Fatalf("events = %v", broker.messages)
	}
}

func TestOnlyAnAdminCompletesForSomeoneElse(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	s.AddPerson("Lee", "Child")
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 10, DefaultDueTime: "18:00"})
	instance := s.InsertInstance(task, kim, apitest.Today, "PENDING")
	url := fmt.Sprintf("/tasks/%d/complete", instance)
	wantError(t, s.As("Lee").Do("POST", url, nil), 403, "Not authorized to complete this task")
	if n := count(t, s, "SELECT count(*) FROM transactions"); n != 0 {
		t.Fatal("points were paid")
	}
	// a parent completes it for Kim, whoever they name; the points are Kim's
	lee := row(t, s, "Lee").ID
	wantStatus(t, s.As(admin).Do("POST", url+fmt.Sprintf("?actual_user_id=%d", lee), nil), 200)
	if row(t, s, "Kim").CurrentPoints != 20 || row(t, s, "Lee").CurrentPoints != 0 {
		t.Fatalf("points: Kim %d, Lee %d", row(t, s, "Kim").CurrentPoints, row(t, s, "Lee").CurrentPoints)
	}
	wantStatus(t, s.As(admin).Do("POST", url+"?actual_user_id=abc", nil), 422)
	wantError(t, s.As(admin).Do("POST", "/tasks/9999/complete", nil), 404, "Task instance not found")
}

func TestACompletedInstanceIsAnsweredAgainAndTheNotificationRepeats(t *testing.T) {
	// Python's route: an already completed instance comes back as it is (no points), and the route tells the person
	// again with the points of the transaction
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	task := s.InsertTask(apitest.Task{Name: "Dishes", BasePoints: 20, DefaultDueTime: "18:00"})
	instance := s.InsertInstance(task, kim, apitest.Today, "PENDING")
	url := fmt.Sprintf("/tasks/%d/complete", instance)
	wantStatus(t, s.As("Kim").Do("POST", url, nil), 200)
	wantStatus(t, s.As("Kim").Do("POST", url, nil), 200)
	if row(t, s, "Kim").CurrentPoints != 35 {
		t.Fatalf("points = %d", row(t, s, "Kim").CurrentPoints)
	}
	got := notificationsOf(t, s, kim)
	if len(got) != 2 || got[1][2] != "You earned 35 points for 'Dishes'." {
		t.Fatalf("notifications = %v", got)
	}
}

func TestAPhotoTaskNeedsItsPhoto(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	_, instance := photoTask(t, s, kim)
	r := s.As("Kim").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil)
	wantStatus(t, r, 400)
	if !reflect.DeepEqual(r.JSON(), map[string]any{"success": false, "type": "domain_error", "detail": "Photo upload required before completing this task."}) {
		t.Fatalf("answer = %s", r.Body)
	}
	if n := len(notificationsOf(t, s, kim)); n != 0 {
		t.Fatalf("%d notifications", n)
	}
}

func TestAPhotoTaskWithItsPhotoGoesToReviewAndAsksTheParents(t *testing.T) {
	broker, push := &recordingBroker{}, &recordingPush{sent: make(chan [3]any, 10)}
	s := apitest.New(t, apitest.WithEvents(broker), apitest.WithPush(push))
	kim := s.AddPerson("Kim", "Child")
	mum := s.AddPerson("Mum", "Admin")
	quiet := s.AddPerson("Quiet", "Admin")
	s.Exec("UPDATE users SET notifications_enabled = 0 WHERE id = ?", quiet)
	s.Exec("UPDATE users SET notifications_enabled = 0 WHERE nickname = ?", admin)
	hidden := s.AddPerson("Hidden", "Admin")
	s.Exec("UPDATE users SET is_active = 0 WHERE id = ?", hidden)
	task, instance := photoTask(t, s, kim)
	s.Exec("UPDATE task_instances SET completion_photo_url = '/uploads/fake.webp' WHERE id = ?", instance)
	_ = task
	resp := s.As("Kim").Do("POST", fmt.Sprintf("/tasks/%d/complete", instance), nil)
	wantStatus(t, resp, 200)
	if got := resp.JSON(); got["status"] != "IN_REVIEW" || got["completed_at"] != nil || got["completion_photo_url"] != "/uploads/fake.webp" {
		t.Fatalf("instance = %s", resp.Body)
	}
	want := [][4]string{{"SYSTEM", "Task In Review", "Your photo for 'CleanRoom' is pending admin review.", "2026-12-19 12:00:00.000000"}}
	if got := notificationsOf(t, s, kim); !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v", got)
	}
	// only active parents who want notifications are asked
	select {
	case sent := <-push.sent:
		if sent != [3]any{mum, "Approval Required: CleanRoom", "A photo for 'CleanRoom' requires your approval."} {
			t.Fatalf("push = %v", sent)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no push")
	}
	select {
	case sent := <-push.sent:
		t.Fatalf("a second push: %v", sent)
	case <-time.After(200 * time.Millisecond):
	}
	n := len(broker.messages)
	if broker.messages[n-2]["type"] != "task_completed" || broker.messages[n-1]["type"] != "notification" {
		t.Fatalf("events = %v", broker.messages)
	}
	if row(t, s, "Kim").CurrentPoints != 0 {
		t.Fatal("points before the review")
	}
}

// Reviewing

func inReview(t *testing.T, s *apitest.Server, who int64) int64 {
	t.Helper()
	_, instance := photoTask(t, s, who)
	s.Exec("UPDATE task_instances SET completion_photo_url = '/uploads/fake.webp', status = 'IN_REVIEW' WHERE id = ?", instance)
	return instance
}

func TestTheReviewQueueIsTheParents(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	a := inReview(t, s, kim)
	_, pending := photoTask(t, s, kim)
	_ = pending
	b := inReview(t, s, kim)
	r := s.As(admin).Get("/tasks/review-queue")
	wantStatus(t, r, 200)
	var got []int64
	for _, item := range r.List() {
		got = append(got, id(item))
		if asMap(t, item["task"])["requires_photo_verification"] != true || asMap(t, item["user"])["nickname"] != "Kim" {
			t.Fatalf("item = %v", item)
		}
	}
	if !reflect.DeepEqual(got, []int64{a, b}) {
		t.Fatalf("queue = %v", got)
	}
	wantError(t, s.As("Kim").Get("/tasks/review-queue"), 403, "Not enough permissions")
}

func TestApprovingPaysTellsByPushAndBroadcasts(t *testing.T) {
	broker, push := &recordingBroker{}, &recordingPush{sent: make(chan [3]any, 10)}
	s := apitest.New(t, apitest.WithEvents(broker), apitest.WithPush(push))
	kim := s.AddPerson("Kim", "Child")
	instance := inReview(t, s, kim)
	resp := s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/review", instance), map[string]any{"is_approved": true})
	wantStatus(t, resp, 200)
	if got := resp.JSON(); got["status"] != "COMPLETED" || asMap(t, got["user"])["current_points"] != 35.0 {
		t.Fatalf("instance = %s", resp.Body)
	}
	select {
	case sent := <-push.sent:
		if sent != [3]any{kim, "Task Approved", "Your task 'CleanRoom' was approved."} {
			t.Fatalf("push = %v", sent)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no push")
	}
	n := len(broker.messages)
	if !reflect.DeepEqual(broker.messages[n-2:], []map[string]any{
		{"type": "task_reviewed", "data": map[string]any{"instance_id": instance, "user_id": kim, "is_approved": true}},
		{"type": "notification", "data": map[string]any{"user_id": kim}},
	}) {
		t.Fatalf("events = %v", broker.messages)
	}
	// Python makes no in-app notification for an approval (the push tells)
	if n := len(notificationsOf(t, s, kim)); n != 0 {
		t.Fatalf("%d notifications", n)
	}
}

func TestRejectingSendsItBackWithTheReason(t *testing.T) {
	broker, push := &recordingBroker{}, &recordingPush{sent: make(chan [3]any, 10)}
	s := apitest.New(t, apitest.WithEvents(broker), apitest.WithPush(push))
	kim := s.AddPerson("Kim", "Child")
	instance := inReview(t, s, kim)
	url := fmt.Sprintf("/tasks/%d/review", instance)
	resp := s.As(admin).Do("POST", url, map[string]any{"is_approved": false, "reject_reason": "Too blurry"})
	wantStatus(t, resp, 200)
	if got := resp.JSON(); got["status"] != "PENDING" || got["completion_photo_url"] != nil {
		t.Fatalf("instance = %s", resp.Body)
	}
	want := [][4]string{{"SYSTEM", "Chore Rejected", "Your photo for 'CleanRoom' was rejected. Reason: Too blurry", "2026-12-19 12:00:00.000000"}}
	if got := notificationsOf(t, s, kim); !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v", got)
	}
	if sent := <-push.sent; sent != [3]any{kim, "Task Rejected", "Your task 'CleanRoom' was rejected."} {
		t.Fatalf("push = %v", sent)
	}
	// without a reason, and with an empty one
	for _, body := range []map[string]any{{"is_approved": false}, {"is_approved": false, "reject_reason": ""}, {"is_approved": false, "reject_reason": nil}} {
		s.Exec("UPDATE task_instances SET completion_photo_url = '/uploads/x.webp', status = 'IN_REVIEW' WHERE id = ?", instance)
		wantStatus(t, s.As(admin).Do("POST", url, body), 200)
		got := notificationsOf(t, s, kim)
		if m := got[len(got)-1][2]; m != "Your photo for 'CleanRoom' was rejected. Reason: No reason provided" {
			t.Fatalf("message = %q", m)
		}
	}
	if row(t, s, "Kim").CurrentPoints != 0 {
		t.Fatal("points for a rejection")
	}
	// the reasons that were kept
	if !hasReviewEvent(broker.messages, "task_reviewed") {
		t.Fatalf("events = %v", broker.messages)
	}
}

func hasReviewEvent(messages []map[string]any, typ string) bool {
	for _, m := range messages {
		if m["type"] == typ && m["data"].(map[string]any)["is_approved"] == false {
			return true
		}
	}
	return false
}

func TestReviewRefusals(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	_, pending := photoTask(t, s, kim)
	// not in review
	r := s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/review", pending), map[string]any{"is_approved": true})
	wantStatus(t, r, 400)
	if !reflect.DeepEqual(r.JSON(), map[string]any{"success": false, "type": "domain_error", "detail": "Task is not in review state, it is PENDING"}) {
		t.Fatalf("answer = %s", r.Body)
	}
	// unknown
	r = s.As(admin).Do("POST", "/tasks/99999/review", map[string]any{"is_approved": true})
	wantStatus(t, r, 404)
	if !reflect.DeepEqual(r.JSON(), map[string]any{"success": false, "type": "domain_error", "detail": "Task not found"}) {
		t.Fatalf("answer = %s", r.Body)
	}
	// not a parent, and a body that isn't one
	wantError(t, s.As("Kim").Do("POST", fmt.Sprintf("/tasks/%d/review", pending), map[string]any{"is_approved": true}), 403, "Not enough permissions")
	wantStatus(t, s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/review", pending), map[string]any{}), 422)
	wantStatus(t, s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/review", pending), map[string]any{"is_approved": "yes"}), 422)
	if n := len(notificationsOf(t, s, kim)); n != 0 {
		t.Fatalf("%d notifications", n)
	}
}

func TestNoPushSenderMeansNoPushAndNoEventsMeansNoEvents(t *testing.T) {
	// nil hooks (Task 6 fills them) are no reason to fail
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	instance := inReview(t, s, kim)
	wantStatus(t, s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/review", instance), map[string]any{"is_approved": true}), 200)
}

// Daily reset

func TestTheDailyResetRouteMakesTheInstances(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Kim", "Child")
	s.AddPerson("Lee", "Teenager")
	s.InsertTask(apitest.Task{Name: "A", BasePoints: 1, DefaultDueTime: "08:00"})
	s.InsertTask(apitest.Task{Name: "B", BasePoints: 1, RoleID: s.RoleID("Child"), DefaultDueTime: "08:00"})
	// 3 people (the admin is one) + 1 child
	r := s.As(admin).Do("POST", "/daily-reset/", nil)
	wantStatus(t, r, 200)
	if !reflect.DeepEqual(r.JSON(), map[string]any{"message": "Daily reset complete. Created 4 task instances."}) {
		t.Fatalf("answer = %s", r.Body)
	}
	r = s.As(admin).Do("POST", "/daily-reset/", nil)
	if r.JSON()["message"] != "Daily reset complete. Created 0 task instances." {
		t.Fatalf("answer = %s", r.Body)
	}
	// the route doesn't record the day (the midnight job does): the start-up reset is still due
	if n := count(t, s, "SELECT count(*) FROM system_settings WHERE key = 'last_daily_reset'"); n != 0 {
		t.Fatalf("%d reset dates", n)
	}
}

func TestPeopleComeInInOrderOfIDs(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Zed", "Child")
	s.AddPerson("Abe", "Child")
	s.InsertTask(apitest.Task{Name: "A", BasePoints: 1, DefaultDueTime: "08:00"})
	s.As(admin).Do("POST", "/daily-reset/", nil)
	rows, err := s.DB.Conn.Query("SELECT nickname FROM task_instances JOIN users ON users.id = user_id ORDER BY task_instances.id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		names = append(names, n)
	}
	if !reflect.DeepEqual(names, []string{admin, "Zed", "Abe"}) {
		t.Fatalf("instances for %v", names)
	}
}
