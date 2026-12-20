// Package rewards is the reward catalogue, the goals people set and the redemption of a reward (Python's
// routers/rewards.py, services/rewards.py and the reward part of crud.py).
//
// The functions take the queries of the database transaction the caller is in. Python relied on SQLite serialising
// writes between the balance check and the deduction; here the check and the deduction are one transaction on the one
// connection.
package rewards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/transactions"
)

// RewardCreate is the body of a new reward (Python's RewardCreate).
type RewardCreate struct {
	Name        string  `json:"name" minLength:"1" maxLength:"100" doc:"Reward name"`
	CostPoints  int64   `json:"cost_points" minimum:"1" maximum:"10000" doc:"Cost in points (1-10000)"`
	Description *string `json:"description,omitempty" nullable:"true" maxLength:"500"`
	TierLevel   int64   `json:"tier_level,omitempty" minimum:"0" maximum:"10" default:"0" doc:"Tier level (0-10)"`
}

// RewardUpdate is the body of a reward change: every field is optional, and a field left out stays as it is.
type RewardUpdate struct {
	Name        *string `json:"name,omitempty" minLength:"1" maxLength:"100"`
	CostPoints  *int64  `json:"cost_points,omitempty" minimum:"1" maximum:"10000"`
	Description *string `json:"description,omitempty" nullable:"true" maxLength:"500"`
	TierLevel   *int64  `json:"tier_level,omitempty" minimum:"0" maximum:"10"`

	// set holds the keys the body had (pydantic's exclude_unset); a description sent as null clears it.
	set map[string]bool
}

// UnmarshalJSON notes which keys the body had.
func (u *RewardUpdate) UnmarshalJSON(body []byte) error {
	type plain RewardUpdate
	if err := json.Unmarshal(body, (*plain)(u)); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return err
	}
	u.set = map[string]bool{}
	for k := range keys {
		u.set[k] = true
	}
	return nil
}

func (u RewardUpdate) has(key string, present bool) bool {
	if u.set != nil {
		return u.set[key]
	}
	return present
}

// NullKey is the first key sent as null although the field can't be empty (Python stored it and failed on the column or
// on its own answer, a 500); "" when there is none. The kind is what the 422 names.
func (u RewardUpdate) NullKey() (key, kind string) {
	for _, c := range []struct {
		key, kind string
		null      bool
	}{{"name", "string", u.Name == nil}, {"cost_points", "integer", u.CostPoints == nil}, {"tier_level", "integer", u.TierLevel == nil}} {
		if c.null && u.set[c.key] {
			return c.key, c.kind
		}
	}
	return "", ""
}

// Reward is a reward as it is answered.
type Reward struct {
	Name        string  `json:"name"`
	CostPoints  int64   `json:"cost_points"`
	Description *string `json:"description" nullable:"true"`
	TierLevel   int64   `json:"tier_level"`
	ID          int64   `json:"id"`
}

// Of is the reward as it is answered.
func Of(r q.Reward) Reward {
	out := Reward{Name: r.Name, CostPoints: r.CostPoints, TierLevel: r.TierLevel.Int64, ID: r.ID}
	if r.Description.Valid {
		out.Description = &r.Description.String
	}
	return out
}

// RedemptionResponse is the answer to a redemption.
type RedemptionResponse struct {
	Success         bool    `json:"success"`
	TransactionID   *int64  `json:"transaction_id" nullable:"true"`
	RewardName      *string `json:"reward_name" nullable:"true"`
	PointsSpent     *int64  `json:"points_spent" nullable:"true"`
	RemainingPoints *int64  `json:"remaining_points" nullable:"true"`
	Error           *string `json:"error" nullable:"true"`
}

// Contribution is what one person puts toward a split redemption.
type Contribution struct {
	UserID int64 `json:"user_id"`
	Points int64 `json:"points" minimum:"0" doc:"Points this user contributes (0 or more)"`
}

// SplitRedemptionRequest is the body of a split redemption.
type SplitRedemptionRequest struct {
	Contributions []Contribution `json:"contributions" minItems:"1"`
}

// SplitTransactionDetail is one person's part of a split redemption.
type SplitTransactionDetail struct {
	UserID        int64   `json:"user_id"`
	UserName      *string `json:"user_name" nullable:"true"`
	Points        int64   `json:"points"`
	TransactionID *int64  `json:"transaction_id" nullable:"true"`
}

