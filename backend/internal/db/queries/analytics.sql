-- name: CompletionsSince :many
-- The completions from the instant on, for grouping by the family's day in Go (SQLite knows no time zones but UTC and
-- the server's).
SELECT task_instances.user_id, users.nickname, task_instances.completed_at
FROM task_instances JOIN users ON task_instances.user_id = users.id
WHERE task_instances.status = 'COMPLETED' AND task_instances.completed_at >= sqlc.arg('since')
ORDER BY task_instances.id;

-- name: ActiveUsersByStreak :many
SELECT * FROM users WHERE is_active = 1 ORDER BY current_streak DESC;

-- name: ActiveUsersWithRole :many
SELECT sqlc.embed(users), sqlc.embed(roles)
FROM users JOIN roles ON roles.id = users.role_id
WHERE users.is_active = 1
ORDER BY users.id;

-- name: CompletedBetween :many
SELECT sqlc.embed(task_instances), sqlc.embed(tasks)
FROM task_instances JOIN tasks ON task_instances.task_id = tasks.id
WHERE task_instances.user_id = sqlc.arg('user_id') AND task_instances.status = 'COMPLETED'
  AND task_instances.completed_at >= sqlc.arg('from') AND task_instances.completed_at < sqlc.arg('until')
ORDER BY task_instances.id;
