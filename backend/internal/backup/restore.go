package backup

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattn/go-sqlite3"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
)

// Restore puts a backup back into the database file at path: the file src, or what in has when src is "-". The backup
// is checked as a whole first (an SQLite database that passes quick_check, with this app's tables and exactly the
// Alembic version this backend works on), then copied in one transaction (SQLite's online-backup API) into the
// database's own file, which so keeps its owner. A database file too damaged for that is kept beside it as
// <path>.damaged-<time> and replaced. After an error the database is as it was. The server should be stopped.
func Restore(path, src string, in io.Reader) error {
	if path == ":memory:" || path == "" {
		return errors.New("restore: the database is not a file")
	}
	if src != "-" {
		f, err := os.Open(src)
		if err != nil {
			return fmt.Errorf("restore: %w", err)
		}
		defer f.Close()
		in = f
	}
	tmp, err := os.MkdirTemp("", ".chore-restore-")
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "backup.db")
	if err := save(copyPath, in); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	if err := Check(copyPath); err != nil {
		return fmt.Errorf("restore: the backup can't be used: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	err = copyInto(path, copyPath)
	if isDamage(err) {
		// The backup was read as a whole above: the damage is the database's
		err = replaceDamaged(path, copyPath)
	}
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	return nil
}

func save(path string, in io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(f, in); err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// Check tells whether the file is a whole database of this app at the version this backend works on. Other family
// apps' databases have Alembic's table too, so this app's own tables must be there as well.
func Check(path string) error {
	magic := []byte("SQLite format 3\x00")
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, len(magic))
	// Too short a file is none either
	if _, err := io.ReadFull(f, head); err != nil || !bytes.Equal(head, magic) {
		return errors.New("not an SQLite database")
	}
	if err := quickCheck(path); err != nil {
		return fmt.Errorf("damaged: %w", err)
	}
	conn, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer conn.Close()
	var tables []string
	rows, err := conn.Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return err
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !have["alembic_version"] {
		return errors.New("not a chore database (it has no alembic_version)")
	}
	for _, name := range []string{"users", "roles", "tasks", "task_instances"} {
		if !have[name] {
			tables = append(tables, name)
		}
	}
	if tables != nil {
		return fmt.Errorf("not a chore database (it lacks the tables %s)", strings.Join(tables, ", "))
	}
	var versions []string
	vrows, err := conn.Query("SELECT version_num FROM alembic_version")
	if err != nil {
		return err
	}
	defer vrows.Close()
	for vrows.Next() {
		var v string
		if err := vrows.Scan(&v); err != nil {
			return err
		}
		versions = append(versions, v)
	}
	if err := vrows.Err(); err != nil {
		return err
	}
	if len(versions) != 1 || versions[0] != db.Head {
		return fmt.Errorf("the backup is at version %q, this backend needs %s", strings.Join(versions, ","), db.Head)
	}
	return nil
}

// copyInto replaces the content of the database file at path by that of the file src.
func copyInto(path, src string) error {
	from, err := sql.Open("sqlite3", "file:"+src+"?mode=ro")
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := sql.Open("sqlite3", "file:"+path+"?_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer to.Close()
	return withDriver(from, func(fromConn *sqlite3.SQLiteConn) error {
		return withDriver(to, func(toConn *sqlite3.SQLiteConn) error {
			backup, err := toConn.Backup("main", fromConn, "main")
			if err != nil {
				return err
			}
			// All pages in one step: one transaction, which Finish rolls back unless it is done
			done, err := backup.Step(-1)
			if err == nil && !done {
				err = errors.New("the database is in use")
			}
			return errors.Join(err, backup.Finish())
		})
	})
}

// withDriver gives fn the driver's own connection, which has SQLite's online-backup API.
func withDriver(conn *sql.DB, fn func(*sqlite3.SQLiteConn) error) error {
	c, err := conn.Conn(context.Background())
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Raw(func(driver any) error { return fn(driver.(*sqlite3.SQLiteConn)) })
}

// isDamage tells the errors of a file SQLite can't read as a database from those of one it can't get at (locked, no
// permission).
func isDamage(err error) bool {
	var e sqlite3.Error
	if !errors.As(err, &e) {
		return false
	}
	// The low byte: the rest is SQLite's extended code
	code := e.Code & 0xff
	return code == sqlite3.ErrCorrupt || code == sqlite3.ErrNotADB
}

// replaceDamaged moves the database file at path, which SQLite can't read, aside (with its journal and log, which belong
// to its content) and restores the backup into a new file. All goes back if the restore fails.
func replaceDamaged(path, backup string) error {
	kept := path + ".damaged-" + time.Now().Format("20060102-150405")
	moved := map[string]string{}
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if err := os.Rename(path+suffix, kept+suffix); err != nil {
			if errors.Is(err, os.ErrNotExist) && suffix != "" {
				continue
			}
			putBack(moved)
			return fmt.Errorf("keeping a copy of the damaged database: %w", err)
		}
		moved[path+suffix] = kept + suffix
	}
	slog.Warn("The database is damaged and gets replaced; a copy is kept", "copy", kept)
	if err := copyInto(path, backup); err != nil {
		// An empty file would start as a new database
		os.Remove(path)
		putBack(moved)
		return err
	}
	return nil
}

// putBack renames the files moved (original -> kept) back.
func putBack(moved map[string]string) {
	for original, kept := range moved {
		_ = os.Rename(kept, original)
	}
}