// SplitRedemptionResponse is the answer to a split redemption.
type SplitRedemptionResponse struct {
	Success      bool                     `json:"success"`
	RewardName   *string                  `json:"reward_name" nullable:"true"`
	TotalPoints  *int64                   `json:"total_points" nullable:"true"`
	Transactions []SplitTransactionDetail `json:"transactions" nullable:"true"`
	Error        *string                  `json:"error" nullable:"true"`
}

func userNotFound(detail string) error { return apierr.NewDomain(http.StatusNotFound, detail) }
func rewardNotFound() error            { return apierr.NewDomain(http.StatusNotFound, "Reward not found") }
func insufficient(detail string) error { return apierr.NewDomain(http.StatusBadRequest, detail) }
func itoa(n int64) string              { return strconv.FormatInt(n, 10) }
func ptr[T any](v T) *T                { return &v }
func isNone(err error) bool            { return errors.Is(err, sql.ErrNoRows) }
func tier(n int64) sql.NullInt64       { return sql.NullInt64{Int64: n, Valid: true} }

// Create stores a reward.
func Create(ctx context.Context, tx *db.Queries, c RewardCreate) (q.Reward, error) {
	desc := sql.NullString{}
	if c.Description != nil {
		desc = sql.NullString{String: *c.Description, Valid: true}
	}
	return tx.InsertReward(ctx, q.InsertRewardParams{
		Name: c.Name, CostPoints: c.CostPoints, Description: desc, TierLevel: tier(c.TierLevel),
	})
}

// Get is the reward, or false when there is none.
func Get(ctx context.Context, tx *db.Queries, id int64) (q.Reward, bool, error) {
	r, err := tx.GetReward(ctx, id)
	if isNone(err) {
		return q.Reward{}, false, nil
	}
	return r, err == nil, err
}

// Update changes the fields the update has; false when there is no such reward.
func Update(ctx context.Context, tx *db.Queries, id int64, u RewardUpdate) (q.Reward, bool, error) {
	cur, found, err := Get(ctx, tx, id)
	if err != nil || !found {
		return q.Reward{}, false, err
	}
	p := q.UpdateRewardParams{Name: cur.Name, CostPoints: cur.CostPoints, Description: cur.Description, TierLevel: cur.TierLevel, ID: id}
	if u.has("name", u.Name != nil) && u.Name != nil {
		p.Name = *u.Name
	}
	if u.has("cost_points", u.CostPoints != nil) && u.CostPoints != nil {
		p.CostPoints = *u.CostPoints
	}
	if u.has("description", u.Description != nil) {
		p.Description = sql.NullString{}
		if u.Description != nil {
			p.Description = sql.NullString{String: *u.Description, Valid: true}
		}
	}
	if u.has("tier_level", u.TierLevel != nil) && u.TierLevel != nil {
		p.TierLevel = tier(*u.TierLevel)
	}
	updated, err := tx.UpdateReward(ctx, p)
	return updated, true, err
}

// Delete removes the reward and clears it from every goal that was set to it; false when there is no such reward.
func Delete(ctx context.Context, tx *db.Queries, id int64) (bool, error) {
	if _, found, err := Get(ctx, tx, id); err != nil || !found {
		return false, err
	}
	if err := tx.ClearGoalOfReward(ctx, sql.NullInt64{Int64: id, Valid: true}); err != nil {
		return false, err
	}
	return true, tx.DeleteReward(ctx, id)
}

