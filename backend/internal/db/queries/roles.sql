-- name: GetRoleByName :one
SELECT * FROM roles WHERE name = ? LIMIT 1;

-- name: GetRole :one
SELECT * FROM roles WHERE id = ?;

-- name: ListRoles :many
SELECT * FROM roles ORDER BY id LIMIT ? OFFSET ?;

-- name: ListAllRoles :many
SELECT * FROM roles ORDER BY id;

-- name: CreateRole :exec
INSERT INTO roles (name, multiplier_value) VALUES (?, ?);

-- name: InsertRole :one
INSERT INTO roles (name, multiplier_value) VALUES (?, ?) RETURNING *;

-- name: UpdateRoleMultiplier :one
UPDATE roles SET multiplier_value = ? WHERE id = ? RETURNING *;

-- name: UsersOfRole :many
SELECT id, nickname FROM users WHERE role_id = ? ORDER BY id;

-- name: ReassignUsers :exec
UPDATE users SET role_id = ? WHERE role_id = ?;

-- name: TasksOfRole :many
SELECT id FROM tasks WHERE assigned_role_id = ? ORDER BY id;

-- name: ClearTasksRole :exec
UPDATE tasks SET assigned_role_id = NULL WHERE assigned_role_id = ?;

-- name: DeleteRole :exec
DELETE FROM roles WHERE id = ?;
