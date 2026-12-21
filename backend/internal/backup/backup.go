// Package backup makes and restores copies of the database: the app's own backups (the 02:00 job and POST
// /backups/run; backend/backup.py) and the two commands the update script and a manual rollback use
// ("backend backup" and "backend restore"; the Go image has no Python to do it).
package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// tempPrefix starts the name of the folder a backup is made in, beside its destination.
const tempPrefix = ".chore-backup-"

// Manager makes the app's own backups of the database file at DBPath in Dir.
type Manager struct {
	DBPath string
	Dir    string
	// Now is the clock (nil: the real one).
	Now func() time.Time
	Log *slog.Logger
}

// New is a Manager for the database at dbPath that keeps its copies in dir, which it creates.
func New(dbPath, dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	return &Manager{DBPath: dbPath, Dir: dir}, nil
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) log() *slog.Logger {
	if m.Log != nil {
		return m.Log
	}
	return slog.Default()
}

// Create writes a timestamped copy, chorespec_mvp_<UTC YYYYmmdd_HHMMSS>.db, and returns its path.
func (m *Manager) Create() (string, error) {
	if _, err := os.Stat(m.DBPath); err != nil {
		return "", fmt.Errorf("Database file not found: %s", m.DBPath)
	}
	m.removeLeftovers()
	name := "chorespec_mvp_" + m.now().UTC().Format("20060102_150405") + ".db"
	dest := filepath.Join(m.Dir, name)
	if err := Backup(m.DBPath, dest, nil); err != nil {
		return "", fmt.Errorf("Failed to create backup: %w", err)
	}
	return dest, nil
}

// Cleanup deletes the app's backups older than retentionDays (whole days since their last change, as Python counts)
// and returns the files it deleted. One it can't delete is logged and left.
func (m *Manager) Cleanup(retentionDays int) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(m.Dir, "chorespec_mvp_*.db"))
	if err != nil {
		return nil, err
	}
	now := m.now()
	var deleted []string
	for _, file := range files {
		info, err := os.Stat(file)
		if err == nil {
			// Python: (now - mtime).days, the whole days (rounded down)
			age := int(math.Floor(now.Sub(info.ModTime()).Hours() / 24))
			if age > retentionDays {
				err = os.Remove(file)
				if err == nil {
					deleted = append(deleted, file)
				}
			}
		}
		if err != nil {
			m.log().Error("Error checking/deleting backup", "file", file, "error", err)
		}
	}
	return deleted, nil
}

// removeLeftovers deletes the temp folders (.chore-backup-*) a backup killed half way left in Dir. Only folders with
// that exact prefix, only here.
func (m *Manager) removeLeftovers() {
	entries, err := os.ReadDir(m.Dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(m.Dir, e.Name())); err != nil {
			m.log().Error("Could not remove a leftover of a killed backup", "folder", e.Name(), "error", err)
		}
	}
}

// Backup writes a consistent copy of the database file at path to dest, or to out when dest is "-": SQLite's VACUUM
// INTO, which reads one snapshot while the server may go on writing, then PRAGMA quick_check on the copy. The database
// is opened read-only and must exist. The copy is made beside dest first, so dest is either the whole copy or
// untouched (a copy that fails its check is not kept).
func Backup(path, dest string, out io.Writer) error {
	if path == ":memory:" || path == "" {
		return errors.New("backup: the database is not a file")
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	dir := os.TempDir()
	if dest != "-" {
		dir = filepath.Dir(dest)
	}
	tmp, err := os.MkdirTemp(dir, tempPrefix)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "chorespec.db")

	conn, err := sql.Open("sqlite3", "file:"+path+"?mode=ro&_busy_timeout=5000")
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer conn.Close()
	if _, err := conn.Exec("VACUUM INTO ?", copyPath); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := quickCheck(copyPath); err != nil {
		return fmt.Errorf("backup: the copy is damaged: %w", err)
	}
	if dest != "-" {
		if err := os.Rename(copyPath, dest); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		return nil
	}
	f, err := os.Open(copyPath)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer f.Close()
	if _, err := io.Copy(out, f); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}

// quickCheck runs PRAGMA quick_check on the database file.
func quickCheck(path string) error {
	conn, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer conn.Close()
	var found string
	if err := conn.QueryRow("PRAGMA quick_check(1)").Scan(&found); err != nil {
		return err
	}
	if found != "ok" {
		return errors.New(found)
	}
	return nil
}
