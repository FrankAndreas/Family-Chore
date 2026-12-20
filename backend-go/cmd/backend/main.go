// Command backend is the chore app's backend: serve (default; --port for another port than 8000), healthcheck,
// openapi, backup <path|-> and restore <path|-> (a consistent copy of the database and its way back, for the update
// script and a manual rollback) and generate-keys (a VAPID key pair as .env lines).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/frankandreas/family-hub/go/hub"
	"github.com/frankandreas/family-hub/go/pictures"

	"github.com/frankandreas/family-chore/backend-go/internal/api"
	"github.com/frankandreas/family-chore/backend-go/internal/background"
	"github.com/frankandreas/family-chore/backend-go/internal/backup"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/jobs"
	"github.com/frankandreas/family-chore/backend-go/internal/keys"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
	"github.com/frankandreas/family-chore/backend-go/internal/photos"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
	"github.com/frankandreas/family-chore/backend-go/internal/startup"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "backend:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return serve(args)
	case "healthcheck":
		url, err := healthcheckURL(args)
		if err != nil {
			return err
		}
		return healthcheck(url)
	case "openapi":
		return openapi(stdout)
	case "backup":
		return backupCmd(args, stdout)
	case "restore":
		return restoreCmd(args, os.Stdin)
	case "generate-keys":
		return generateKeys(stdout)
	}
	return fmt.Errorf("unknown command %q (serve, healthcheck, openapi, backup, restore, generate-keys)", cmd)
}

// Where the app keeps its files, relative to the working directory (/app in the image), as Python does.
const (
	uploadsDir = "uploads"
	backupsDir = "backups"
)

func serve(args []string) error {
	addr, err := serveAddr(args)
	if err != nil {
		return err
	}
	settings, err := config.Load()
	if err != nil {
		return err
	}
	// libvips, once, before the first photo
	if err := pictures.Start(); err != nil {
		return err
	}
	conn, err := db.Open(settings.DBPath())
	if err != nil {
		return err
	}
	defer conn.Close()
	// Python made the uploads folder at import
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		return err
	}
	// A crash during a photo's rename leaves a .part file
	if err := photos.RemoveLeftovers(uploadsDir); err != nil {
		slog.Warn("Could not remove leftovers in the uploads folder", "error", err)
	}
	backups, err := backup.New(settings.DBPath(), backupsDir)
	if err != nil {
		return err
	}
	zone, err := startup.Run(context.Background(), conn, func(ctx context.Context, loc *time.Location) (int, error) {
		return schedule.ResetIfNeeded(ctx, conn, clock.Real{Loc: loc}.Now())
	}, slog.Default())
	if err != nil {
		return err
	}
	client := &hub.Client{DefaultAppKey: "chores"}
	slog.Info("Family hub", "url", client.HubURL(), "logins", client.PublicURL(), "app_key", client.AppKey())
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	sender := startPush(settings, conn)
	mail := startMail(settings)
	stream := events.NewHub(events.DefaultBuffer)
	// The app's clock tells the family's time: their day is the app's day
	clk := clock.Real{Loc: zone}
	handler := api.New(api.Deps{
		DB: conn, Clock: clk, Settings: settings, Hub: client, UploadsDir: uploadsDir, Events: stream, Push: sender, Backups: backups, Mail: mail,
	})
	// The jobs, in the family's time zone: the day's tasks at 00:00, the backup at 02:00 and the reminder at 07:00
	scheduler := &jobs.Scheduler{
		Loc: zone, Clock: clk, Jobs: jobs.Standard(jobs.Deps{DB: conn, Clock: clk, Push: sender, Backups: backups, Mail: mail, AppURL: settings.AppPublicURL}),
	}
	jobsCtx, stopJobs := context.WithCancel(context.Background())
	jobsDone := make(chan struct{})
	go func() {
		defer close(jobsDone)
		scheduler.Run(jobsCtx)
	}()
	slog.Info("Scheduler started - daily reset at 00:00, backups at 02:00 and reminders at 07:00 in the timezone", "timezone", zone)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serveUntil(ctx, handler, listener, stopWithin, stopHooks{
		// An open live stream would hold the stop up for its whole time: end them first
		before: stream.Close,
		// What goes on beside the requests (the pushes, a manual backup, the running job) gets the rest of the time
		after: func(ctx context.Context) { waitForWork(ctx, stopJobs, jobsDone); waitForMail(mail) },
	})
}

// waitForWork ends the scheduler and waits for it and for the work that goes on beside the requests (pushes, a manual
// backup) until ctx's deadline.
func waitForWork(ctx context.Context, stopJobs func(), jobsDone <-chan struct{}) {
	stopJobs()
	select {
	case <-jobsDone:
	case <-ctx.Done():
		slog.Warn("A scheduled job was still running at the stop and is cut off")
		return
	}
	left := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		left = time.Until(deadline)
	}
	if !background.Wait(left) {
		slog.Warn("Background work (pushes, a backup) was still running at the stop and is cut off")
	}
}

// mailWait is how long the stop waits for queued mails, after the requests and jobs are done.
const mailWait = 25 * time.Second

