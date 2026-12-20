-- name: InsertTask :one
INSERT INTO tasks (name, description, base_points, assigned_role_id, schedule_type, default_due_time,
                   recurrence_min_days, recurrence_max_days, requires_photo_verification)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = ?;

-- name: ListTasks :many
SELECT * FROM tasks ORDER BY id LIMIT ? OFFSET ?;

-- name: ListScheduledTasks :many
SELECT * FROM tasks WHERE schedule_type IN ('daily', 'weekly', 'recurring') ORDER BY id;

-- name: UpdateTask :one
UPDATE tasks
SET name = ?, description = ?, base_points = ?, assigned_role_id = ?, schedule_type = ?, default_due_time = ?,
    recurrence_min_days = ?, recurrence_max_days = ?, requires_photo_verification = ?
WHERE id = ?
RETURNING *;

-- name: DetachTransactionsOfTask :exec
UPDATE transactions SET reference_instance_id = NULL
WHERE reference_instance_id IN (SELECT id FROM task_instances WHERE task_instances.task_id = ?);

-- name: DeleteInstancesOfTask :exec
DELETE FROM task_instances WHERE task_id = ?;

-- name: DeleteTask :exec
DELETE FROM tasks WHERE id = ?;
