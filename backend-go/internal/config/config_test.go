package config_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/config"
)

func TestSqliteUrlsAreAccepted(t *testing.T) {
	for _, url := range []string{
		"sqlite:///./data/chorespec.db", "sqlite:////app/data/chorespec.db", "sqlite:///:memory:",
	} {
		t.Run(url, func(t *testing.T) {
			t.Setenv("DATABASE_URL", url)
			s, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if s.DatabaseURL != url {
				t.Errorf("DatabaseURL = %q, want %q", s.DatabaseURL, url)
			}
		})
	}
}

func TestOtherDatabasesAreRefused(t *testing.T) {
	for _, url := range []string{"postgresql://u:p@db:5432/chorespec", "postgres://x", "mysql://x", ""} {
		t.Run(url, func(t *testing.T) {
			t.Setenv("DATABASE_URL", url)
			_, err := config.Load()
			if !errors.Is(err, config.ErrNotSQLite) {
				t.Fatalf("err = %v, want ErrNotSQLite", err)
			}
			// Python's message: names DATABASE_URL and SQLite, and never the URL (it may hold a password)
			msg := err.Error()
			if msg != "DATABASE_URL must be a SQLite URL (sqlite:///path/to/file.db); "+
				"this app no longer supports other databases" {
				t.Errorf("message = %q", msg)
			}
		})
	}
}

func TestLeftoverSmtpSettingsAreIgnored(t *testing.T) {
	// An old .env may still have SMTP_*: it must not stop the backend
	t.Setenv("DATABASE_URL", "sqlite:///x.db")
	t.Setenv("SMTP_SERVER", "mail.example.com")
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.DatabaseURL != "sqlite:///x.db" {
		t.Errorf("DatabaseURL = %q", s.DatabaseURL)
	}
}

func TestDefaults(t *testing.T) {
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := config.Settings{
		Testing: "False", DatabaseURL: "sqlite:///./sql_app.db", VapidClaimsEmail: "mailto:admin@example.com",
		HubAppKey: "chores",
	}
	if s != want {
		t.Errorf("defaults = %+v, want %+v", s, want)
	}
}

func TestDBPath(t *testing.T) {
	for url, want := range map[string]string{
		"sqlite:///./data/chorespec.db":    "./data/chorespec.db",
		"sqlite:////app/data/chorespec.db": "/app/data/chorespec.db",
		"sqlite:///:memory:":               ":memory:",
	} {
		if got := (config.Settings{DatabaseURL: url}).DBPath(); got != want {
			t.Errorf("DBPath(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestAllowedOrigins(t *testing.T) {
	cases := map[string][]string{
		"": {"http://localhost:5173", "http://127.0.0.1:5173", "http://localhost:5174", "http://localhost:3000"},
		"https://a.example, https://b.example ,,": {"https://a.example", "https://b.example"},
		" , ": nil,
	}
	for in, want := range cases {
		got := (config.Settings{CORSOrigins: in}).AllowedOrigins()
		if !slices.Equal(got, want) {
			t.Errorf("AllowedOrigins(%q) = %v, want %v", in, got, want)
		}
	}
}
