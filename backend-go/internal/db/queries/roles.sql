-- name: GetRoleByName :one
SELECT * FROM roles WHERE name = ? LIMIT 1;

-- name: CreateRole :exec
INSERT INTO roles (name, multiplier_value) VALUES (?, ?);
