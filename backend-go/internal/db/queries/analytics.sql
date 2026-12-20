-- name: CompletedPerDayAndPerson :many
SELECT CAST(date(task_instances.completed_at) AS TEXT) AS day, users.nickname, count(task_instances.id) AS cnt
FROM task_instances JOIN users ON task_instances.user_id = users.id
WHERE task_instances.status = 'COMPLETED' AND date(task_instances.completed_at) >= CAST(sqlc.arg('since') AS TEXT)
GROUP BY date(task_instances.completed_at), users.nickname;

-- name: CompletedPerPersonAndDay :many
SELECT task_instances.user_id, CAST(date(task_instances.completed_at) AS TEXT) AS day, count(task_instances.id) AS cnt
FROM task_instances
WHERE task_instances.status = 'COMPLETED' AND date(task_instances.completed_at) >= CAST(sqlc.arg('since') AS TEXT)
GROUP BY task_instances.user_id, date(task_instances.completed_at);

-- name: CompletedSince :one
SELECT count(task_instances.id) FROM task_instances
WHERE task_instances.status = 'COMPLETED' AND date(task_instances.completed_at) >= CAST(sqlc.arg('since') AS TEXT);

-- name: CompletedPerNickname :many
SELECT users.nickname, count(task_instances.id) AS cnt
FROM users JOIN task_instances ON task_instances.user_id = users.id
WHERE task_instances.status = 'COMPLETED' AND date(task_instances.completed_at) >= CAST(sqlc.arg('since') AS TEXT)
GROUP BY users.nickname
ORDER BY count(task_instances.id) DESC;

-- name: ActiveUsersByStreak :many
SELECT * FROM users WHERE is_active = 1 ORDER BY current_streak DESC;

-- name: ActiveUsersWithRole :many
SELECT sqlc.embed(users), sqlc.embed(roles)
FROM users JOIN roles ON roles.id = users.role_id
WHERE users.is_active = 1
ORDER BY users.id;

-- name: CompletedOnDay :many
SELECT sqlc.embed(task_instances), sqlc.embed(tasks)
FROM task_instances JOIN tasks ON task_instances.task_id = tasks.id
WHERE task_instances.user_id = ? AND task_instances.status = 'COMPLETED'
  AND date(task_instances.completed_at) = CAST(sqlc.arg('day') AS TEXT);
