-- name: GetTransaction :one
SELECT * FROM transactions WHERE id = ?;

-- name: ListTransactions :many
SELECT * FROM transactions
WHERE (sqlc.narg('user_id') IS NULL OR user_id = sqlc.narg('user_id'))
  AND (sqlc.narg('txn_type') IS NULL OR type = sqlc.narg('txn_type'))
  AND (sqlc.narg('search') IS NULL OR lower(description) LIKE lower(sqlc.narg('search')))
  AND (sqlc.narg('start_date') IS NULL OR timestamp >= sqlc.narg('start_date'))
  AND (sqlc.narg('end_date') IS NULL OR timestamp <= sqlc.narg('end_date'))
ORDER BY timestamp DESC
LIMIT sqlc.arg('page_limit') OFFSET sqlc.arg('page_offset');

-- name: DetachInstanceReferences :execrows
UPDATE transactions SET reference_instance_id = NULL WHERE reference_instance_id IN (sqlc.slice('ids'));

-- name: DeleteUserTransactions :execrows
DELETE FROM transactions WHERE user_id = ?;
