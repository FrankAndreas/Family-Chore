package db_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

func tempPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "data", "test.db")
}

func open(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(tempPath(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// dumpSchema is the former scripts/dump-schema.sh's normalisation of a database: one "type|name|tbl_name|sql" line per
// sqlite_master row, sorted by type and name, whitespace collapsed, internals left out, and the alembic version.
func dumpSchema(t *testing.T, conn *sql.DB) string {
	t.Helper()
	rows, err := conn.Query(`SELECT type, name, tbl_name, sql FROM sqlite_master
		WHERE name NOT LIKE 'sqlite\_%' ESCAPE '\' AND sql IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type row struct{ typ, name, line string }
	var all []row
	space := regexp.MustCompile(`\s+`)
	for rows.Next() {
		var typ, name, tbl, stmt string
		if err := rows.Scan(&typ, &name, &tbl, &stmt); err != nil {
			t.Fatal(err)
		}
		all = append(all, row{typ, name, fmt.Sprintf("%s|%s|%s|%s", typ, name, tbl, strings.TrimSpace(space.ReplaceAllString(stmt, " ")))})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].typ != all[j].typ {
			return all[i].typ < all[j].typ
		}
		return all[i].name < all[j].name
	})
	var out strings.Builder
	for _, r := range all {
		out.WriteString(r.line + "\n")
	}
	var version string
	if err := conn.QueryRow("SELECT version_num FROM alembic_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	out.WriteString("alembic_version|" + version + "\n")
	return out.String()
}

func TestSchemaMatchesPython(t *testing.T) {
	// testdata/python-schema.sql is what scripts/dump-schema.sh (deleted with the Python backend) got from Python's own
	// start-up (Alembic to head on an empty database)
	want, err := os.ReadFile("testdata/python-schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	d := open(t)
	got := dumpSchema(t, d.Conn)
	if got != string(want) {
		t.Errorf("a fresh Go database's schema differs from Python's.\ngot:\n%s\nwant:\n%s", got, want)
	}
	if !strings.HasSuffix(got, "alembic_version|"+db.Head+"\n") || db.Head != "c3d4e5f6a7b8" {
		t.Errorf("not stamped with the head c3d4e5f6a7b8: %q", got[strings.LastIndex(got, "alembic_version|"):])
	}
}

func TestOpenSettings(t *testing.T) {
	d := open(t)
	var fk int
	if err := d.Conn.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign_keys = %d, %v; want 1", fk, err)
	}
	if n := d.Conn.Stats().MaxOpenConnections; n != 1 {
		t.Errorf("MaxOpenConnections = %d, want 1", n)
	}
	// Python's engine enforced foreign keys: a task instance of nobody is refused
	_, err := d.Conn.Exec(`INSERT INTO task_instances (task_id, user_id, due_time, status)
		VALUES (1, 1, '2026-01-01 00:00:00.000000', 'PENDING')`)
	if err == nil {
		t.Error("a row with a missing parent was accepted")
	}
}

func TestOpenReopensAFileItMade(t *testing.T) {
	path := tempPath(t)
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Q.CreateRole(context.Background(), q.CreateRoleParams{Name: "Admin", MultiplierValue: 1}); err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, err = db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Q.GetRoleByName(context.Background(), "Admin"); err != nil {
		t.Errorf("the role is gone after reopening: %v", err)
	}
}

// withVersion makes a database the Go backend created, then sets its version to v.
func withVersion(t *testing.T, v string) string {
	t.Helper()
	path := tempPath(t)
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Conn.Exec("UPDATE alembic_version SET version_num = ?", v); err != nil {
		t.Fatal(err)
	}
	d.Close()
	return path
}

func TestRefusesOtherAlembicVersion(t *testing.T) {
	for _, tc := range []struct{ version, hint string }{
		{"3994ea1ef68c", "start the Python backend once to migrate"},
		{"ffffffffffff", "unknown"},
	} {
		t.Run(tc.version, func(t *testing.T) {
			path := withVersion(t, tc.version)
			d, err := db.Open(path)
			if err == nil {
				d.Close()
				t.Fatal("started on the wrong version")
			}
			if !strings.Contains(err.Error(), tc.version) || !strings.Contains(err.Error(), tc.hint) ||
				!strings.Contains(err.Error(), "c3d4e5f6a7b8") {
				t.Errorf("error = %q", err)
			}
		})
	}
}

func TestRefusesAnEmptyVersionTable(t *testing.T) {
	path := withVersion(t, "x")
	conn, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("DELETE FROM alembic_version"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if d, err := db.Open(path); err == nil {
		d.Close()
		t.Fatal("started on a database without a version row")
	}
}

func TestStampsTablesWithoutVersion(t *testing.T) {
	// A database that predates Alembic tracking: Python stamped it to head and went on
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`CREATE TABLE users (id INTEGER NOT NULL, nickname VARCHAR NOT NULL, PRIMARY KEY (id));
		INSERT INTO users (nickname) VALUES ('Mia')`); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	versions, err := d.Q.AlembicVersions(context.Background())
	if err != nil || len(versions) != 1 || versions[0] != "c3d4e5f6a7b8" {
		t.Errorf("versions = %v, %v; want the head", versions, err)
	}
	var n int
	if err := d.Conn.QueryRow("SELECT count(*) FROM users").Scan(&n); err != nil || n != 1 {
		t.Errorf("the existing rows changed: %d, %v", n, err)
	}
}

func TestRefusesTablesOfAnotherApp(t *testing.T) {
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`CREATE TABLE things (id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if d, err := db.Open(path); err == nil {
		d.Close()
		t.Fatal("started on a database of something else")
	}
}

func TestOpenRefusesAFileThatIsNoDatabase(t *testing.T) {
	path := tempPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("this is not an SQLite database, only some text of some length"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d, err := db.Open(path); err == nil {
		d.Close()
		t.Fatal("started on a text file")
	}
}

func TestTxCommitsAndRollsBack(t *testing.T) {
	d := open(t)
	ctx := context.Background()
	err := d.Tx(ctx, func(tx *db.Queries) error {
		return tx.CreateRole(ctx, q.CreateRoleParams{Name: "Kept", MultiplierValue: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err = d.Tx(ctx, func(tx *db.Queries) error {
		if err := tx.CreateRole(ctx, q.CreateRoleParams{Name: "Lost", MultiplierValue: 1}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if _, err := d.Q.GetRoleByName(ctx, "Kept"); err != nil {
		t.Errorf("committed role missing: %v", err)
	}
	if _, err := d.Q.GetRoleByName(ctx, "Lost"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("rolled-back role found: %v", err)
	}
}

func TestTxRollsBackOnPanicAndFreesTheConnection(t *testing.T) {
	d := open(t)
	ctx := context.Background()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed")
			}
		}()
		_ = d.Tx(ctx, func(tx *db.Queries) error {
			_ = tx.CreateRole(ctx, q.CreateRoleParams{Name: "Lost", MultiplierValue: 1})
			panic("boom")
		})
	}()
	done := make(chan error, 1)
	go func() { _, err := d.Q.GetRoleByName(ctx, "Lost"); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("err = %v, want no rows", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the connection stayed with the panicked transaction")
	}
}

func TestTxFinishesWhenTheClientHangsUp(t *testing.T) {
	d := open(t)
	ctx, cancel := context.WithCancel(context.Background())
	err := d.Tx(ctx, func(tx *db.Queries) error {
		cancel() // the client goes away in the middle of the write
		return tx.CreateRole(ctx, q.CreateRoleParams{Name: "Done", MultiplierValue: 1})
	})
	if err != nil {
		t.Fatalf("a hung-up client broke the write: %v", err)
	}
	if _, err := d.Q.GetRoleByName(context.Background(), "Done"); err != nil {
		t.Errorf("the write was lost: %v", err)
	}
}

func TestTimeIsStoredAsPythonStoresIt(t *testing.T) {
	at := db.Time{Time: time.Date(2026, 12, 14, 10, 16, 47, 0, time.UTC)}
	v, err := at.Value()
	if err != nil || v != "2026-12-14 10:16:47.000000" {
		t.Errorf("Value = %v, %v; the fraction is always there", v, err)
	}
	// A time in another zone is stored as UTC
	berlin := time.FixedZone("CET", 3600)
	v, _ = db.Time{Time: time.Date(2026, 12, 14, 11, 16, 47, 123456000, berlin)}.Value()
	if v != "2026-12-14 10:16:47.123456" {
		t.Errorf("Value = %v", v)
	}
	var back db.Time
	if err := back.Scan("2026-12-14 10:16:47"); err != nil || !back.Equal(at.Time) {
		t.Errorf("Scan without a fraction = %v, %v", back, err)
	}
	if err := back.Scan("2026-12-14 10:16:47.123456"); err != nil || back.Nanosecond() != 123456000 {
		t.Errorf("Scan with a fraction = %v, %v", back, err)
	}
}

func TestOpenKeepsPythonsJournalMode(t *testing.T) {
	// journal_mode is stored in the file: Go must leave it as Python (the default rollback journal) makes it
	pythonMade := func(t *testing.T) string {
		path := tempPath(t)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		schema, err := os.ReadFile("create_head.sql")
		if err != nil {
			t.Fatal(err)
		}
		conn, err := sql.Open("sqlite3", "file:"+path)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.Exec(string(schema)); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec("INSERT INTO alembic_version VALUES (?)", db.Head); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, path := range map[string]func(*testing.T) string{"fresh": tempPath, "Python-made": pythonMade} {
		t.Run(name, func(t *testing.T) {
			p := path(t)
			d, err := db.Open(p)
			if err != nil {
				t.Fatal(err)
			}
			var mode string
			if err := d.Conn.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "delete" {
				t.Errorf("journal_mode = %q, %v; want delete", mode, err)
			}
			if _, err := d.Conn.Exec("INSERT INTO roles (name, multiplier_value) VALUES ('X', 1)"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(p + "-wal"); err == nil {
				t.Error("a -wal file exists beside the database")
			}
			d.Close()
			if _, err := os.Stat(p + "-wal"); err == nil {
				t.Error("a -wal file exists after close")
			}
		})
	}
}
