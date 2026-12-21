package api_test

// tests/unit/test_router_rewards.py, the BDD scenarios of tests/features/goal_tracking.feature and
// split_redemption.feature (one test per scenario, named after it), and what the routes do that those don't say: who may
// do what, the notifications and the live events of a redemption.

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func createReward(t *testing.T, s *apitest.Server, body map[string]any) map[string]any {
	t.Helper()
	r := s.As(admin).Do("POST", "/rewards/", body)
	wantStatus(t, r, 200)
	return r.JSON()
}

func setPoints(s *apitest.Server, user int64, points int64) {
	s.Exec("UPDATE users SET current_points = ? WHERE id = ?", points, user)
}

func TestCreateRewardApi(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Do("POST", "/rewards/", map[string]any{"name": "APIReward", "description": "Desc", "cost_points": 50, "tier_level": 1})
	wantStatus(t, resp, 200)
	if got := resp.JSON(); got["name"] != "APIReward" || got["cost_points"] != 50.0 {
		t.Fatalf("reward = %s", resp.Body)
	}
}

func TestGetRewardsApi(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Get("/rewards/")
	wantStatus(t, resp, 200)
	if resp.List() == nil {
		t.Fatalf("answer = %s", resp.Body)
	}
}

func TestSetUserGoalApi(t *testing.T) {
	s := apitest.New(t)
	user := s.AddPerson("GoalUser", "Child")
	reward := createReward(t, s, map[string]any{"name": "GoalReward", "cost_points": 100})

	// Set Goal
	resp := s.As(admin).Do("POST", fmt.Sprintf("/users/%d/goal?reward_id=%d", user, id(reward)), nil)
	wantStatus(t, resp, 200)
	// The response is the user
	if resp.JSON()["current_goal_reward_id"] != reward["id"] {
		t.Fatalf("user = %s", resp.Body)
	}
}

func TestRedeemRewardApiInsufficientPoints(t *testing.T) {
	// admin_user has 0 points
	s := apitest.New(t)
	adminID(t, s)
	reward := createReward(t, s, map[string]any{"name": "Expensive", "cost_points": 1000})

	// Redeem (uses the login's identity, no user_id param)
	resp := s.As(admin).Do("POST", fmt.Sprintf("/rewards/%d/redeem", id(reward)), nil)
	wantError(t, resp, 400, "Insufficient points. You have 0, need 1000")
	if resp.JSON()["success"] != false || resp.JSON()["type"] != "domain_error" {
		t.Fatalf("answer = %s", resp.Body)
	}
}

func TestRedeemRewardApiSuccess(t *testing.T) {
	s := apitest.New(t)
	// Give the admin user some points
	setPoints(s, adminID(t, s), 100)
	reward := createReward(t, s, map[string]any{"name": "Cheap", "cost_points": 50})

	resp := s.As(admin).Do("POST", fmt.Sprintf("/rewards/%d/redeem", id(reward)), nil)
	wantStatus(t, resp, 200)
	data := resp.JSON()
	if data["success"] != true || data["remaining_points"] != 50.0 {
		t.Fatalf("answer = %s", resp.Body)
	}
}

func TestRedeemSplitApi(t *testing.T) {
	s := apitest.New(t)
	u1, u2 := s.AddPerson("U1", "Admin"), s.AddPerson("U2", "Admin")
	setPoints(s, u1, 50)
	setPoints(s, u2, 50)
	reward := createReward(t, s, map[string]any{"name": "Splittable", "cost_points": 100})

	resp := s.As(admin).Do("POST", fmt.Sprintf("/rewards/%d/redeem-split", id(reward)), map[string]any{
		"contributions": []map[string]any{{"user_id": u1, "points": 50}, {"user_id": u2, "points": 50}},
	})
	wantStatus(t, resp, 200)
	data := resp.JSON()
	if data["success"] != true || data["total_points"] != 100.0 {
		t.Fatalf("answer = %s", resp.Body)
	}
}

// What the routes answer and do beyond that.

