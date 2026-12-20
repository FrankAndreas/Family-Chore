package rewards

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/schemas"
)

// Deps is what the routes need.
type Deps struct {
	DB    *db.DB
	Auth  *auth.Auth
	Clock clock.Clock
	// Events broadcasts the live updates (nil: nobody listens).
	Events events.Broker
}

func (d Deps) emit(typ string, data map[string]any) {
	if d.Events != nil {
		d.Events.Broadcast(map[string]any{"type": typ, "data": data})
	}
}

// notify writes the in-app notification of a redemption.
func notify(ctx context.Context, tx *db.Queries, user int64, title, message string, now time.Time) error {
	return tx.InsertNotification(ctx, q.InsertNotificationParams{
		UserID: user, Type: "REWARD_REDEEMED", Title: title, Message: message, CreatedAt: stored.Time{Time: now},
	})
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"Rewards"}

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "create_reward", Method: http.MethodPost, Path: "/rewards/", Tags: tags, Summary: "Create Reward",
	}, func(ctx context.Context, in *struct{ Body RewardCreate }) (*struct{ Body Reward }, error) {
		var created q.Reward
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			created, err = Create(ctx, tx, in.Body)
			return err
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body Reward }{Of(created)}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_rewards", Method: http.MethodGet, Path: "/rewards/", Tags: tags, Summary: "Read Rewards",
	}, func(ctx context.Context, in *struct {
		Skip  int64 `query:"skip" default:"0"`
		Limit int64 `query:"limit" default:"100"`
	}) (*struct {
		CacheControl string `header:"Cache-Control"`
		Body         []Reward
	}, error) {
		rows, err := d.DB.Q.ListRewards(ctx, q.ListRewardsParams{Limit: in.Limit, Offset: in.Skip})
		if err != nil {
			return nil, err
		}
		out := make([]Reward, 0, len(rows))
		for _, row := range rows {
			out = append(out, Of(row))
		}
		return &struct {
			CacheControl string `header:"Cache-Control"`
			Body         []Reward
		}{"private, max-age=60", out}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "update_reward", Method: http.MethodPut, Path: "/rewards/{reward_id}", Tags: tags,
		Summary: "Update Reward", Description: "Update an existing reward.",
	}, func(ctx context.Context, in *struct {
		RewardID int64 `path:"reward_id"`
		Body     RewardUpdate
	}) (*struct{ Body Reward }, error) {
		if key, kind := in.Body.NullKey(); key != "" {
			return nil, apierr.Invalid("Input should be a valid "+kind, "body", key)
		}
		var updated q.Reward
		var found bool
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			updated, found, err = Update(ctx, tx, in.RewardID, in.Body)
			return err
		})
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, apierr.New(http.StatusNotFound, "Reward not found", nil)
		}
		return &struct{ Body Reward }{Of(updated)}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "delete_reward", Method: http.MethodDelete, Path: "/rewards/{reward_id}", Tags: tags,
		Summary: "Delete Reward", Description: "Delete a reward.", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *struct {
		RewardID int64 `path:"reward_id"`
	}) (*struct{}, error) {
		var found bool
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			found, err = Delete(ctx, tx, in.RewardID)
			return err
		})
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, apierr.New(http.StatusNotFound, "Reward not found", nil)
		}
		return &struct{}{}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "set_user_goal", Method: http.MethodPost, Path: "/users/{user_id}/goal", Tags: tags,
		Summary: "Set User Goal",
	}, func(ctx context.Context, in *struct {
		UserID   int64 `path:"user_id"`
		RewardID int64 `query:"reward_id" required:"true"`
	}) (*struct{ Body schemas.User }, error) {
		// Authorization: Only Admin or the user themselves can set their goal
		if auth.User(ctx).ID != in.UserID && !auth.IsAdmin(ctx) {
			return nil, apierr.New(http.StatusForbidden, "Not authorized", nil)
		}
		var out schemas.User
		err := d.DB.Tx(ctx, func(tx *db.Queries) error {
			// Validate reward first so we get a distinct 404 vs. user not found
			if _, found, err := Get(ctx, tx, in.RewardID); err != nil {
				return err
			} else if !found {
				return apierr.New(http.StatusNotFound, "Reward not found", nil)
			}
			found, err := SetGoal(ctx, tx, in.UserID, in.RewardID)
			if err != nil {
				return err
			}
			if !found {
				return apierr.New(http.StatusNotFound, "User not found", nil)
			}
			row, err := tx.GetUserWithRole(ctx, in.UserID)
			if err != nil {
				return err
			}
			out = schemas.UserOf(row.User, row.Role, d.Auth.People.EmailFromHub(row.User.ID))
			return nil
		})
		if err != nil {
			return nil, err
		}
		return &struct{ Body schemas.User }{out}, nil
	})

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "redeem_reward", Method: http.MethodPost, Path: "/rewards/{reward_id}/redeem", Tags: tags,
		Summary:     "Redeem Reward",
		Description: "Redeem a reward for the currently authenticated user.\nDeducts points, creates a REDEEM transaction, and optionally clears goal.",
	}, func(ctx context.Context, in *struct {
		RewardID int64 `path:"reward_id"`
	}) (*struct{ Body RedemptionResponse }, error) {
		userID := auth.User(ctx).ID
		slog.Info("Redeeming reward", "reward", in.RewardID, "user", userID)
		now := d.Clock.Now()
		var result RedemptionResponse
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			if result, err = Redeem(ctx, tx, userID, in.RewardID, now); err != nil {
				return err
			}
			// Notify User
			return notify(ctx, tx, userID, "Reward Redeemed!",
				"You redeemed '"+*result.RewardName+"' for "+itoa(*result.PointsSpent)+" points.", now)
		})
		if err != nil {
			return nil, err
		}
		slog.Info("Redemption successful", "reward", *result.RewardName, "points", *result.PointsSpent)
		// Broadcast the live events
		d.emit("reward_redeemed", map[string]any{
			"user_id": userID, "reward_id": in.RewardID, "reward_name": *result.RewardName,
			"points_spent": *result.PointsSpent, "remaining_points": *result.RemainingPoints,
		})
		d.emit("notification", map[string]any{"user_id": userID})
		return &struct{ Body RedemptionResponse }{result}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "redeem_reward_split", Method: http.MethodPost, Path: "/rewards/{reward_id}/redeem-split", Tags: tags,
		Summary:     "Redeem Reward Split",
		Description: "Redeem a reward by pooling points from multiple users.\nEach contributing user gets their own transaction record.",
	}, func(ctx context.Context, in *struct {
		RewardID int64 `path:"reward_id"`
		Body     SplitRedemptionRequest
	}) (*struct{ Body SplitRedemptionResponse }, error) {
		slog.Info("Split redemption", "reward", in.RewardID, "contributors", len(in.Body.Contributions))
		now := d.Clock.Now()
		var result SplitRedemptionResponse
		err := d.DB.Tx(ctx, func(tx *db.Queries) (err error) {
			if result, err = RedeemSplit(ctx, tx, in.RewardID, in.Body.Contributions, now); err != nil {
				return err
			}
			// Notify all contributors
			for _, part := range result.Transactions {
				if err := notify(ctx, tx, part.UserID, "Group Reward Redeemed!",
					"You contributed "+itoa(part.Points)+" points to '"+*result.RewardName+"'.", now); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		slog.Info("Split redemption successful", "reward", *result.RewardName, "points", *result.TotalPoints)
		contributors := make([]any, 0, len(result.Transactions))
		for _, part := range result.Transactions {
			contributors = append(contributors, map[string]any{
				"user_id": part.UserID, "user_name": *part.UserName, "points": part.Points, "transaction_id": *part.TransactionID,
			})
		}
		d.emit("reward_redeemed", map[string]any{
			"reward_id": in.RewardID, "reward_name": *result.RewardName, "total_points": *result.TotalPoints,
			"contributors": contributors, "is_split": true,
		})
		for _, part := range result.Transactions {
			d.emit("notification", map[string]any{"user_id": part.UserID})
		}
		return &struct{ Body SplitRedemptionResponse }{result}, nil
	})
}
