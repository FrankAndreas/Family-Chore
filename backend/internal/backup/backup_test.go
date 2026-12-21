package backup_test

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/backup"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// newDB makes a database with one role, `name`, and returns its path (closed: as the update script finds it).
func newDB(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "chorespec.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Q.CreateRole(context.Background(), q.CreateRoleParams{Name: name, MultiplierValue: 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func roles(t *testing.T, path string) []string {
	t.Helper()
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.Conn.Query("SELECT name FROM roles ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	return names
}

func TestBackupRestoreRoundTrip(t *testing.T) {
	path := newDB(t, "Before")
	copyPath := filepath.Join(t.TempDir(), "copy.db")
	if err := backup.Backup(path, copyPath, nil); err != nil {
		t.Fatal(err)
	}

	// The database changes after the backup (and carries the server's open log)
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Q.CreateRole(context.Background(), q.CreateRoleParams{Name: "After", MultiplierValue: 1}); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if got := roles(t, path); strings.Join(got, ",") != "Before,After" {
		t.Fatalf("roles before the restore = %v", got)
	}

	if err := backup.Restore(path, copyPath, nil); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, path); strings.Join(got, ",") != "Before" {
		t.Errorf("roles after the restore = %v, want only Before", got)
	}
}

func TestBackupAndRestoreThroughPipes(t *testing.T) {
	// The update script's "backup -" and "restore -"
	path := newDB(t, "Piped")
	var buf bytes.Buffer
	if err := backup.Backup(path, "-", &buf); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("SQLite format 3\x00")) {
		t.Fatal("the stream is no SQLite database")
	}
	other := filepath.Join(t.TempDir(), "x", "chorespec.db")
	if err := backup.Restore(other, "-", &buf); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, other); strings.Join(got, ",") != "Piped" {
		t.Errorf("roles = %v", got)
	}
}

func TestBackupOfAMissingDatabaseFailsAndWritesNothing(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "copy.db")
	if err := backup.Backup(filepath.Join(t.TempDir(), "none.db"), dest, nil); err == nil {
		t.Fatal("backed up a database that is not there")
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("a file was written")
	}
	entries, _ := os.ReadDir(filepath.Dir(dest))
	if len(entries) != 0 {
		t.Errorf("leftovers beside dest: %v", entries)
	}
}

