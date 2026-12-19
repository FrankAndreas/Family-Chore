package db

import (
	"context"
	"database/sql"

	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// Tx runs fn in a transaction: committed when fn returns nil, rolled back when it returns an error or panics (the
// panic goes on). There is one database connection: inside fn use only the queries it gets, never d.Conn or d.Q,
// which would wait for the connection the transaction holds; and nothing slow inside (HTTP, pictures, bcrypt, files,
// push), which would hold every other request.
//
// A write finishes when the client hangs up: the transaction and every query in fn run on a context detached from
// ctx's cancellation (its values stay), so a request that is cancelled half-way neither leaves nor commits half of
// its changes.
func (d *DB) Tx(ctx context.Context, fn func(*Queries) error) error {
	ctx = context.WithoutCancel(ctx)
	tx, err := d.Conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			_ = tx.Rollback()
		}
	}()
	if err := fn(q.New(detached{tx})); err != nil {
		return err
	}
	done = true
	return tx.Commit()
}

// detached runs the queries of a transaction without their context's cancellation.
type detached struct{ tx *sql.Tx }

func (d detached) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.tx.ExecContext(context.WithoutCancel(ctx), query, args...)
}

func (d detached) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return d.tx.PrepareContext(context.WithoutCancel(ctx), query)
}

func (d detached) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.tx.QueryContext(context.WithoutCancel(ctx), query, args...)
}

func (d detached) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return d.tx.QueryRowContext(context.WithoutCancel(ctx), query, args...)
}