// waitForMail lets the mails queued so far go out, so a normal stop doesn't lose them, for at most mailWait.
func waitForMail(mail *mailer.Mailer) {
	ctx, cancel := context.WithTimeout(context.Background(), mailWait)
	defer cancel()
	if !mail.Wait(ctx) {
		slog.Warn("Mails were still waiting at the stop and are lost")
	}
}

// startMail makes the mailer from the settings and says once whether mails are on.
func startMail(settings config.Settings) *mailer.Mailer {
	mail := mailer.New(settings)
	if mail.Configured() {
		slog.Info("Mails are on")
	} else {
		slog.Info("Mails are off: RESEND_API_KEY or MAIL_FROM is not set")
	}
	return mail
}

// startPush makes the push sender from the VAPID keys. Push is off, with a line in the log, when no key is set or one
// can't be used (for example the path of a PEM file left from the Python backend's generated keys): the start never
// fails over push, and the Settings page shows push as not set up.
func startPush(settings config.Settings, conn *db.DB) push.Sender {
	svc, err := push.New(conn, push.Config{
		Private: settings.VapidPrivateKey, Public: settings.VapidPublicKey, Subject: settings.VapidClaimsEmail,
	})
	switch {
	case err == nil:
		slog.Info("Push notifications are on")
	case errors.Is(err, push.ErrNoKeys):
		slog.Info("Push notifications are off: no VAPID keys are set (`backend generate-keys` makes a pair)")
	default:
		slog.Error("Push notifications are off: the VAPID keys can't be used", "error", err)
	}
	return svc
}

// stopWithin is how long stopping may take in all: Docker kills the app 10 seconds after the stop signal.
const stopWithin = 8 * time.Second

// serveUntil answers the listener's requests until ctx ends. Then it takes no more and lets those running finish
// within grace; the caller closes the database after it.
func serveUntil(ctx context.Context, handler http.Handler, listener net.Listener, grace time.Duration, hooks ...stopHooks) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	// No write timeout: it would end every live stream (/events); each stream sets a deadline per write itself
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	var failed error
	select {
	case failed = <-served:
		if errors.Is(failed, http.ErrServerClosed) {
			failed = nil
		}
	case <-ctx.Done():
	}
	stopping, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	for _, h := range hooks {
		if h.before != nil {
			h.before()
		}
	}
	if err := srv.Shutdown(stopping); err != nil {
		slog.Warn("Requests were still running at the stop and are cut off", "error", err)
		srv.Close()
	}
	for _, h := range hooks {
		if h.after != nil {
			h.after(stopping)
		}
	}
	return failed
}

// stopHooks is what the stop does besides ending the requests: before stops taking and holding them, after waits for
// the work that outlives them, within what is left of the grace time.
type stopHooks struct {
	before func()
	after  func(ctx context.Context)
}

// serveAddr reads serve's options: the port, 8000 unless --port says otherwise (the browser tests run it on another).
func serveAddr(args []string) (string, error) {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := flags.Int("port", 8000, "the port to listen on")
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if flags.NArg() > 0 {
		return "", errors.New("serve takes no arguments, only --port")
	}
	if *port < 1 || *port > 65535 {
		return "", fmt.Errorf("--port %d is no port", *port)
	}
	return fmt.Sprintf(":%d", *port), nil
}

// healthcheckURL is the address the running server answers on: port 8000, or the one --port names (the same flag as
// serve's, so a server started with --port is asked on its own port).
func healthcheckURL(args []string) (string, error) {
	addr, err := serveAddr(args)
	if err != nil {
		return "", err
	}
	return "http://localhost" + addr + "/", nil
}

// healthcheck exits 0 when the running server answers GET / (for the compose healthcheck, which the Python image
// answers on the same address).
func healthcheck(url string) error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health answered %s", resp.Status)
	}
	return nil
}

// openapi prints the API's OpenAPI document, with every type of the API.
func openapi(out io.Writer) error {
	doc, err := api.Document()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(doc))
	return err
}

// backupCmd writes a consistent copy of the database to the path given, or to out for "-" (the update script's backup).
func backupCmd(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: backend backup <path|->")
	}
	settings, err := config.Load()
	if err != nil {
		return err
	}
	return backup.Backup(settings.DBPath(), args[0], out)
}

// restoreCmd puts a backup (the file, or stdin for "-") back into the database. The server must be stopped.
func restoreCmd(args []string, in io.Reader) error {
	if len(args) != 1 {
		return errors.New("usage: backend restore <path|->")
	}
	settings, err := config.Load()
	if err != nil {
		return err
	}
	if args[0] != "-" {
		// The same file as the database would be read while it is written
		if same, _ := sameFile(args[0], settings.DBPath()); same {
			return errors.New("restore: the backup is the database itself")
		}
	}
	return backup.Restore(settings.DBPath(), args[0], in)
}

func sameFile(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(filepath.Clean(b))
	if err != nil {
		return false, err
	}
	return os.SameFile(ia, ib), nil
}

// generateKeys prints a VAPID key pair as .env lines.
func generateKeys(out io.Writer) error {
	lines, err := keys.EnvLines()
	if err != nil {
		return err
	}
	for _, line := range lines {
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}