// SetGoal makes the reward the person's goal. False when there is no such person (the reward is checked by the
// caller, as Python's route does).
func SetGoal(ctx context.Context, tx *db.Queries, userID, rewardID int64) (bool, error) {
	if _, err := tx.GetUser(ctx, userID); isNone(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, tx.SetUserGoal(ctx, q.SetUserGoalParams{CurrentGoalRewardID: sql.NullInt64{Int64: rewardID, Valid: true}, ID: userID})
}

// Redeem spends a person's points on a reward: it checks the balance, deducts the cost, writes the REDEEM transaction
// and clears the goal when the reward was the person's goal.
func Redeem(ctx context.Context, tx *db.Queries, userID, rewardID int64, now time.Time) (RedemptionResponse, error) {
	user, err := tx.GetUser(ctx, userID)
	if isNone(err) {
		return RedemptionResponse{}, userNotFound("User not found")
	}
	if err != nil {
		return RedemptionResponse{}, err
	}
	reward, found, err := Get(ctx, tx, rewardID)
	if err != nil {
		return RedemptionResponse{}, err
	}
	if !found {
		return RedemptionResponse{}, rewardNotFound()
	}
	// Validate user has enough points
	if user.CurrentPoints < reward.CostPoints {
		return RedemptionResponse{}, insufficient("Insufficient points. You have " + itoa(user.CurrentPoints) + ", need " + itoa(reward.CostPoints))
	}
	// Deduct points, and create the REDEEM transaction (a negative amount to say spending)
	if err := tx.SpendPoints(ctx, q.SpendPointsParams{CurrentPoints: reward.CostPoints, ID: user.ID}); err != nil {
		return RedemptionResponse{}, err
	}
	txID, err := transactions.RecordRedeem(ctx, tx, user.ID, reward.CostPoints, "Redeemed reward: "+reward.Name, now)
	if err != nil {
		return RedemptionResponse{}, err
	}
	// If this reward was the user's goal, clear it
	if user.CurrentGoalRewardID.Valid && user.CurrentGoalRewardID.Int64 == rewardID {
		if err := tx.ClearUserGoal(ctx, user.ID); err != nil {
			return RedemptionResponse{}, err
		}
	}
	return RedemptionResponse{
		Success: true, TransactionID: &txID, RewardName: &reward.Name, PointsSpent: ptr(reward.CostPoints),
		RemainingPoints: ptr(user.CurrentPoints - reward.CostPoints),
	}, nil
}

// RedeemSplit spends a reward's cost from several people's points: each who gives something gets their own REDEEM
// transaction. Nothing changes unless the whole redemption goes through.
func RedeemSplit(ctx context.Context, tx *db.Queries, rewardID int64, contributions []Contribution, now time.Time) (SplitRedemptionResponse, error) {
	reward, found, err := Get(ctx, tx, rewardID)
	if err != nil {
		return SplitRedemptionResponse{}, err
	}
	if !found {
		return SplitRedemptionResponse{}, rewardNotFound()
	}
	// Calculate total contribution
	var total int64
	for _, c := range contributions {
		total += c.Points
	}
	if total != reward.CostPoints {
		return SplitRedemptionResponse{}, insufficient("Total contribution (" + itoa(total) + ") does not equal reward cost (" + itoa(reward.CostPoints) + ")")
	}
	// Validate all users exist and have enough points
	type part struct {
		user   q.User
		points int64
	}
	var parts []part
	// Each person's balance is checked against one part only: a person named twice would get two checks that each pass
	// and a balance below zero
	listed := make(map[int64]bool, len(contributions))
	for _, c := range contributions {
		if listed[c.UserID] {
			return SplitRedemptionResponse{}, insufficient("User " + itoa(c.UserID) + " is listed more than once")
		}
		listed[c.UserID] = true
	}
	for _, c := range contributions {
		if c.Points == 0 {
			continue // Skip users with 0 contribution
		}
		user, err := tx.GetUser(ctx, c.UserID)
		if isNone(err) {
			return SplitRedemptionResponse{}, userNotFound("User " + itoa(c.UserID) + " not found")
		}
		if err != nil {
			return SplitRedemptionResponse{}, err
		}
		if user.CurrentPoints < c.Points {
			return SplitRedemptionResponse{}, insufficient(user.Nickname + " has only " + itoa(user.CurrentPoints) + " pts, needs " + itoa(c.Points))
		}
		parts = append(parts, part{user, c.Points})
	}
	// All validations passed: deduct points and create the transactions
	details := make([]SplitTransactionDetail, 0, len(parts))
	for _, p := range parts {
		if err := tx.SpendPoints(ctx, q.SpendPointsParams{CurrentPoints: p.points, ID: p.user.ID}); err != nil {
			return SplitRedemptionResponse{}, err
		}
		txID, err := transactions.RecordRedeem(ctx, tx, p.user.ID, p.points, "Redeemed reward: "+reward.Name+" (Split)", now)
		if err != nil {
			return SplitRedemptionResponse{}, err
		}
		details = append(details, SplitTransactionDetail{UserID: p.user.ID, UserName: ptr(p.user.Nickname), Points: p.points, TransactionID: &txID})
		// Clear goal if this was user's goal
		if p.user.CurrentGoalRewardID.Valid && p.user.CurrentGoalRewardID.Int64 == rewardID {
			if err := tx.ClearUserGoal(ctx, p.user.ID); err != nil {
				return SplitRedemptionResponse{}, err
			}
		}
	}
	return SplitRedemptionResponse{Success: true, RewardName: &reward.Name, TotalPoints: &total, Transactions: details}, nil
}
