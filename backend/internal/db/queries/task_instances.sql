-- name: GetInstance :one
SELECT * FROM task_instances WHERE id = ?;

-- name: GetInstanceFull :one
SELECT sqlc.embed(task_instances), sqlc.embed(tasks), sqlc.embed(users), sqlc.embed(roles)
FROM task_instances
JOIN tasks ON tasks.id = task_instances.task_id
JOIN users ON users.id = task_instances.user_id
JOIN roles ON roles.id = users.role_id
WHERE task_instances.id = ?;

-- name: InsertInstance :exec
INSERT INTO task_instances (task_id, user_id, due_time, status) VALUES (?, ?, ?, 'PENDING');

-- name: InstanceSince :one
SELECT id FROM task_instances WHERE task_id = ? AND user_id = ? AND due_time >= ? ORDER BY id LIMIT 1;

-- name: LastCompletionOfTask :one
SELECT completed_at FROM task_instances
WHERE task_id = ? AND status = 'COMPLETED'
ORDER BY completed_at DESC
LIMIT 1;

-- name: ListUserPending :many
SELECT sqlc.embed(task_instances), sqlc.embed(tasks), sqlc.embed(users), sqlc.embed(roles)
FROM task_instances
JOIN tasks ON tasks.id = task_instances.task_id
JOIN users ON users.id = task_instances.user_id
JOIN roles ON roles.id = users.role_id
WHERE task_instances.user_id = ? AND task_instances.due_time >= ? AND task_instances.status = 'PENDING'
ORDER BY task_instances.id;

-- name: ListAllPending :many
SELECT sqlc.embed(task_instances), sqlc.embed(tasks), sqlc.embed(users), sqlc.embed(roles)
FROM task_instances
JOIN tasks ON tasks.id = task_instances.task_id
JOIN users ON users.id = task_instances.user_id
JOIN roles ON roles.id = users.role_id
WHERE task_instances.due_time >= ? AND task_instances.status = 'PENDING'
ORDER BY task_instances.id;

-- name: ListInReview :many
SELECT sqlc.embed(task_instances), sqlc.embed(tasks), sqlc.embed(users), sqlc.embed(roles)
FROM task_instances
JOIN tasks ON tasks.id = task_instances.task_id
JOIN users ON users.id = task_instances.user_id
JOIN roles ON roles.id = users.role_id
WHERE task_instances.status = 'IN_REVIEW'
ORDER BY task_instances.id;

-- name: SetInstanceInReview :exec
UPDATE task_instances SET status = 'IN_REVIEW' WHERE id = ?;

-- name: RejectInstance :exec
UPDATE task_instances SET status = 'PENDING', completion_photo_url = NULL WHERE id = ?;

-- name: CompleteInstance :exec
UPDATE task_instances SET status = 'COMPLETED', completed_at = ? WHERE id = ?;

-- name: CompleteOtherPendingOfTask :exec
UPDATE task_instances SET status = 'COMPLETED', completed_at = ?
WHERE task_id = ? AND id != ? AND status = 'PENDING';

-- name: EarnTransactionOfInstance :one
SELECT * FROM transactions WHERE reference_instance_id = ? ORDER BY id LIMIT 1;

-- name: SetInstancePhoto :exec
UPDATE task_instances SET completion_photo_url = ? WHERE id = ?;

-- Everything due on a day (from, to) of the people who have the app, for the wall: by person, in the day's order.
-- name: ListDayForWall :many
SELECT users.id AS user_id, users.nickname, users.color, tasks.name AS task, task_instances.status
FROM task_instances
JOIN tasks ON tasks.id = task_instances.task_id
JOIN users ON users.id = task_instances.user_id
WHERE task_instances.due_time >= ? AND task_instances.due_time < ? AND users.is_active = 1
ORDER BY users.nickname COLLATE NOCASE, users.id, task_instances.due_time, task_instances.id;