func TestRestoreRefusesForeignFile(t *testing.T) {
	path := newDB(t, "Safe")
	dir := t.TempDir()

	notSQLite := filepath.Join(dir, "text.db")
	if err := os.WriteFile(notSQLite, []byte("hello, this is not a database at all, but it is long enough"), 0o644); err != nil {
		t.Fatal(err)
	}

	// SQLite without alembic_version
	noVersion := filepath.Join(dir, "other.db")
	conn, err := sql.Open("sqlite3", "file:"+noVersion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("CREATE TABLE users (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	// Another app's database: it has an alembic_version, but not this app's tables
	otherApp := filepath.Join(dir, "otherapp.db")
	conn, err = sql.Open("sqlite3", "file:"+otherApp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`CREATE TABLE alembic_version (version_num VARCHAR(32) NOT NULL);
		INSERT INTO alembic_version VALUES ('c3d4e5f6a7b8'); CREATE TABLE things (id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	// This app's database at another version
	oldVersion := newDB(t, "Old")
	conn, err = sql.Open("sqlite3", "file:"+oldVersion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("UPDATE alembic_version SET version_num = '3994ea1ef68c'"); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	for name, tc := range map[string]struct{ src, want string }{
		"not SQLite":              {notSQLite, "not an SQLite database"},
		"no alembic_version":      {noVersion, "no alembic_version"},
		"another app":             {otherApp, "lacks the tables"},
		"another Alembic version": {oldVersion, "3994ea1ef68c"},
		"a file that isn't there": {filepath.Join(dir, "gone.db"), "no such file"},
	} {
		t.Run(name, func(t *testing.T) {
			err := backup.Restore(path, tc.src, nil)
			if err == nil {
				t.Fatal("restored a file that is not a backup of this app")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to mention %q", err, tc.want)
			}
			// The database is as it was
			if got := roles(t, path); strings.Join(got, ",") != "Safe" {
				t.Errorf("roles = %v after the refusal", got)
			}
		})
	}
}

func TestRestoreReplacesADamagedDatabaseAndKeepsACopy(t *testing.T) {
	good := newDB(t, "Good")
	copyPath := filepath.Join(t.TempDir(), "copy.db")
	if err := backup.Backup(good, copyPath, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "chorespec.db")
	garbage := []byte(strings.Repeat("this is no database ", 50))
	if err := os.WriteFile(path, garbage, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := backup.Restore(path, copyPath, nil); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, path); strings.Join(got, ",") != "Good" {
		t.Errorf("roles = %v", got)
	}
	kept, _ := filepath.Glob(path + ".damaged-*")
	if len(kept) != 1 {
		t.Fatalf("copies of the damaged file: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); !bytes.Equal(b, garbage) {
		t.Error("the kept copy is not the damaged file")
	}
}

func TestCreateWritesATimestampedBackup(t *testing.T) {
	path := newDB(t, "Admin")
	m, err := backup.New(path, filepath.Join(t.TempDir(), "backups"))
	if err != nil {
		t.Fatal(err)
	}
	m.Now = func() time.Time { return time.Date(2026, 12, 19, 2, 0, 5, 0, time.FixedZone("CET", 3600)) }
	got, err := m.Create()
	if err != nil {
		t.Fatal(err)
	}
	// The stamp is UTC
	if filepath.Base(got) != "chorespec_mvp_20261219_010005.db" {
		t.Errorf("name = %s", filepath.Base(got))
	}
	if r := roles(t, got); strings.Join(r, ",") != "Admin" {
		t.Errorf("roles in the backup = %v", r)
	}
}

func TestCreateOfAMissingDatabaseFails(t *testing.T) {
	m, err := backup.New(filepath.Join(t.TempDir(), "none.db"), filepath.Join(t.TempDir(), "backups"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(); err == nil || !strings.Contains(err.Error(), "Database file not found") {
		t.Errorf("err = %v", err)
	}
}

func TestCleanupDeletesBackupsOlderThanRetention(t *testing.T) {
	dir := t.TempDir()
	m, err := backup.New("unused", dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 2, 0, 0, 0, time.UTC)
	m.Now = func() time.Time { return now }
	files := map[string]time.Duration{
		"chorespec_mvp_old.db":    9 * 24 * time.Hour,
		"chorespec_mvp_edge.db":   7*24*time.Hour + 23*time.Hour, // 7 whole days: kept, as Python's .days
		"chorespec_mvp_eight.db":  8 * 24 * time.Hour,
		"chorespec_mvp_new.db":    time.Hour,
		"other.db":                30 * 24 * time.Hour, // not one of ours
		"chorespec_mvp_notes.txt": 30 * 24 * time.Hour,
	}
	for name, age := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	deleted, err := m.Cleanup(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 2 {
		t.Errorf("deleted = %v, want the 9 and the 8 days old", deleted)
	}
	for name, gone := range map[string]bool{
		"chorespec_mvp_old.db": true, "chorespec_mvp_eight.db": true, "chorespec_mvp_edge.db": false,
		"chorespec_mvp_new.db": false, "other.db": false, "chorespec_mvp_notes.txt": false,
	} {
		_, err := os.Stat(filepath.Join(dir, name))
		if gone != os.IsNotExist(err) {
			t.Errorf("%s: gone = %v, want %v", name, os.IsNotExist(err), gone)
		}
	}
}

func TestCreateRemovesLeftoversOfAKilledBackup(t *testing.T) {
	path := newDB(t, "Leftover")
	dir := filepath.Join(t.TempDir(), "backups")
	m, err := backup.New(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, ".chore-backup-123456")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "chorespec.db"), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Not ours: another prefix, and a plain file with ours
	other := filepath.Join(dir, ".other-backup-1")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ".chore-backup-file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("the leftover folder is still there")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a folder with another name was removed: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("a plain file was removed: %v", err)
	}
}
