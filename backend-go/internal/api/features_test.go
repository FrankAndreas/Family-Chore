package api_test

// The BDD scenarios of tests/features/task_creation.feature, recurring_tasks.feature and role_multipliers.feature: one
// test per scenario, named after it. Each feature's Background comes first in the test.

import (
	"fmt"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

// createTask is "I create a task with:" (the Python step's defaults for what the table leaves out).
func createTask(t *testing.T, s *apitest.Server, name, description string, basePoints int, role, schedule, due string) *apitest.Response {
	t.Helper()
	var roleID any
	if role != "" {
		roleID = s.RoleID(role)
	}
	return s.As(admin).Do("POST", "/tasks/", map[string]any{
		"name": name, "description": description, "base_points": basePoints, "assigned_role_id": roleID,
		"schedule_type": schedule, "default_due_time": due,
	})
}

func dailyView(t *testing.T, s *apitest.Server, user int64) []map[string]any {
	t.Helper()
	r := s.As(admin).Get(fmt.Sprintf("/tasks/daily/%d", user))
	wantStatus(t, r, 200)
	return r.List()
}

func triggerDailyReset(t *testing.T, s *apitest.Server) {
	t.Helper()
	wantStatus(t, s.As(admin).Do("POST", "/daily-reset/", nil), 200)
}

// Feature: Task Creation and Assignment. Background: default roles, and a user "TestChild" with role "Child"
func taskCreationBackground(t *testing.T) (*apitest.Server, int64) {
	s := background(t)
	return s, int64(familyMember(t, s, "TestChild", "Child")["id"].(float64))
}

func TestAC31And32CreateTaskWithRequiredFields(t *testing.T) {
	s, _ := taskCreationBackground(t)
	r := createTask(t, s, "Wash Dishes", "Clean all dishes", 10, "Child", "daily", "17:00")
	wantStatus(t, r, 200)
	task := r.JSON()
	if _, ok := task["id"]; !ok || task["name"] != "Wash Dishes" || task["base_points"] != 10.0 {
		t.Fatalf("task = %s", r.Body)
	}
}

func TestAC33TaskMustBeAssignedToARole(t *testing.T) {
	s, _ := taskCreationBackground(t)
	r := createTask(t, s, "Make Bed", "Tidy bedroom", 5, "Teenager", "daily", "09:00")
	wantStatus(t, r, 200)
	var name string
	if err := s.DB.Conn.QueryRow("SELECT name FROM roles WHERE id = ?", int64(r.JSON()["assigned_role_id"].(float64))).Scan(&name); err != nil || name != "Teenager" {
		t.Fatalf("role = %q, %v", name, err)
	}
}

func TestAC34TaskHasDailyScheduleWithFixedTime(t *testing.T) {
	s, _ := taskCreationBackground(t)
	r := createTask(t, s, "Feed the Cat", "Give food", 8, "Child", "daily", "18:30")
	wantStatus(t, r, 200)
	if task := r.JSON(); task["schedule_type"] != "daily" || task["default_due_time"] != "18:30" {
		t.Fatalf("task = %s", r.Body)
	}
}

func TestAC35TaskAppearsInAssignedUsersDailyViewWithCalculatedReward(t *testing.T) {
	s, testChild := taskCreationBackground(t)
	// Given a task exists
	wantStatus(t, createTask(t, s, "Water Plants", "Water garden", 12, "Child", "daily", "16:00"), 200)
	// And the "Child" role has multiplier value 1.5
	s.Exec("UPDATE roles SET multiplier_value = 1.5 WHERE name = 'Child'")
	// When I trigger the daily reset
	triggerDailyReset(t, s)
	// Then "TestChild" should have 1 task in their daily view
	tasks := dailyView(t, s, testChild)
	if len(tasks) != 1 {
		t.Fatalf("daily view = %v", tasks)
	}
	// And the task should show calculated points of 18
	var base int64
	var multiplier float64
	if err := s.DB.Conn.QueryRow(`SELECT base_points, multiplier_value FROM tasks, users JOIN roles ON roles.id = users.role_id
		WHERE tasks.id = ? AND users.id = ?`, int64(tasks[0]["task_id"].(float64)), int64(tasks[0]["user_id"].(float64))).Scan(&base, &multiplier); err != nil {
		t.Fatal(err)
	}
	if got := int(float64(base) * multiplier); got != 18 {
		t.Fatalf("calculated points = %d", got)
	}
}

func TestValidationTaskNameCannotBeEmpty(t *testing.T) {
	s, _ := taskCreationBackground(t)
	wantStatus(t, createTask(t, s, "", "Test", 10, "Child", "daily", "17:00"), 422)
}

func TestValidationBasePointsMustBePositive(t *testing.T) {
	s, _ := taskCreationBackground(t)
	wantStatus(t, createTask(t, s, "Bad Task", "Test", 0, "Child", "daily", "17:00"), 422)
}

func TestValidationTimeMustBeInHHMMFormat(t *testing.T) {
	s, _ := taskCreationBackground(t)
	wantStatus(t, createTask(t, s, "Bad Time", "Test", 10, "Child", "daily", "25:00"), 422)
}

func TestUnassignedTaskIsAvailableToAllFamilyMembers(t *testing.T) {
	s, testChild := taskCreationBackground(t)
	alice := int64(familyMember(t, s, "Alice", "Teenager")["id"].(float64))
	bob := int64(familyMember(t, s, "Bob", "Admin")["id"].(float64))
	wantStatus(t, createTask(t, s, "Take Out Trash", "Family shared chore", 10, "", "daily", "20:00"), 200)
	triggerDailyReset(t, s)
	for _, user := range []int64{testChild, alice, bob} {
		if tasks := dailyView(t, s, user); len(tasks) != 1 {
			t.Fatalf("user %d: daily view = %v", user, tasks)
		}
	}
	// all users should see task "Take Out Trash" (the Python step only checks that there is a task; here the name too)
	for _, user := range []int64{testChild, alice, bob} {
		if name := asMap(t, dailyView(t, s, user)[0]["task"])["name"]; name != "Take Out Trash" {
			t.Fatalf("user %d sees %v", user, name)
		}
	}
}

// Feature: Recurring Tasks with Cooldown. Background: default roles and a user "Alice" with role "Child"

func recurringBackground(t *testing.T) (*apitest.Server, int64) {
	s := background(t)
	return s, int64(familyMember(t, s, "Alice", "Child")["id"].(float64))
}

func createRecurring(t *testing.T, s *apitest.Server, name, description string, basePoints int, role string, min, max any) *apitest.Response {
	t.Helper()
	var roleID any
	if role != "" {
		roleID = s.RoleID(role)
	}
	return s.As(admin).Do("POST", "/tasks/", map[string]any{
		"name": name, "description": description, "base_points": basePoints, "assigned_role_id": roleID,
		"schedule_type": "recurring", "default_due_time": "recurring", "recurrence_min_days": min, "recurrence_max_days": max,
	})
}

func completeInView(t *testing.T, s *apitest.Server, user int64, taskName string) map[string]any {
	t.Helper()
	for _, instance := range dailyView(t, s, user) {
		if asMap(t, instance["task"])["name"] == taskName {
			r := s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/complete", id(instance)), nil)
			wantStatus(t, r, 200)
			return r.JSON()
		}
	}
	t.Fatalf("task %s not found", taskName)
	return nil
}

func TestCreateRecurringTaskWithCooldownPeriod(t *testing.T) {
	s, _ := recurringBackground(t)
	r := createRecurring(t, s, "Vacuum Floor", "Clean carpets", 20, "Child", 3, 5)
	wantStatus(t, r, 200)
	if task := r.JSON(); task["recurrence_min_days"] != 3.0 || task["recurrence_max_days"] != 5.0 {
		t.Fatalf("task = %s", r.Body)
	}
}

func TestRecurringTaskAppearsDailyUntilCompleted(t *testing.T) {
	s, alice := recurringBackground(t)
	wantStatus(t, createRecurring(t, s, "Vacuum Floor", "Clean carpets", 20, "Child", 3, 5), 200)
	triggerDailyReset(t, s)
	if tasks := dailyView(t, s, alice); len(tasks) != 1 {
		t.Fatalf("daily view = %v", tasks)
	}
	triggerDailyReset(t, s) // again the next day
	tasks := dailyView(t, s, alice)
	if len(tasks) != 1 || tasks[0]["status"] != "PENDING" {
		t.Fatalf("daily view = %v", tasks)
	}
}

func TestRecurringTaskEntersCooldownAfterCompletion(t *testing.T) {
	s, alice := recurringBackground(t)
	wantStatus(t, createRecurring(t, s, "Vacuum Floor", "Clean carpets", 20, "Child", 3, 5), 200)
	triggerDailyReset(t, s)
	if tasks := dailyView(t, s, alice); len(tasks) == 0 {
		t.Fatal("Alice has no task")
	}
	completed := completeInView(t, s, alice, "Vacuum Floor")
	if completed["status"] != "COMPLETED" {
		t.Fatalf("instance = %v", completed)
	}
	triggerDailyReset(t, s) // the next day
	if tasks := dailyView(t, s, alice); len(tasks) != 0 {
		t.Fatalf("daily view = %v", tasks)
	}
}

// moveBack is "I advance time by N days": Python moved the completion and the due time back in the database.
func moveBack(t *testing.T, s *apitest.Server, instance map[string]any, days int) {
	t.Helper()
	s.Exec(`UPDATE task_instances SET completed_at = datetime(completed_at, ?) || substr(completed_at, 20),
		due_time = datetime(due_time, ?) || substr(due_time, 20) WHERE id = ?`,
		fmt.Sprintf("-%d days", days), fmt.Sprintf("-%d days", days), id(instance))
}

func TestRecurringTaskReappearsAfterMinimumCooldownPeriod(t *testing.T) {
	s, alice := recurringBackground(t)
	wantStatus(t, createRecurring(t, s, "Vacuum Floor", "Clean carpets", 20, "Child", 3, 5), 200)
	triggerDailyReset(t, s)
	completed := completeInView(t, s, alice, "Vacuum Floor")
	// When I advance time by 2 days and trigger daily reset
	moveBack(t, s, completed, 2)
	triggerDailyReset(t, s)
	if tasks := dailyView(t, s, alice); len(tasks) != 0 {
		t.Fatalf("daily view = %v", tasks)
	}
	// When I advance time by 1 more day and trigger daily reset
	moveBack(t, s, completed, 1)
	triggerDailyReset(t, s)
	tasks := dailyView(t, s, alice)
	if len(tasks) != 1 || tasks[0]["status"] != "PENDING" {
		t.Fatalf("daily view = %v", tasks)
	}
}

func TestValidationMinDaysMustBeLessThanOrEqualToMaxDays(t *testing.T) {
	s, _ := recurringBackground(t)
	r := createRecurring(t, s, "Invalid Task", "Bad config", 10, "Child", 5, 3)
	if r.Status != 400 && r.Status != 422 {
		t.Fatalf("status = %d", r.Status)
	}
}

func TestValidationRecurringTasksRequireBothMinAndMaxDays(t *testing.T) {
	s, _ := recurringBackground(t)
	r := createRecurring(t, s, "Invalid Task", "Bad config", 10, "Child", 3, nil)
	if r.Status != 400 && r.Status != 422 {
		t.Fatalf("status = %d", r.Status)
	}
}

func TestRecurringTaskCooldownAppliesToAllUsers(t *testing.T) {
	s, alice := recurringBackground(t)
	bob := int64(familyMember(t, s, "Bob", "Child")["id"].(float64))
	wantStatus(t, createRecurring(t, s, "Trash Day", "Take out trash", 15, "", 3, 5), 200)
	triggerDailyReset(t, s)
	completeInView(t, s, alice, "Trash Day")
	triggerDailyReset(t, s) // the next day
	if tasks := dailyView(t, s, alice); len(tasks) != 0 {
		t.Fatalf("Alice: daily view = %v", tasks)
	}
	if tasks := dailyView(t, s, bob); len(tasks) != 0 {
		t.Fatalf("Bob: daily view = %v", tasks)
	}
}

// Feature: Role Multiplier Configuration. Background: default roles

func updateMultiplier(t *testing.T, s *apitest.Server, role string, multiplier float64) *apitest.Response {
	t.Helper()
	return s.As(admin).Do("PUT", fmt.Sprintf("/roles/%d", s.RoleID(role)), map[string]any{"multiplier_value": multiplier})
}

func TestAC21And22ViewAllRoleMultipliers(t *testing.T) {
	s := background(t)
	r := s.As(admin).Get("/roles/")
	wantStatus(t, r, 200)
	roles := r.List()
	if len(roles) != 4 {
		t.Fatalf("roles = %s", r.Body)
	}
	for _, role := range roles {
		if _, ok := role["name"]; !ok {
			t.Fatalf("role = %v", role)
		}
		if _, ok := role["multiplier_value"]; !ok {
			t.Fatalf("role = %v", role)
		}
	}
}

func TestAC23UpdateRoleMultiplier(t *testing.T) {
	s := background(t)
	wantStatus(t, updateMultiplier(t, s, "Teenager", 1.5), 200)
	var got float64
	if err := s.DB.Conn.QueryRow("SELECT multiplier_value FROM roles WHERE name = 'Teenager'").Scan(&got); err != nil || got != 1.5 {
		t.Fatalf("multiplier = %v, %v", got, err)
	}
}

func TestAC24PreventInvalidMultiplierTooLow(t *testing.T) {
	s := background(t)
	r := updateMultiplier(t, s, "Child", 0.05)
	wantStatus(t, r, 400)
	if got, _ := r.Detail().(string); got != "Multiplier must be >= 0.1" {
		t.Fatalf("detail = %v", r.Detail())
	}
}

func TestAC24PreventInvalidMultiplierNegative(t *testing.T) {
	s := background(t)
	r := updateMultiplier(t, s, "Contributor", -1.0)
	wantStatus(t, r, 400)
	if got, _ := r.Detail().(string); got != "Multiplier must be >= 0.1" {
		t.Fatalf("detail = %v", r.Detail())
	}
}

func TestAC25MultiplierAppliesToNewTaskCompletions(t *testing.T) {
	s := background(t)
	// Given a user "Emma" with role "Teenager" and multiplier 1.2
	s.Exec("UPDATE roles SET multiplier_value = 1.2 WHERE name = 'Teenager'")
	emma := familyMember(t, s, "Emma", "Teenager")
	// And a task "Clean Room" with 10 base points assigned to "Teenager"
	wantStatus(t, s.As(admin).Do("POST", "/tasks/", map[string]any{
		"name": "Clean Room", "description": "Test Task", "base_points": 10, "assigned_role_id": s.RoleID("Teenager"),
		"schedule_type": "daily", "default_due_time": "17:00",
	}), 200)
	// When I update the "Teenager" role multiplier to 1.5
	wantStatus(t, updateMultiplier(t, s, "Teenager", 1.5), 200)
	// And I create a daily task instance for "Emma"
	triggerDailyReset(t, s)
	// And "Emma" completes the task
	tasks := dailyView(t, s, id(emma))
	if len(tasks) == 0 {
		t.Fatal("Emma has no task")
	}
	r := s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/complete", id(tasks[0])), nil)
	wantStatus(t, r, 200)
	// Then "Emma" should receive 20 points
	if got := row(t, s, "Emma").CurrentPoints; got != 20 {
		t.Fatalf("points = %d", got)
	}
	// And the transaction should show multiplier 1.5
	var multiplier float64
	if err := s.DB.Conn.QueryRow("SELECT multiplier_used FROM transactions WHERE reference_instance_id = ?", id(r.JSON())).Scan(&multiplier); err != nil || multiplier != 1.5 {
		t.Fatalf("multiplier = %v, %v", multiplier, err)
	}
}

// asList and asMap read a decoded JSON value, failing the test (not panicking) when it is something else.
func asList(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("%v (%T) is not a list", v, v)
	}
	return l
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%v (%T) is not an object", v, v)
	}
	return m
}
