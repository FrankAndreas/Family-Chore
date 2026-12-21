-- name: InsertReward :one
INSERT INTO rewards (name, cost_points, description, tier_level)
VALUES (?, ?, ?, ?)
RETURNING *;

-- name: GetReward :one
SELECT * FROM rewards WHERE id = ?;

-- name: ListRewards :many
SELECT * FROM rewards ORDER BY id LIMIT ? OFFSET ?;

-- name: UpdateReward :one
UPDATE rewards SET name = ?, cost_points = ?, description = ?, tier_level = ? WHERE id = ?
RETURNING *;

-- name: DeleteReward :exec
DELETE FROM rewards WHERE id = ?;

-- name: ClearGoalOfReward :exec
UPDATE users SET current_goal_reward_id = NULL WHERE current_goal_reward_id = ?;

-- name: SetUserGoal :exec
UPDATE users SET current_goal_reward_id = ? WHERE id = ?;

-- name: ClearUserGoal :exec
UPDATE users SET current_goal_reward_id = NULL WHERE id = ?;

-- name: SpendPoints :exec
UPDATE users SET current_points = current_points - ? WHERE id = ?;