func TestRewardsAnswerExactlyAsPythonDoes(t *testing.T) {
	s := apitest.New(t)
	created := s.As(admin).Do("POST", "/rewards/", map[string]any{"name": "Bare", "cost_points": 5})
	wantStatus(t, created, 200)
	if want := map[string]any{"name": "Bare", "cost_points": 5.0, "description": nil, "tier_level": 0.0, "id": 1.0}; !reflect.DeepEqual(created.JSON(), want) {
		t.Fatalf("reward = %s", created.Body)
	}
	list := s.As(admin).Get("/rewards/")
	if got := list.Header.Get("Cache-Control"); got != "private, max-age=60" {
		t.Fatalf("Cache-Control = %q", got)
	}
	// Extra keys are ignored (Python's tests send icon and min_lifetime_points)
	wantStatus(t, s.As(admin).Do("POST", "/rewards/", map[string]any{"name": "N", "cost_points": 200, "icon": "x", "min_lifetime_points": 0}), 200)
	// Limits
	for _, body := range []map[string]any{
		{"name": "", "cost_points": 5}, {"name": "x", "cost_points": 0}, {"name": "x", "cost_points": 10001},
		{"name": "x", "cost_points": 5, "tier_level": 11}, {"name": "x", "cost_points": 5, "tier_level": -1},
		{"cost_points": 5},
	} {
		wantStatus(t, s.As(admin).Do("POST", "/rewards/", body), 422)
	}
	wantStatus(t, s.As(admin).Do("POST", "/rewards/", map[string]any{"name": string(make([]byte, 101)), "cost_points": 5}), 422)
}

func TestOnlyAnAdminChangesTheCatalogue(t *testing.T) {
	s := apitest.New(t)
	kid := s.AddPerson("Kim", "Child")
	_ = kid
	reward := createReward(t, s, map[string]any{"name": "R", "cost_points": 5})
	rid := id(reward)
	for _, c := range [][3]string{
		{"POST", "/rewards/", ""}, {"PUT", fmt.Sprintf("/rewards/%d", rid), ""}, {"DELETE", fmt.Sprintf("/rewards/%d", rid), ""},
		{"POST", fmt.Sprintf("/rewards/%d/redeem-split", rid), ""},
	} {
		body := map[string]any{"name": "x", "cost_points": 5, "contributions": []any{map[string]any{"user_id": 1, "points": 5}}}
		wantError(t, s.As("Kim").Do(c[0], c[1], body), 403, "Not enough permissions")
	}
	// Anyone logged in reads them
	wantStatus(t, s.As("Kim").Get("/rewards/"), 200)
	wantStatus(t, s.Do("GET", "/rewards/", nil), 401)
}

func TestUpdateAndDeleteReward(t *testing.T) {
	s := apitest.New(t)
	reward := createReward(t, s, map[string]any{"name": "Old", "cost_points": 5, "description": "d", "tier_level": 2})
	path := fmt.Sprintf("/rewards/%d", id(reward))
	// Only the fields sent change
	r := s.As(admin).Do("PUT", path, map[string]any{"name": "New"})
	wantStatus(t, r, 200)
	if want := map[string]any{"name": "New", "cost_points": 5.0, "description": "d", "tier_level": 2.0, "id": reward["id"]}; !reflect.DeepEqual(r.JSON(), want) {
		t.Fatalf("reward = %s", r.Body)
	}
	// A description sent as null clears it
	r = s.As(admin).Do("PUT", path, map[string]any{"description": nil})
	wantStatus(t, r, 200)
	if r.JSON()["description"] != nil || r.JSON()["name"] != "New" {
		t.Fatalf("reward = %s", r.Body)
	}
	// A required one sent as null is refused
	wantStatus(t, s.As(admin).Do("PUT", path, map[string]any{"name": nil}), 422)
	wantStatus(t, s.As(admin).Do("PUT", path, map[string]any{"cost_points": 0}), 422)
	wantError(t, s.As(admin).Do("PUT", "/rewards/999", map[string]any{"name": "x"}), 404, "Reward not found")

	// Deleting clears the goals that were set to it
	kid := s.AddPerson("Kim", "Child")
	wantStatus(t, s.As(admin).Do("POST", fmt.Sprintf("/users/%d/goal?reward_id=%d", kid, id(reward)), nil), 200)
	d := s.As(admin).Do("DELETE", path, nil)
	wantStatus(t, d, 204)
	if len(d.Body) != 0 {
		t.Fatalf("body = %q", d.Body)
	}
	var goal *int64
	if err := s.DB.Conn.QueryRow("SELECT current_goal_reward_id FROM users WHERE id = ?", kid).Scan(&goal); err != nil || goal != nil {
		t.Fatalf("goal = %v, %v", goal, err)
	}
	wantError(t, s.As(admin).Do("DELETE", path, nil), 404, "Reward not found")
}

