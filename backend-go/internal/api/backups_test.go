package api_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	bg "github.com/frankandreas/family-chore/backend-go/internal/background"
)

func TestBackupsRunAdminOnly(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Kim", "Child")
	wantError(t, s.Do("POST", "/backups/run", nil), 401, "not_logged_in")
	wantError(t, s.As("Kim").Do("POST", "/backups/run", nil), 403, "Not enough permissions")
	if files, _ := filepath.Glob(filepath.Join(s.Backups.Dir, "*.db")); len(files) != 0 {
		t.Fatalf("a child made a backup: %v", files)
	}
	r := s.As(admin).Do("POST", "/backups/run", nil)
	wantStatus(t, r, 200)
	if got := r.JSON(); len(got) != 1 || got["status"] != "Backup queued in background" {
		t.Fatalf("answer = %s", r.Body)
	}
	// it runs after the answer
	if !bg.Wait(10 * time.Second) {
		t.Fatal("the backup did not finish")
	}
	files, _ := filepath.Glob(filepath.Join(s.Backups.Dir, "chorespec_mvp_*.db"))
	if len(files) != 1 {
		t.Fatalf("backups = %v", files)
	}
}
