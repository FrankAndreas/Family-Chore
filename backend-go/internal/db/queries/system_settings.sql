-- name: GetSystemSetting :one
SELECT * FROM system_settings WHERE "key" = ? LIMIT 1;

-- name: CreateSystemSetting :exec
INSERT INTO system_settings ("key", value, description) VALUES (?, ?, ?);
