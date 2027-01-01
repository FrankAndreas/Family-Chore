// Package config reads the backend's environment variables, with Python's names and defaults (backend/config.py).
package config

import (
	"errors"
	"os"
	"strings"
)

// Settings are the environment variables the backend reads. Others (such as an old .env's SMTP_*) are ignored.
type Settings struct {
	// Testing is TESTING: "True" switches the rate limiter off (Python also made the tables directly; Go always checks
	// or creates the schema the same way).
	Testing string
	// DatabaseURL is DATABASE_URL, always a sqlite:/// URL (Load refuses anything else).
	DatabaseURL string
	// CORSOrigins is CORS_ORIGINS: a comma-separated list; empty means the Vite and React dev servers.
	CORSOrigins string

	// VapidClaimsEmail is VAPID_CLAIMS_EMAIL (the "sub" claim of push messages).
	VapidClaimsEmail string
	// VapidPrivateKey and VapidPublicKey are VAPID_PRIVATE_KEY and VAPID_PUBLIC_KEY; empty: push is off.
	VapidPrivateKey string
	VapidPublicKey  string

	// HubURL, HubPublicURL and HubAppKey are HUB_URL, HUB_PUBLIC_URL and HUB_APP_KEY. The hub client reads them from
	// the environment itself; they are here for the start-up log and for tests.
	HubURL       string
	HubPublicURL string
	HubAppKey    string

	// ResendAPIKey and MailFrom are RESEND_API_KEY and MAIL_FROM: mails go out through Resend when both are set.
	ResendAPIKey string
	MailFrom     string
	// MailOutbox is MAIL_OUTBOX, a folder: mails are written there as files instead of being sent (tests, the e2e run).
	MailOutbox string
	// AppPublicURL is APP_PUBLIC_URL, the address the family opens the app at; without it mails carry no link.
	AppPublicURL string
	// WallKey is WALL_KEY, by which the family hub gets today's chores for its wall; empty: nobody does.
	WallKey string
}

// ErrNotSQLite is Python's refusal of any other DATABASE_URL.
var ErrNotSQLite = errors.New("DATABASE_URL must be a SQLite URL (sqlite:///path/to/file.db); " +
	"this app no longer supports other databases")

// Load reads the settings from the environment. A DATABASE_URL that is not a sqlite:/// URL is refused (an empty one
// too, as in Python: only an unset one means the default).
func Load() (Settings, error) {
	s := Settings{
		Testing:          get("TESTING", "False"),
		DatabaseURL:      get("DATABASE_URL", "sqlite:///./sql_app.db"),
		CORSOrigins:      get("CORS_ORIGINS", ""),
		VapidClaimsEmail: get("VAPID_CLAIMS_EMAIL", "mailto:admin@example.com"),
		VapidPrivateKey:  get("VAPID_PRIVATE_KEY", ""),
		VapidPublicKey:   get("VAPID_PUBLIC_KEY", ""),
		HubURL:           get("HUB_URL", ""),
		HubPublicURL:     get("HUB_PUBLIC_URL", ""),
		HubAppKey:        get("HUB_APP_KEY", "chores"),
		ResendAPIKey:     get("RESEND_API_KEY", ""),
		MailFrom:         get("MAIL_FROM", ""),
		MailOutbox:       get("MAIL_OUTBOX", ""),
		AppPublicURL:     get("APP_PUBLIC_URL", ""),
		WallKey:          strings.TrimSpace(get("WALL_KEY", "")),
	}
	if !strings.HasPrefix(s.DatabaseURL, "sqlite:///") {
		return Settings{}, ErrNotSQLite
	}
	return s, nil
}

// get is the variable's value; def when it is unset (an empty value is taken as it is, as pydantic does).
func get(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return def
}

// MailConfigured tells whether mails can go out: a sender, and a Resend key or an outbox folder.
func (s Settings) MailConfigured() bool {
	return s.MailFrom != "" && (s.ResendAPIKey != "" || s.MailOutbox != "")
}

// DBPath is the database file of DatabaseURL, relative to the working directory (/app in the image) unless absolute:
// sqlite:///./data/x.db is ./data/x.db, sqlite:////app/data/x.db is /app/data/x.db. ":memory:" stays as it is.
func (s Settings) DBPath() string {
	return strings.TrimPrefix(s.DatabaseURL, "sqlite:///")
}

// defaultOrigins are the local Vite and React dev servers.
var defaultOrigins = []string{
	"http://localhost:5173",
	"http://127.0.0.1:5173",
	"http://localhost:5174",
	"http://localhost:3000",
}

// AllowedOrigins are the origins CORS lets in: CORS_ORIGINS split at commas, stripped, without empty entries; the dev
// servers when CORS_ORIGINS is empty (a value of only commas or blanks means none, as in Python).
func (s Settings) AllowedOrigins() []string {
	if s.CORSOrigins == "" {
		return append([]string(nil), defaultOrigins...)
	}
	var out []string
	for _, origin := range strings.Split(s.CORSOrigins, ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			out = append(out, origin)
		}
	}
	return out
}
