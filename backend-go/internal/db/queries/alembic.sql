-- name: AlembicVersions :many
SELECT version_num FROM alembic_version;

-- name: StampVersion :exec
INSERT INTO alembic_version (version_num) VALUES (?);
