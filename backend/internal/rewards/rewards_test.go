package rewards_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/rewards"
)

// Port of tests/unit/test_crud_rewards.py. Python's crud and rewards service are this package; each call runs in its
// own transaction as the route's does.

var now = apitest.Today

type setup struct {
	s                       *apitest.Server
	teen, child, pizza, toy int64
}

// rewardSetup is the fixture: a teen with 1000 points and a child with 50, and two rewards.
func rewardSetup(t *testing.T) setup {
	s := apitest.New(t)
	teen := s.InsertUser("TeenUser", "Teenager")
	child := s.InsertUser("ChildUser", "Child")
	s.Exec("UPDATE users SET current_points = 1000 WHERE id = ?", teen)
	s.Exec("UPDATE users SET current_points = 50 WHERE id = ?", child)
	reward := func(name string, cost int64, description string) int64 {
		var id int64
		err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
			r, err := rewards.Create(t.Context(), tx, rewards.RewardCreate{Name: name, CostPoints: cost, Description: &description})
			id = r.ID
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	return setup{s: s, teen: teen, child: child, pizza: reward("Pizza Night", 500, "Yum"), toy: reward("Toy", 100, "Fun")}
}

func (f setup) redeem(t *testing.T, user, reward int64) (rewards.RedemptionResponse, error) {
	t.Helper()
	var out rewards.RedemptionResponse
	err := f.s.DB.Tx(t.Context(), func(tx *db.Queries) (err error) {
		out, err = rewards.Redeem(t.Context(), tx, user, reward, now)
		return err
	})
	return out, err
}

func (f setup) split(t *testing.T, reward int64, contributions ...rewards.Contribution) (rewards.SplitRedemptionResponse, error) {
	t.Helper()
	var out rewards.SplitRedemptionResponse
	err := f.s.DB.Tx(t.Context(), func(tx *db.Queries) (err error) {
		out, err = rewards.RedeemSplit(t.Context(), tx, reward, contributions, now)
		return err
	})
	return out, err
}

func (f setup) points(t *testing.T, user int64) int64 {
	t.Helper()
	var n int64
	if err := f.s.DB.Conn.QueryRow("SELECT current_points FROM users WHERE id = ?", user).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f setup) goal(t *testing.T, user int64) *int64 {
	t.Helper()
	var n *int64
	if err := f.s.DB.Conn.QueryRow("SELECT current_goal_reward_id FROM users WHERE id = ?", user).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func domain(t *testing.T, err error, status int, contains string) {
	t.Helper()
	var d *apierr.Domain
	if !errors.As(err, &d) {
		t.Fatalf("error = %v, want a domain error", err)
	}
	if d.Status != status || !strings.Contains(d.Detail, contains) {
		t.Fatalf("domain error = %d %q, want %d containing %q", d.Status, d.Detail, status, contains)
	}
}

func TestCreateReward(t *testing.T) {
	s := apitest.New(t)
	var created q.Reward
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) (err error) {
		desc := "A new shiny thing"
		created, err = rewards.Create(t.Context(), tx, rewards.RewardCreate{Name: "New Reward", CostPoints: 200, Description: &desc})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.Name != "New Reward" || created.CostPoints != 200 {
		t.Fatalf("reward = %+v", created)
	}
}

func TestGetReward(t *testing.T) {
	f := rewardSetup(t)
	reward, found, err := rewards.Get(t.Context(), f.s.DB.Q, f.pizza)
	if err != nil || !found || reward.Name != "Pizza Night" {
		t.Fatalf("reward = %+v, %v, %v", reward, found, err)
	}
	// Test non-existent
	if _, found, err := rewards.Get(t.Context(), f.s.DB.Q, 9999); found || err != nil {
		t.Fatalf("found = %v, %v", found, err)
	}
}

func TestGetRewards(t *testing.T) {
	f := rewardSetup(t)
	rows, err := f.s.DB.Q.ListRewards(t.Context(), q.ListRewardsParams{Limit: 100})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rewards = %d, %v", len(rows), err)
	}
	found := false
	for _, r := range rows {
		found = found || r.Name == "Pizza Night"
	}
	if !found {
		t.Fatal("no Pizza Night")
	}
}

func TestSetUserGoal(t *testing.T) {
	f := rewardSetup(t)
	var found bool
	err := f.s.DB.Tx(t.Context(), func(tx *db.Queries) (err error) {
		found, err = rewards.SetGoal(t.Context(), tx, f.teen, f.pizza)
		return err
	})
	if err != nil || !found {
		t.Fatalf("found = %v, %v", found, err)
	}
	// Verify persistence
	if g := f.goal(t, f.teen); g == nil || *g != f.pizza {
		t.Fatalf("goal = %v", g)
	}
}

func TestRedeemRewardSuccess(t *testing.T) {
	f := rewardSetup(t) // teen has 1000 points, pizza costs 500
	// Set as goal to verify it gets cleared
	f.s.Exec("UPDATE users SET current_goal_reward_id = ? WHERE id = ?", f.pizza, f.teen)

	result, err := f.redeem(t, f.teen, f.pizza)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success || *result.PointsSpent != 500 || *result.RemainingPoints != 500 {
		t.Fatalf("result = %+v", result)
	}
	// Verify database state
	if got := f.points(t, f.teen); got != 500 {
		t.Fatalf("points = %d", got)
	}
	if g := f.goal(t, f.teen); g != nil { // Should be cleared
		t.Fatalf("goal = %d", *g)
	}
	// Verify transaction
	var awarded int64
	var multiplier float64
	err = f.s.DB.Conn.QueryRow("SELECT awarded_points, multiplier_used FROM transactions WHERE user_id = ? AND type = 'REDEEM'", f.teen).Scan(&awarded, &multiplier)
	if err != nil || awarded != -500 || multiplier != 1.0 {
		t.Fatalf("transaction = %d, %v, %v", awarded, multiplier, err)
	}
}

func TestRedeemRewardInsufficientPoints(t *testing.T) {
	f := rewardSetup(t) // child has 50 points, pizza costs 500
	_, err := f.redeem(t, f.child, f.pizza)
	domain(t, err, http.StatusBadRequest, "Insufficient points")
	// Verify no points deducted
	if got := f.points(t, f.child); got != 50 {
		t.Fatalf("points = %d", got)
	}
}

func TestRedeemRewardInvalidIds(t *testing.T) {
	f := rewardSetup(t)
	// Invalid user
	_, err := f.redeem(t, 9999, f.pizza)
	domain(t, err, http.StatusNotFound, "User not found")
	// Invalid reward
	_, err = f.redeem(t, f.teen, 9999)
	domain(t, err, http.StatusNotFound, "Reward not found")
}

func TestRedeemRewardSplitSuccess(t *testing.T) {
	f := rewardSetup(t) // teen 1000 pts, child 50 pts, toy 100 pts
	result, err := f.split(t, f.toy, rewards.Contribution{UserID: f.teen, Points: 80}, rewards.Contribution{UserID: f.child, Points: 20})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success || *result.TotalPoints != 100 {
		t.Fatalf("result = %+v", result)
	}
	// Verify point deductions
	if got := f.points(t, f.teen); got != 1000-80 {
		t.Fatalf("teen = %d", got)
	}
	if got := f.points(t, f.child); got != 50-20 {
		t.Fatalf("child = %d", got)
	}
	// Verify transactions
	for user, want := range map[int64]int64{f.teen: -80, f.child: -20} {
		var awarded int64
		err := f.s.DB.Conn.QueryRow("SELECT awarded_points FROM transactions WHERE user_id = ? AND type = 'REDEEM'", user).Scan(&awarded)
		if err != nil || awarded != want {
			t.Fatalf("user %d: awarded = %d, %v", user, awarded, err)
		}
	}
}

func TestRedeemRewardSplitValidation(t *testing.T) {
	f := rewardSetup(t) // toy costs 100
	// 1. Total mismatch
	_, err := f.split(t, f.toy, rewards.Contribution{UserID: f.teen, Points: 50}, rewards.Contribution{UserID: f.child, Points: 10})
	domain(t, err, http.StatusBadRequest, "does not equal reward cost")
	// 2. Insufficient funds individual: child has 50, tries to pay 60
	_, err = f.split(t, f.toy, rewards.Contribution{UserID: f.teen, Points: 40}, rewards.Contribution{UserID: f.child, Points: 60})
	domain(t, err, http.StatusBadRequest, "has only 50 pts")
	// 3. Invalid user
	_, err = f.split(t, f.toy, rewards.Contribution{UserID: 9999, Points: 100})
	domain(t, err, http.StatusNotFound, "User 9999 not found")
	// Nothing was taken by the failed ones
	if f.points(t, f.teen) != 1000 || f.points(t, f.child) != 50 {
		t.Fatalf("points = %d, %d", f.points(t, f.teen), f.points(t, f.child))
	}
}

func TestRedeemRewardSplitSamePersonTwice(t *testing.T) {
	// The child (50 pts) named twice with 40 each would pass each check alone and end at -30
	f := rewardSetup(t)
	_, err := f.split(t, f.toy, rewards.Contribution{UserID: f.teen, Points: 20}, rewards.Contribution{UserID: f.child, Points: 40},
		rewards.Contribution{UserID: f.child, Points: 40})
	domain(t, err, http.StatusBadRequest, "is listed more than once")
	if f.points(t, f.teen) != 1000 || f.points(t, f.child) != 50 {
		t.Fatalf("points = %d, %d", f.points(t, f.teen), f.points(t, f.child))
	}
}

func TestRedeemRewardSplitZeroContribution(t *testing.T) {
	// 0 point contributions are ignored
	f := rewardSetup(t)
	result, err := f.split(t, f.toy, rewards.Contribution{UserID: f.teen, Points: 100}, rewards.Contribution{UserID: f.child, Points: 0})
	if err != nil || !result.Success {
		t.Fatalf("result = %+v, %v", result, err)
	}
	// Child should have no transaction
	if n := f.s.Count("SELECT count(*) FROM transactions WHERE user_id = ? AND type = 'REDEEM'", f.child); n != 0 {
		t.Fatalf("child has %d transactions", n)
	}
}
