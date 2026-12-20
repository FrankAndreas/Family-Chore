package main

import (
	"bytes"
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/background"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/keys"
)

// env points DATABASE_URL at a new database in a temporary folder and returns the file's path.
func env(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data", "chorespec.db")
	t.Setenv("DATABASE_URL", "sqlite:///"+path)
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Conn.Exec(`INSERT INTO roles (name, multiplier_value) VALUES ('Mark', 1)`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	return path
}

func marks(t *testing.T, path string) int {
	t.Helper()
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.Conn.QueryRow("SELECT count(*) FROM roles WHERE name = 'Mark'").Scan(&n); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	return n
}

func TestBackupAndRestoreCommands(t *testing.T) {
	path := env(t)
	copyPath := filepath.Join(t.TempDir(), "copy.db")
	if err := run([]string{"backup", copyPath}, os.Stdout); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Conn.Exec("DELETE FROM roles"); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if marks(t, path) != 0 {
		t.Fatal("setup: the role is still there")
	}
	if err := restoreCmd([]string{copyPath}, nil); err != nil {
		t.Fatal(err)
	}
	if marks(t, path) != 1 {
		t.Error("the restore did not bring the role back")
	}
}

func TestBackupToStdoutAndRestoreFromStdin(t *testing.T) {
	path := env(t)
	var buf bytes.Buffer
	if err := run([]string{"backup", "-"}, &buf); err != nil {
		t.Fatal(err)
	}
	d, _ := db.Open(path)
	d.Conn.Exec("DELETE FROM roles")
	d.Close()
	if err := restoreCmd([]string{"-"}, &buf); err != nil {
		t.Fatal(err)
	}
	if marks(t, path) != 1 {
		t.Error("the role did not come back")
	}
}

func TestRestoreRefusesTheDatabaseItself(t *testing.T) {
	path := env(t)
	if err := restoreCmd([]string{path}, nil); err == nil || !strings.Contains(err.Error(), "itself") {
		t.Errorf("err = %v", err)
	}
}

func TestCommandsNeedAnArgument(t *testing.T) {
	env(t)
	for _, cmd := range []string{"backup", "restore"} {
		if err := run([]string{cmd}, os.Stdout); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%s without a path: %v", cmd, err)
		}
	}
}

func TestCommandsRefuseAnotherDatabase(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgresql://u:p@db/chore")
	for _, args := range [][]string{{"backup", "-"}, {"restore", "-"}, {"serve"}} {
		err := run(args, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "DATABASE_URL must be a SQLite URL") {
			t.Errorf("%v: err = %v", args, err)
		}
		if err != nil && strings.Contains(err.Error(), "p@db") {
			t.Errorf("the error shows the URL: %v", err)
		}
	}
}

func TestGenerateKeysCommand(t *testing.T) {
	var buf bytes.Buffer
	if err := run([]string{"generate-keys"}, &buf); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "VAPID_PRIVATE_KEY=") || !strings.HasPrefix(lines[1], "VAPID_PUBLIC_KEY=") {
		t.Errorf("output = %q", buf.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	if err := run([]string{"frobnicate"}, os.Stdout); err == nil || !strings.Contains(err.Error(), "frobnicate") {
		t.Errorf("err = %v", err)
	}
}

func TestServeAddr(t *testing.T) {
	for args, want := range map[string]string{"": ":8000", "--port 9001": ":9001"} {
		got, err := serveAddr(strings.Fields(args))
		if err != nil || got != want {
			t.Errorf("serveAddr(%q) = %q, %v; want %q", args, got, err, want)
		}
	}
	for _, args := range []string{"--port 0", "--port 70000", "extra"} {
		if _, err := serveAddr(strings.Fields(args)); err == nil {
			t.Errorf("serveAddr(%q) accepted", args)
		}
	}
}

func TestHealthcheckFollowsThePort(t *testing.T) {
	for args, want := range map[string]string{"": "http://localhost:8000/", "--port 9001": "http://localhost:9001/"} {
		got, err := healthcheckURL(strings.Fields(args))
		if err != nil || got != want {
			t.Errorf("healthcheckURL(%q) = %q, %v; want %q", args, got, err, want)
		}
	}
	if _, err := healthcheckURL([]string{"--port", "0"}); err == nil {
		t.Error("healthcheckURL accepted port 0")
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer ok.Close()
	if err := healthcheck(ok.URL); err != nil {
		t.Errorf("healthy server: %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	if err := healthcheck(bad.URL); err == nil {
		t.Error("a 500 passed the healthcheck")
	}
}

func TestServeUntilStopsGracefully(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveUntil(ctx, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) }), l, time.Second)
	}()
	if err := healthcheck("http://" + l.Addr().String()); err != nil {
		t.Fatal(err)
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serveUntil = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}

func TestStartPushWithoutKeysIsOff(t *testing.T) {
	s := apitest.New(t)
	if sender := startPush(config.Settings{}, s.DB); sender.Enabled() {
		t.Fatal("push is on without keys")
	}
}

// Review Focus 5: the NAS's .env still names the PEM file Python generated; the start goes on, push is off
func TestStartPushWithAPEMPathIsOffAndDoesNotFail(t *testing.T) {
	s := apitest.New(t)
	lines, err := keys.EnvLines()
	if err != nil {
		t.Fatal(err)
	}
	public := strings.TrimPrefix(lines[1], "VAPID_PUBLIC_KEY=")
	sender := startPush(config.Settings{VapidPrivateKey: "/app/backend/private_key.pem", VapidPublicKey: public}, s.DB)
	if sender == nil || sender.Enabled() {
		t.Fatalf("sender = %v", sender)
	}
}

func TestStartPushWithAGeneratedPairIsOn(t *testing.T) {
	s := apitest.New(t)
	lines, _ := keys.EnvLines()
	sender := startPush(config.Settings{
		VapidPrivateKey: strings.TrimPrefix(lines[0], "VAPID_PRIVATE_KEY="), VapidPublicKey: strings.TrimPrefix(lines[1], "VAPID_PUBLIC_KEY="),
		VapidClaimsEmail: "mailto:admin@example.com",
	}, s.DB)
	if !sender.Enabled() {
		t.Fatal("push is off with a generated pair")
	}
}

// An open live stream must not hold the stop for its grace time, and a push on its way is waited for.
func TestStopEndsStreamsAndWaitsForBackgroundWork(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub(4)
	stream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sub := hub.Subscribe()
		defer sub.Close()
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		for range sub.C {
		}
	})
	ctx, stop := context.WithCancel(context.Background())
	var pushDone atomic.Bool
	jobsDone := make(chan struct{})
	close(jobsDone)
	done := make(chan error, 1)
	go func() {
		done <- serveUntil(ctx, stream, l, 5*time.Second, stopHooks{
			before: hub.Close,
			after:  func(ctx context.Context) { waitForWork(ctx, func() {}, jobsDone) },
		})
	}()
	resp, err := http.Get("http://" + l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	background.Go(func() { time.Sleep(300 * time.Millisecond); pushDone.Store(true) })
	started := time.Now()
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serveUntil = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("the stop took %v: the open stream held it", took)
	}
	if !pushDone.Load() {
		t.Error("the stop did not wait for the background work")
	}
}
