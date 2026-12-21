// Package db opens the SQLite database and brings it to the schema Python's Alembic left at its head, c3d4e5f6a7b8.
// The Go backend does not migrate: an empty database gets the schema (the statements Alembic ran) and the head's
// stamp, tables without an alembic_version are stamped as Python did, a database at the head is used as it is, and
// anything else is refused with an error naming what it found.
package db

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "github.com/mattn/go-sqlite3"

	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// Head is the schema version this backend works on (in the table alembic_version, named by the tool that began it).
const Head = "c3d4e5f6a7b8"

// olderVersions are the earlier heads of Python's migrations, which Python upgrades at its start and Go does not.
var olderVersions = []string{"3994ea1ef68c", "3f3aab4a71ed", "a1b2c3d4e5f6", "b2c3d4e5f6a7"}

// create_head.sql holds the statements Alembic ran (dumped by scripts/dump-schema.sh, deleted with the Python backend
// in December 2026), so a new database has the schema of one Python made.
//
//go:embed create_head.sql
var createSchema string

// versionTable is Alembic's own table as Alembic creates it, for a database that has tables but no version yet.
const versionTable = "CREATE TABLE alembic_version (\n\tversion_num VARCHAR(32) NOT NULL, \n" +
	"\tCONSTRAINT alembic_version_pkc PRIMARY KEY (version_num)\n)"

// Queries are the typed queries (sqlc), on the database or inside a transaction.
type Queries = q.Queries

// DB is the one connection to the database and the queries on it.
type DB struct {
	// Conn is the database/sql handle with exactly one connection. Inside Tx use only the transaction: Conn would
	// wait for the connection the transaction holds.
	Conn *sql.DB
	// Q runs the queries outside a transaction (single reads and writes).
	Q *Queries
}

// Open opens the database file at path, creating its folder, and checks or creates its schema. The one connection
// serialises all access (SQLite allows one writer anyway): the journal mode is left as Python makes it (the default
// rollback journal; it is stored in the file), foreign keys enforced as Python's engine did, and a busy timeout for another process beside the server (a command, the update
// script). A transaction takes the write lock at its start. path ":memory:" is a database of its own.
func Open(path string) (*DB, error) {
	dsn := "file::memory:"
	if path != ":memory:" {
		// A path with "?" or "#" is not supported (the driver would read it as DSN options)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("db: %w", err)
		}
		dsn = "file:" + path
	}
	conn, err := sql.Open("sqlite3", dsn+"?_foreign_keys=on&_busy_timeout=5000&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("db: %w", err)
	}
	conn.SetMaxOpenConns(1)
	if err := conn.Ping(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("db: %w", err)
	}
	d := &DB{Conn: conn, Q: q.New(conn)}
	if err := d.setup(context.Background()); err != nil {
		conn.Close()
		return nil, err
	}
	return d, nil
}

// Close closes the connection (SQLite then checkpoints the log, so Python can open the file again).
func (d *DB) Close() error { return d.Conn.Close() }

// setup creates the schema in an empty database (and stamps the head), stamps tables that have no version as Python
// did, accepts a database at the head and refuses everything else.
func (d *DB) setup(ctx context.Context) error {
	var versioned, tables int
	var hasUsers bool
	rows, err := d.Conn.QueryContext(ctx, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return fmt.Errorf("db: %w", err)
		}
		tables++
		versioned += btoi(name == "alembic_version")
		hasUsers = hasUsers || name == "users"
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("db: %w", err)
	}
	rows.Close()
	switch {
	case tables == 0:
		return d.create(ctx)
	case versioned == 0 && hasUsers:
		// Python: "Existing database detected without Alembic tracking. Stamping to 'head'."
		return d.stamp(ctx)
	case versioned == 0:
		return errors.New("db: the database has tables but no alembic_version: not a chore database")
	}
	versions, err := d.Q.AlembicVersions(ctx)
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	if len(versions) == 1 && versions[0] == Head {
		return nil
	}
	return versionError(versions)
}

func versionError(versions []string) error {
	found := strings.Join(versions, ",")
	if len(versions) == 1 && slices.Contains(olderVersions, versions[0]) {
		return fmt.Errorf("db: the database is at the older version %q, this backend needs %s: start the Python "+
			"backend once to migrate it", found, Head)
	}
	return fmt.Errorf("db: the database is at the unknown version %q, this backend needs %s", found, Head)
}

func (d *DB) create(ctx context.Context) error {
	return d.setupTx(ctx, "creating the schema", createSchema)
}

// stamp gives tables that have no version the head, as Python's start did: it adds Alembic's table and the row.
func (d *DB) stamp(ctx context.Context) error {
	return d.setupTx(ctx, "stamping the version", versionTable)
}

// setupTx runs the statements and records the head in one transaction.
func (d *DB) setupTx(ctx context.Context, what, statements string) error {
	tx, err := d.Conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, statements); err != nil {
		return fmt.Errorf("db: %s: %w", what, err)
	}
	if err := q.New(tx).StampVersion(ctx, Head); err != nil {
		return fmt.Errorf("db: %w", err)
	}
	return tx.Commit()
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// User is a row of the table users.
type User = q.User
