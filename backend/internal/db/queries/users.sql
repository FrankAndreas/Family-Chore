-- name: AllUsers :many
SELECT * FROM users ORDER BY id;

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserByNickname :one
SELECT * FROM users WHERE nickname = ? LIMIT 1;

-- name: GetUserWithRole :one
SELECT sqlc.embed(users), sqlc.embed(roles)
FROM users JOIN roles ON roles.id = users.role_id
WHERE users.id = ?;

-- name: ActiveUserByHubID :one
SELECT sqlc.embed(users), sqlc.embed(roles)
FROM users JOIN roles ON roles.id = users.role_id
WHERE users.hub_id = ? AND users.is_active = 1
LIMIT 1;

-- name: ListActiveUsers :many
SELECT sqlc.embed(users), sqlc.embed(roles)
FROM users JOIN roles ON roles.id = users.role_id
WHERE users.is_active = 1
ORDER BY users.id
LIMIT ? OFFSET ?;

-- name: ListRemovedUsers :many
SELECT sqlc.embed(users), sqlc.embed(roles)
FROM users JOIN roles ON roles.id = users.role_id
WHERE users.is_active = 0
ORDER BY users.nickname;

-- name: UpdateUserProfile :exec
UPDATE users SET nickname = ?, role_id = ?, email = ?, notifications_enabled = ? WHERE id = ?;

-- name: SetUserLanguage :exec
UPDATE users SET preferred_language = ? WHERE id = ?;

-- name: SetUserNickname :exec
UPDATE users SET nickname = ? WHERE id = ?;

-- name: SyncUserFromHub :exec
UPDATE users
SET hub_id = ?, nickname = ?, role_id = ?, preferred_language = ?, theme = ?, color = ?, is_active = 1
WHERE id = ?;

-- name: ClearEmailHeldByOthers :exec
UPDATE users SET email = NULL WHERE email = ? AND (hub_id IS NULL OR hub_id != ?);

-- name: SetUserEmailByHubID :one
UPDATE users SET email = ? WHERE hub_id = ? RETURNING id;

-- name: HideUser :exec
UPDATE users SET is_active = 0 WHERE id = ?;

-- name: InsertUserFromHub :exec
INSERT INTO users (hub_id, nickname, role_id, preferred_language, theme, color,
                   current_points, lifetime_points, current_streak, notifications_enabled, is_active)
VALUES (?, ?, ?, ?, ?, ?, 0, 0, 0, 1, 1);

-- name: DetachTransactionsOfUsersInstances :exec
UPDATE transactions SET reference_instance_id = NULL
WHERE reference_instance_id IN (SELECT id FROM task_instances WHERE task_instances.user_id = ?);

-- name: DeleteTransactionsOfUser :exec
DELETE FROM transactions WHERE user_id = ?;

-- name: DeleteTaskInstancesOfUser :exec
DELETE FROM task_instances WHERE user_id = ?;

-- name: DeleteNotificationsOfUser :exec
DELETE FROM notifications WHERE user_id = ?;

-- name: DeletePushSubscriptionsOfUser :exec
DELETE FROM push_subscriptions WHERE user_id = ?;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = ?;

-- name: SetUserPoints :exec
UPDATE users SET current_points = ? WHERE id = ?;

-- name: InsertTransaction :one
INSERT INTO transactions (user_id, type, base_points_value, multiplier_used, awarded_points, description,
                          reference_instance_id, timestamp)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: InsertNotification :exec
INSERT INTO notifications (user_id, type, title, message, read, created_at, data)
VALUES (?, ?, ?, ?, 0, ?, ?);

-- name: ActiveUsers :many
SELECT * FROM users WHERE is_active = 1 ORDER BY id;

-- name: ActiveUsersOfRole :many
SELECT * FROM users WHERE is_active = 1 AND role_id = ? ORDER BY id;

-- name: NotifiableAdmins :many
SELECT users.* FROM users JOIN roles ON roles.id = users.role_id
WHERE roles.name = 'Admin' AND users.is_active = 1 AND users.notifications_enabled = 1
ORDER BY users.id;

-- name: SetUserEarnings :exec
UPDATE users
SET current_streak = ?, last_task_date = ?, current_points = ?, lifetime_points = ?
WHERE id = ?;

-- name: ResetExpiredStreaks :execrows
UPDATE users SET current_streak = 0
WHERE is_active = 1 AND (last_task_date < ? OR last_task_date IS NULL) AND current_streak > 0;
