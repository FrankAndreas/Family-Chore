-- name: GetSystemSetting :one
SELECT * FROM system_settings WHERE "key" = ? LIMIT 1;

-- name: CreateSystemSetting :exec
INSERT INTO system_settings ("key", value, description) VALUES (?, ?, ?);

-- name: SetSystemSettingValue :exec
UPDATE system_settings SET value = ? WHERE "key" = ?;

-- name: SetSystemSettingValueAndDescription :exec
UPDATE system_settings SET value = ?, description = ? WHERE "key" = ?;

-- name: InsertSystemSettingIfMissing :execrows
INSERT INTO system_settings ("key", value, description) VALUES (?, ?, ?)
ON CONFLICT ("key") DO NOTHING;
