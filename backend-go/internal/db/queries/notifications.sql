-- name: ListNotifications :many
SELECT * FROM notifications WHERE user_id = sqlc.arg(user_id)
ORDER BY created_at DESC LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: ListUnreadNotifications :many
SELECT * FROM notifications WHERE user_id = sqlc.arg(user_id) AND read = 0
ORDER BY created_at DESC LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: GetNotificationOfUser :one
SELECT * FROM notifications WHERE id = ? AND user_id = ?;

-- name: MarkNotificationRead :exec
UPDATE notifications SET read = 1 WHERE id = ?;

-- name: MarkAllNotificationsRead :exec
UPDATE notifications SET read = 1 WHERE user_id = ? AND read = 0;

-- name: ListPushSubscriptionsOfUser :many
SELECT * FROM push_subscriptions WHERE user_id = ? ORDER BY id;

-- name: GetPushSubscriptionByEndpoint :one
SELECT * FROM push_subscriptions WHERE endpoint = ?;

-- name: InsertPushSubscription :one
INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, created_at) VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: SetPushSubscriptionUser :exec
UPDATE push_subscriptions SET user_id = ? WHERE id = ?;

-- name: DeletePushSubscriptionOfUser :execrows
DELETE FROM push_subscriptions WHERE endpoint = ? AND user_id = ?;

-- name: DeletePushSubscriptionByEndpoint :exec
DELETE FROM push_subscriptions WHERE endpoint = ?;

-- name: UsersWithPendingDailyTasks :many
SELECT DISTINCT users.* FROM users
JOIN task_instances ON task_instances.user_id = users.id
JOIN tasks ON task_instances.task_id = tasks.id
WHERE users.is_active = 1 AND users.notifications_enabled = 1
  AND task_instances.status = 'PENDING' AND task_instances.due_time >= sqlc.arg(since)
  AND tasks.schedule_type = 'daily'
ORDER BY users.id;

-- name: PendingDailyTaskNames :many
SELECT tasks.name FROM task_instances
JOIN tasks ON task_instances.task_id = tasks.id
WHERE task_instances.user_id = ?1 AND task_instances.status = 'PENDING' AND task_instances.due_time >= sqlc.arg(since)
  AND tasks.schedule_type = 'daily'
ORDER BY tasks.name;
