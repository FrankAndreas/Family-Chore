package api_test

// The system routes of the task side: export, import, the default language
// (tests/unit/test_router_system.py and the parts of test_router_tasks.py that use them).

import (
	"reflect"
	"regexp"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func TestGetDefaultLanguageApi(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Get("/settings/language/default")
	wantStatus(t, resp, 200)
	data := resp.JSON()
	if _, ok := data["value"]; !ok {
		t.Fatalf("answer = %s", resp.Body)
	}
	if _, ok := data["key"]; !ok {
		t.Fatalf("answer = %s", resp.Body)
	}
	// created with Python's default
	if data["key"] != "default_language" || data["value"] != "en" || data["description"] != "Family default language" {
		t.Fatalf("answer = %s", resp.Body)
	}
	if n := count(t, s, "SELECT count(*) FROM system_settings WHERE key = 'default_language'"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	wantStatus(t, s.As(admin).Get("/settings/language/default"), 200)
	if n := count(t, s, "SELECT count(*) FROM system_settings WHERE key = 'default_language'"); n != 1 {
		t.Fatalf("%d rows after the second read", n)
	}
}

func TestSetDefaultLanguageApi(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Do("PUT", "/settings/language/default", map[string]any{
		"key": "default_language", "value": "de", "description": "German",
	})
	wantStatus(t, resp, 200)
	if resp.JSON()["value"] != "de" {
		t.Fatalf("answer = %s", resp.Body)
	}
	// Verify persistence
	if s.As(admin).Get("/settings/language/default").JSON()["value"] != "de" {
		t.Fatal("not kept")
	}
}

func TestUpdateUserLanguageInvalidUser(t *testing.T) {
	// There is no such route (Python answered 404 for the unknown path)
	s := apitest.New(t)
	wantStatus(t, s.As(admin).Do("PUT", "/users/9999/language", map[string]any{"preferred_language": "en"}), 404)
}

func TestTheLanguageIsKeptByTheKeyAloneAndOnlyAParentChangesIt(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Kim", "Child")
	wantStatus(t, s.As("Kim").Get("/settings/language/default"), 200)
	wantError(t, s.As("Kim").Do("PUT", "/settings/language/default", map[string]any{"key": "x", "value": "de"}), 403, "Not enough permissions")
	wantError(t, s.Do("GET", "/settings/language/default", nil), 401, "not_logged_in")
	// the key in the body is ignored: the setting is default_language
	resp := s.As(admin).Do("PUT", "/settings/language/default", map[string]any{"key": "something_else", "value": "de"})
	wantStatus(t, resp, 200)
	if got := resp.JSON(); got["key"] != "default_language" || got["value"] != "de" || got["description"] != "Family default language" {
		t.Fatalf("answer = %s", resp.Body)
	}
	if n := count(t, s, "SELECT count(*) FROM system_settings WHERE key = 'something_else'"); n != 0 {
		t.Fatal("the body's key was used")
	}
	// an empty description leaves the old one, a text replaces it
	resp = s.As(admin).Do("PUT", "/settings/language/default", map[string]any{"key": "k", "value": "en", "description": ""})
	if resp.JSON()["description"] != "Family default language" {
		t.Fatalf("answer = %s", resp.Body)
	}
	resp = s.As(admin).Do("PUT", "/settings/language/default", map[string]any{"key": "k", "value": "en", "description": "Changed"})
	if resp.JSON()["description"] != "Changed" {
		t.Fatalf("answer = %s", resp.Body)
	}
	// created by the PUT when the GET never ran: with the body's description (None: NULL)
	s2 := apitest.New(t)
	resp = s2.As(admin).Do("PUT", "/settings/language/default", map[string]any{"key": "k", "value": "de"})
	if got := resp.JSON(); got["description"] != nil || got["value"] != "de" {
		t.Fatalf("answer = %s", resp.Body)
	}
	wantStatus(t, s.As(admin).Do("PUT", "/settings/language/default", map[string]any{"key": "k"}), 422)
	wantStatus(t, s.As(admin).Do("PUT", "/settings/language/default", map[string]any{"value": "de"}), 422)
}

var isoWithZone = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?\+00:00$`)

func TestTheExportIsAsPythonWritesIt(t *testing.T) {
	s := apitest.New(t)
	child := s.RoleID("Child")
	s.InsertTask(apitest.Task{Name: "Dishes", Description: "Wash", BasePoints: 10, RoleID: child, DefaultDueTime: "18:00", RequiresPhoto: true})
	s.InsertTask(apitest.Task{Name: "Trash", Description: "Out", BasePoints: 5, ScheduleType: "recurring", DefaultDueTime: "x", MinDays: 3, MaxDays: 5})
	s.Exec("INSERT INTO tasks (name, description, base_points, schedule_type, default_due_time) VALUES ('Bare', '', 1, 'weekly', '')")
	// a task whose role is gone from the list reads as no role
	resp := s.As(admin).Get("/tasks/export")
	wantStatus(t, resp, 200)
	got := resp.JSON()
	if !isoWithZone.MatchString(got["exported_at"].(string)) || got["exported_at"] != "2026-12-19T12:00:00+00:00" {
		t.Fatalf("exported_at = %v", got["exported_at"])
	}
	want := []any{
		map[string]any{"name": "Dishes", "description": "Wash", "base_points": 10.0, "assigned_role": "Child", "schedule_type": "daily",
			"default_due_time": "18:00", "recurrence_min_days": nil, "recurrence_max_days": nil, "requires_photo_verification": true},
		map[string]any{"name": "Trash", "description": "Out", "base_points": 5.0, "assigned_role": nil, "schedule_type": "recurring",
			"default_due_time": "x", "recurrence_min_days": 3.0, "recurrence_max_days": 5.0, "requires_photo_verification": false},
		map[string]any{"name": "Bare", "description": "", "base_points": 1.0, "assigned_role": nil, "schedule_type": "weekly",
			"default_due_time": "", "recurrence_min_days": nil, "recurrence_max_days": nil, "requires_photo_verification": false},
	}
	if !reflect.DeepEqual(got["tasks"], want) || got["version"] != "1.0" {
		t.Fatalf("export = %s", resp.Body)
	}
	// an empty export has [], not null
	s2 := apitest.New(t)
	if r := s2.As(admin).Get("/tasks/export"); !reflect.DeepEqual(r.JSON()["tasks"], []any{}) {
		t.Fatalf("export = %s", r.Body)
	}
	wantError(t, s.Do("GET", "/tasks/export", nil), 401, "not_logged_in")
}

func TestTheExportAndTheImportStopAtTheFirstHundredTasks(t *testing.T) {
	// Python's crud.get_tasks has limit=100 and the export and the duplicate check use it as it is
	s := apitest.New(t)
	for i := range 102 {
		s.InsertTask(apitest.Task{Name: "T" + string(rune('A'+i/26)) + string(rune('a'+i%26)), BasePoints: 1, DefaultDueTime: "08:00"})
	}
	if got := asList(t, s.As(admin).Get("/tasks/export").JSON()["tasks"]); len(got) != 100 {
		t.Fatalf("%d tasks exported", len(got))
	}
	// the 101st is not known to the duplicate check: an import adds it again
	last := "Td" + "c"
	_ = last
	var name string
	if err := s.DB.Conn.QueryRow("SELECT name FROM tasks WHERE id = 101").Scan(&name); err != nil {
		t.Fatal(err)
	}
	r := s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": []any{map[string]any{
		"name": name, "description": "d", "base_points": 1, "default_due_time": "09:00"}}})
	if got := r.JSON(); got["success"] != true || len(asList(t, got["created"])) != 1 {
		t.Fatalf("import = %s", r.Body)
	}
}

func importItem(over map[string]any) map[string]any {
	item := map[string]any{"name": "Dishes", "description": "Wash", "base_points": 10, "default_due_time": "18:00"}
	for k, v := range over {
		item[k] = v
	}
	return item
}

func TestTheImportReadsRoleNamesAndAliases(t *testing.T) {
	broker := &recordingBroker{}
	s := apitest.New(t, apitest.WithEvents(broker))
	var roles = map[string]string{"Child": "Child", "KIND": "Child", "Teenager": "Teenager", "Mitwirkender": "Contributor",
		"Administrator": "Admin", "Elternteil": "Admin", "Partner": "Contributor", "admin": "Admin"}
	items := []any{}
	order := []string{}
	for name := range roles {
		order = append(order, name)
	}
	for _, name := range order {
		items = append(items, importItem(map[string]any{"name": "T " + name, "assigned_role": name}))
	}
	r := s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": items})
	wantStatus(t, r, 200)
	got := r.JSON()
	if got["success"] != true || len(asList(t, got["created"])) != len(roles) || len(asList(t, got["errors"])) != 0 {
		t.Fatalf("import = %s", r.Body)
	}
	for _, name := range order {
		var role string
		if err := s.DB.Conn.QueryRow("SELECT roles.name FROM tasks JOIN roles ON roles.id = assigned_role_id WHERE tasks.name = ?", "T "+name).Scan(&role); err != nil || role != roles[name] {
			t.Errorf("%q -> %q (%v), want %q", name, role, err, roles[name])
		}
	}
	if got["summary"] != "Created 8 tasks, skipped 0, 0 errors" {
		t.Fatalf("summary = %v", got["summary"])
	}
	// the import makes no instances; it says how many tasks came
	if n := count(t, s, "SELECT count(*) FROM task_instances"); n != 0 {
		t.Fatalf("%d instances", n)
	}
	last := broker.messages[len(broker.messages)-1]
	if !reflect.DeepEqual(last, map[string]any{"type": "tasks_imported", "data": map[string]any{"count": 8}}) {
		t.Fatalf("events = %v", broker.messages)
	}
}

func TestTheImportReportsWhatItDidNotDo(t *testing.T) {
	broker := &recordingBroker{}
	s := apitest.New(t, apitest.WithEvents(broker))
	s.InsertTask(apitest.Task{Name: "Existing", BasePoints: 1, DefaultDueTime: "08:00"})
	r := s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": []any{
		importItem(map[string]any{"name": "existing"}),                           // duplicate by lower case
		importItem(map[string]any{"name": "Nobody", "assigned_role": "Grandma"}), // unknown role
		importItem(map[string]any{"name": "Fresh"}),                              // fine
		importItem(map[string]any{"name": "FRESH"}),                              // duplicate within the import
		importItem(map[string]any{"name": "Anyone", "assigned_role": ""}),        // empty role: no role
		importItem(map[string]any{"name": "Wöchentlich", "schedule_type": "wöchentlich", "default_due_time": "Monday"}),
	}})
	wantStatus(t, r, 200)
	want := map[string]any{
		"success": false,
		"created": []any{"Fresh", "Anyone", "Wöchentlich"},
		"skipped": []any{},
		"errors": []any{
			"Task 'existing' already exists",
			"Task 'Nobody': Unknown role 'Grandma'",
			"Task 'FRESH' already exists",
		},
		"summary": "Created 3 tasks, skipped 0, 3 errors",
	}
	if got := r.JSON(); !reflect.DeepEqual(got, want) {
		t.Fatalf("import = %v\nwant     %v", got, want)
	}
	// skipping instead
	r = s.As(admin).Do("POST", "/tasks/import", map[string]any{"skip_duplicates": true, "tasks": []any{importItem(map[string]any{"name": "existing"})}})
	want = map[string]any{"success": true, "created": []any{}, "skipped": []any{"existing"}, "errors": []any{}, "summary": "Created 0 tasks, skipped 1, 0 errors"}
	if got := r.JSON(); !reflect.DeepEqual(got, want) {
		t.Fatalf("import = %v", got)
	}
	// nothing created: no event
	for _, m := range broker.messages {
		if m["type"] == "tasks_imported" && asMap(t, m["data"])["count"] != 3 {
			t.Fatalf("event = %v", m)
		}
	}
	// the stored tasks: the weekly item and the recurring conversion
	var kind string
	if err := s.DB.Conn.QueryRow("SELECT schedule_type FROM tasks WHERE name = 'Wöchentlich'").Scan(&kind); err != nil || kind != "weekly" {
		t.Fatalf("schedule_type = %q, %v", kind, err)
	}
	s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": []any{importItem(map[string]any{"name": "Weekly meeting", "schedule_type": "weekly", "default_due_time": "18:00"})}})
	var min, max int
	if err := s.DB.Conn.QueryRow("SELECT schedule_type, recurrence_min_days, recurrence_max_days FROM tasks WHERE name = 'Weekly meeting'").Scan(&kind, &min, &max); err != nil || kind != "recurring" || min != 7 || max != 7 {
		t.Fatalf("task = %q %d %d, %v", kind, min, max, err)
	}
}

func TestAnImportWithABadItemIsRefusedWhole(t *testing.T) {
	s := apitest.New(t)
	r := s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": []any{
		importItem(map[string]any{"name": "Good"}),
		importItem(map[string]any{"name": "Bad", "default_due_time": "25:00"}),
	}})
	wantStatus(t, r, 422)
	item := asMap(t, asList(t, r.Detail())[0])
	if item["type"] != "value_error" || !reflect.DeepEqual(item["loc"], []any{"body", "tasks", 1.0}) {
		t.Fatalf("detail = %v", item)
	}
	if n := count(t, s, "SELECT count(*) FROM tasks"); n != 0 {
		t.Fatalf("%d tasks", n)
	}
	wantStatus(t, s.As(admin).Do("POST", "/tasks/import", map[string]any{}), 422)
	wantStatus(t, s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": []any{importItem(map[string]any{"base_points": 0})}}), 422)
	wantStatus(t, s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": nil}), 422)
	// no items is fine
	r = s.As(admin).Do("POST", "/tasks/import", map[string]any{"tasks": []any{}})
	if got := r.JSON(); got["success"] != true || got["summary"] != "Created 0 tasks, skipped 0, 0 errors" {
		t.Fatalf("import = %s", r.Body)
	}
}