func TestGoalRules(t *testing.T) {
	s := apitest.New(t)
	kim, lea := s.AddPerson("Kim", "Child"), s.AddPerson("Lea", "Child")
	reward := createReward(t, s, map[string]any{"name": "R", "cost_points": 5})
	goal := func(who string, user int64, reward any) *apitest.Response {
		return s.As(who).Do("POST", fmt.Sprintf("/users/%d/goal?reward_id=%v", user, reward), nil)
	}
	// Only the person or an Admin
	wantError(t, goal("Kim", lea, id(reward)), 403, "Not authorized")
	wantStatus(t, goal("Kim", kim, id(reward)), 200)
	wantStatus(t, goal(admin, lea, id(reward)), 200)
	// The reward is checked first
	wantError(t, goal("Kim", kim, 999), 404, "Reward not found")
	wantError(t, goal(admin, 999, id(reward)), 404, "User not found")
	wantError(t, goal(admin, 999, 999), 404, "Reward not found")
	// No reward_id
	wantStatus(t, s.As(admin).Do("POST", fmt.Sprintf("/users/%d/goal", kim), nil), 422)
}

func TestARedemptionIsPaidWrittenAndToldAbout(t *testing.T) {
	broker := &recordingBroker{}
	s := apitest.New(t, apitest.WithEvents(broker))
	kim := s.AddPerson("Kim", "Child")
	setPoints(s, kim, 120)
	reward := createReward(t, s, map[string]any{"name": "Cinema", "cost_points": 80})
	wantStatus(t, s.As("Kim").Do("POST", fmt.Sprintf("/users/%d/goal?reward_id=%d", kim, id(reward)), nil), 200)

	r := s.As("Kim").Do("POST", fmt.Sprintf("/rewards/%d/redeem", id(reward)), nil)
	wantStatus(t, r, 200)
	got := r.JSON()
	txID := got["transaction_id"]
	want := map[string]any{"success": true, "transaction_id": txID, "reward_name": "Cinema", "points_spent": 80.0, "remaining_points": 40.0, "error": nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("answer = %s", r.Body)
	}
	var typ, description, timestamp string
	var points int64
	err := s.DB.Conn.QueryRow(`SELECT type, description, awarded_points, CAST(timestamp AS TEXT) FROM transactions WHERE id = ?`, int64(txID.(float64))).
		Scan(&typ, &description, &points, &timestamp)
	if err != nil || typ != "REDEEM" || description != "Redeemed reward: Cinema" || points != -80 || timestamp != "2026-12-19 12:00:00.000000" {
		t.Fatalf("transaction = %q %q %d %q, %v", typ, description, points, timestamp, err)
	}
	if n := s.Count("SELECT count(*) FROM users WHERE id = ? AND current_goal_reward_id IS NULL AND current_points = 40 AND lifetime_points = 0", kim); n != 1 {
		t.Fatal("the goal is not cleared, or the points are wrong")
	}
	if got, want := notificationsOf(t, s, kim), [][4]string{{"REWARD_REDEEMED", "Reward Redeemed!", "You redeemed 'Cinema' for 80 points.", "2026-12-19 12:00:00.000000"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v", got)
	}
	if !reflect.DeepEqual(broker.messages, []map[string]any{
		{"type": "reward_redeemed", "data": map[string]any{"user_id": kim, "reward_id": id(reward), "reward_name": "Cinema", "points_spent": int64(80), "remaining_points": int64(40)}},
		{"type": "notification", "data": map[string]any{"user_id": kim}},
	}) {
		t.Fatalf("events = %v", broker.messages)
	}
	// Failing leaves nothing: not enough now, and a reward that is gone
	wantError(t, s.As("Kim").Do("POST", fmt.Sprintf("/rewards/%d/redeem", id(reward)), nil), 400, "Insufficient points. You have 40, need 80")
	wantError(t, s.As("Kim").Do("POST", "/rewards/999/redeem", nil), 404, "Reward not found")
	if n := s.Count("SELECT count(*) FROM transactions WHERE user_id = ?", kim); n != 1 {
		t.Fatalf("%d transactions", n)
	}
	if len(broker.messages) != 2 {
		t.Fatalf("a failed redemption was broadcast: %v", broker.messages)
	}
}

func TestASplitRedemptionPaysEveryoneAndTellsThem(t *testing.T) {
	broker := &recordingBroker{}
	s := apitest.New(t, apitest.WithEvents(broker))
	kim, lea, zed := s.AddPerson("Kim", "Child"), s.AddPerson("Lea", "Child"), s.AddPerson("Zed", "Child")
	setPoints(s, kim, 70)
	setPoints(s, lea, 30)
	setPoints(s, zed, 5)
	reward := createReward(t, s, map[string]any{"name": "Zoo", "cost_points": 100})
	wantStatus(t, s.As("Kim").Do("POST", fmt.Sprintf("/users/%d/goal?reward_id=%d", kim, id(reward)), nil), 200)
	path := fmt.Sprintf("/rewards/%d/redeem-split", id(reward))

	// Only an Admin; a person needs 1 contribution; none negative
	wantError(t, s.As("Kim").Do("POST", path, map[string]any{"contributions": []any{map[string]any{"user_id": kim, "points": 100}}}), 403, "Not enough permissions")
	wantStatus(t, s.As(admin).Do("POST", path, map[string]any{"contributions": []any{}}), 422)
	wantStatus(t, s.As(admin).Do("POST", path, map[string]any{"contributions": []any{map[string]any{"user_id": kim, "points": -1}}}), 422)
	wantError(t, s.As(admin).Do("POST", "/rewards/999/redeem-split", map[string]any{"contributions": []any{map[string]any{"user_id": kim, "points": 1}}}), 404, "Reward not found")

	r := s.As(admin).Do("POST", path, map[string]any{"contributions": []any{
		map[string]any{"user_id": kim, "points": 70}, map[string]any{"user_id": lea, "points": 30}, map[string]any{"user_id": zed, "points": 0},
	}})
	wantStatus(t, r, 200)
	got := r.JSON()
	parts := got["transactions"].([]any)
	if len(parts) != 2 || got["success"] != true || got["reward_name"] != "Zoo" || got["total_points"] != 100.0 || got["error"] != nil {
		t.Fatalf("answer = %s", r.Body)
	}
	if p := parts[0].(map[string]any); p["user_id"] != float64(kim) || p["user_name"] != "Kim" || p["points"] != 70.0 || p["transaction_id"] == nil {
		t.Fatalf("part = %v", p)
	}
	if n := s.Count("SELECT count(*) FROM transactions WHERE type = 'REDEEM' AND description = 'Redeemed reward: Zoo (Split)'"); n != 2 {
		t.Fatalf("%d transactions", n)
	}
	if n := s.Count("SELECT count(*) FROM users WHERE id = ? AND current_goal_reward_id IS NULL", kim); n != 1 {
		t.Fatal("the goal is not cleared")
	}
	if got, want := notificationsOf(t, s, lea), [][4]string{{"REWARD_REDEEMED", "Group Reward Redeemed!", "You contributed 30 points to 'Zoo'.", "2026-12-19 12:00:00.000000"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("notifications = %v", got)
	}
	if got := notificationsOf(t, s, zed); len(got) != 0 {
		t.Fatalf("the one who gave nothing was told: %v", got)
	}
	// Events: the redemption with every contributor, then one "notification" each
	if len(broker.messages) != 3 || broker.messages[0]["type"] != "reward_redeemed" || broker.messages[1]["type"] != "notification" ||
		broker.messages[2]["data"].(map[string]any)["user_id"] != lea {
		t.Fatalf("events = %v", broker.messages)
	}
	data := broker.messages[0]["data"].(map[string]any)
	if data["is_split"] != true || data["total_points"] != int64(100) || len(data["contributors"].([]any)) != 2 {
		t.Fatalf("event = %v", data)
	}
}

// Feature: Personal Goal Tracking. Background: default roles, a user "Teen" (Teenager, 0 points) and the reward "Ice Cream".
type goalWorld struct {
	s      *apitest.Server
	teen   int64
	reward map[string]any
}

func goalBackground(t *testing.T) goalWorld {
	s := background(t)
	teen := s.AddPerson("Teen", "Teenager")
	reward := createReward(t, s, map[string]any{"name": "Ice Cream", "cost_points": 50, "description": "Favorite dessert", "tier_level": 0})
	return goalWorld{s, teen, reward}
}

func (w goalWorld) setGoal(t *testing.T) *apitest.Response {
	t.Helper()
	r := w.s.As(admin).Do("POST", fmt.Sprintf("/users/%d/goal?reward_id=%d", w.teen, id(w.reward)), nil)
	wantStatus(t, r, 200)
	return r
}

// has: "Teen" has N current points, and has set "Ice Cream" (50 points) as their goal
func (w goalWorld) has(t *testing.T, points int64) {
	setPoints(w.s, w.teen, points)
	w.setGoal(t)
}

func (w goalWorld) points(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := w.s.DB.Conn.QueryRow("SELECT current_points FROM users WHERE id = ?", w.teen).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (w goalWorld) progress(t *testing.T, percent int64) {
	t.Helper()
	if got := min(100, w.points(t)*100/50); got != percent {
		t.Fatalf("progress = %d, want %d", got, percent)
	}
}

func (w goalWorld) needed(t *testing.T, points int64) {
	t.Helper()
	if got := max(0, 50-w.points(t)); got != points {
		t.Fatalf("needed = %d, want %d", got, points)
	}
}

func (w goalWorld) status(t *testing.T, status string) {
	t.Helper()
	if ready := w.points(t) >= 50; ready != (status == "READY TO REDEEM") {
		t.Fatalf("ready = %v, want %q", ready, status)
	}
}

// a task "name" with N base points assigned to "role", the role's multiplier, the daily reset, and the Teen completes it
func (w goalWorld) playTask(t *testing.T, name string, base int, role string, multiplier float64) {
	t.Helper()
	wantStatus(t, createTask(t, w.s, name, "Test Task", base, role, "daily", "17:00"), 200)
	w.s.Exec("UPDATE roles SET multiplier_value = ? WHERE name = ?", multiplier, role)
	triggerDailyReset(t, w.s)
	if tasks := dailyView(t, w.s, w.teen); len(tasks) > 0 {
		wantStatus(t, w.s.As(admin).Do("POST", fmt.Sprintf("/tasks/%d/complete", id(tasks[0])), nil), 200)
	}
}

func TestAC51SetARewardAsPersonalGoal(t *testing.T) {
	w := goalBackground(t)
	w.setGoal(t)
	var name string
	err := w.s.DB.Conn.QueryRow("SELECT rewards.name FROM users JOIN rewards ON rewards.id = users.current_goal_reward_id WHERE users.id = ?", w.teen).Scan(&name)
	if err != nil || name != "Ice Cream" {
		t.Fatalf("goal = %q, %v", name, err)
	}
}

func TestAC52GoalDisplaysCostEarnedAndNeededPoints(t *testing.T) {
	w := goalBackground(t)
	w.has(t, 20)
	var cost, earned int64
	err := w.s.DB.Conn.QueryRow("SELECT rewards.cost_points, users.current_points FROM users JOIN rewards ON rewards.id = users.current_goal_reward_id WHERE users.id = ?", w.teen).Scan(&cost, &earned)
	if err != nil || cost != 50 || earned != 20 || cost-earned != 30 {
		t.Fatalf("cost %d, earned %d, %v", cost, earned, err)
	}
}

func TestAC53ProgressBarShowsPercentageTowardGoal(t *testing.T) {
	w := goalBackground(t)
	w.has(t, 25)
	w.progress(t, 50)
}

func TestAC54PointsUpdateInRealTimeAfterTaskCompletion(t *testing.T) {
	w := goalBackground(t)
	w.has(t, 10)
	w.playTask(t, "Homework", 20, "Teenager", 1.5)
	if got := w.points(t); got != 45 {
		t.Fatalf("points = %d", got)
	}
	w.needed(t, 5)
}

func TestAC55StatusChangesToReadyToRedeemWhenGoalReached(t *testing.T) {
	w := goalBackground(t)
	w.has(t, 45)
	w.playTask(t, "Chores", 10, "Teenager", 1.0)
	if got := w.points(t); got != 60 {
		t.Fatalf("points = %d", got)
	}
	w.status(t, "READY TO REDEEM")
}

func TestProgressCalculationWithZeroPoints(t *testing.T) {
	w := goalBackground(t)
	w.has(t, 0)
	w.progress(t, 0)
	w.needed(t, 50)
}

func TestProgressCalculationWhenExceedingGoal(t *testing.T) {
	w := goalBackground(t)
	w.has(t, 75)
	w.progress(t, 100)
	w.status(t, "READY TO REDEEM")
}

// Feature: Split Redemption

// splitRedeem is "they redeem/attempt to redeem" with the contributions of the named people.
func splitRedeem(t *testing.T, s *apitest.Server, reward map[string]any, contributions ...[2]int64) *apitest.Response {
	t.Helper()
	list := make([]map[string]any, 0, len(contributions))
	for _, c := range contributions {
		list = append(list, map[string]any{"user_id": c[0], "points": c[1]})
	}
	return s.As(admin).Do("POST", fmt.Sprintf("/rewards/%d/redeem-split", id(reward)), map[string]any{"contributions": list})
}

func splitReward(t *testing.T, s *apitest.Server, name string, cost int64) map[string]any {
	return createReward(t, s, map[string]any{"name": name, "description": "Test Reward", "cost_points": cost})
}

func pointsOfUser(t *testing.T, s *apitest.Server, nickname string) int64 {
	t.Helper()
	var n int64
	if err := s.DB.Conn.QueryRow("SELECT current_points FROM users WHERE nickname = ?", nickname).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUsersCanSplitTheCostOfARewardEvenly(t *testing.T) {
	s := background(t)
	reward := splitReward(t, s, "Pizza Party", 100)
	alice, bob := s.AddPerson("Alice", "Child"), s.AddPerson("Bob", "Child")
	setPoints(s, alice, 60)
	setPoints(s, bob, 50)
	r := splitRedeem(t, s, reward, [2]int64{alice, 50}, [2]int64{bob, 50})
	wantStatus(t, r, 200)
	if r.JSON()["success"] != true {
		t.Fatalf("answer = %s", r.Body)
	}
	if pointsOfUser(t, s, "Alice") != 10 || pointsOfUser(t, s, "Bob") != 0 {
		t.Fatalf("points = %d, %d", pointsOfUser(t, s, "Alice"), pointsOfUser(t, s, "Bob"))
	}
}

func TestRedemptionFailsIfTotalContributionIsInsufficient(t *testing.T) {
	s := background(t)
	reward := splitReward(t, s, "Movie Night", 80)
	alice, bob := s.AddPerson("Alice", "Child"), s.AddPerson("Bob", "Child")
	setPoints(s, alice, 30)
	setPoints(s, bob, 30)
	wantError(t, splitRedeem(t, s, reward, [2]int64{alice, 30}, [2]int64{bob, 30}), 400, "Total contribution (60) does not equal reward cost (80)")
}

func TestRedemptionFailsIfAUserDoesNotHaveEnoughPoints(t *testing.T) {
	s := background(t)
	reward := splitReward(t, s, "Gifts", 50)
	charlie, dave := s.AddPerson("Charlie", "Child"), s.AddPerson("Dave", "Child")
	setPoints(s, charlie, 10)
	setPoints(s, dave, 100)
	r := splitRedeem(t, s, reward, [2]int64{charlie, 25}, [2]int64{dave, 25})
	wantStatus(t, r, 400)
	if detail, _ := r.Detail().(string); detail == "" || !contains(detail, "Charlie has only 10 pts") {
		t.Fatalf("detail = %v", r.Detail())
	}
}

func contains(s, part string) bool { return strings.Contains(s, part) }
