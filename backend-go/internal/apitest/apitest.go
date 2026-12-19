// Package apitest is the shared setup of the API tests: a fresh temporary database with the roles seeded, a fake
// family hub with a parent, a clock the test fixes, and requests straight into the handler.
package apitest

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/frankandreas/family-hub/go/hub"
	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/family-chore/backend-go/internal/api"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
	"github.com/frankandreas/family-chore/backend-go/internal/startup"
)

// Admin is the parent every test starts with in the fake hub.
const Admin = "Admin"

// Today is the day the test clock stands at (noon UTC), unless a test moves it.
var Today = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

// Headers are request headers.
type Headers map[string]string

// Server is one test's app: its database, fake hub, clock and handler.
type Server struct {
	t *testing.T
	// DB is the test's database (a temporary file), with the roles seeded.
	DB *db.DB
	// Fake is the family hub the app asks: add people with Fake.Add(name, role).
	Fake *fakehub.Hub
	// Client is the app's hub client, as the fake hub's transport serves it.
	Client *hub.Client
	// Clock is the app's time, fixed at Today.
	Clock *clock.Fixed
	// Settings the handler was built with.
	Settings config.Settings
	Handler  http.Handler
}

// Option changes what New builds, before the handler is made.
type Option func(*api.Deps)

// WithEvents sets the broker the API broadcasts to.
func WithEvents(b events.Broker) Option { return func(d *api.Deps) { d.Events = b } }

// WithPush sets the push sender.
func WithPush(p push.Sender) Option { return func(d *api.Deps) { d.Push = p } }

// WithSettings sets the settings (the default is a test's: TESTING True, a temporary database URL).
func WithSettings(s config.Settings) Option { return func(d *api.Deps) { d.Settings = s } }

// New is the setup every test starts with: a temporary database (schema created, roles seeded), a fake hub with the
// parent Admin, and the clock at Today. The database closes with the test.
func New(t *testing.T, opts ...Option) *Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := startup.SeedRoles(t.Context(), conn, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	client := &hub.Client{DefaultAppKey: "chores"}
	s := &Server{
		t: t, DB: conn, Client: client, Clock: clock.NewFixed(Today),
		Settings: config.Settings{
			Testing: "True", DatabaseURL: "sqlite:///" + path, VapidClaimsEmail: "mailto:admin@example.com",
			HubAppKey: "chores",
		},
	}
	s.Fake = fakehub.New(client)
	s.Fake.Add(Admin, "PARENT")
	t.Cleanup(func() { client.Forget(nil) })

	deps := api.Deps{DB: conn, Settings: s.Settings, Hub: client, Clock: s.Clock}
	for _, opt := range opts {
		opt(&deps)
	}
	s.Settings = deps.Settings
	s.Handler = api.New(deps)
	return s
}

// Response is an answer of the handler.
type Response struct {
	t      *testing.T
	Status int
	Header http.Header
	Body   []byte
}

// Decode reads the JSON body into v.
func (r *Response) Decode(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		r.t.Fatalf("answer %d is not the JSON expected (%v): %s", r.Status, err, r.Body)
	}
}

// JSON is the body as a JSON object.
func (r *Response) JSON() map[string]any {
	r.t.Helper()
	var m map[string]any
	r.Decode(&m)
	return m
}

// List is the body as a JSON list of objects.
func (r *Response) List() []map[string]any {
	r.t.Helper()
	var l []map[string]any
	r.Decode(&l)
	return l
}

// Detail is the body's "detail".
func (r *Response) Detail() any { return r.JSON()["detail"] }

// Do sends a request without a login; body (unless nil) goes as JSON.
func (s *Server) Do(method, path string, body any, headers ...Headers) *Response {
	s.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, h := range headers {
		for k, v := range h {
			req.Header.Set(k, v)
		}
	}
	return s.Serve(req)
}

// Serve is the handler's answer to the request. It never ends the test, so it may run in a goroutine.
func (s *Server) Serve(req *http.Request) *Response {
	rec := httptest.NewRecorder()
	s.Handler.ServeHTTP(rec, req)
	return &Response{t: s.t, Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
}

// Actor is a person of the fake hub making requests: logged in with their hub token (a Bearer login).
type Actor struct {
	s    *Server
	Name string
}

// As is the person named, who must be in the fake hub (Fake.Add); their requests carry their hub token.
func (s *Server) As(person string) *Actor { return &Actor{s: s, Name: person} }

// Headers are the person's login headers.
func (a *Actor) Headers() Headers { return Headers{"Authorization": "Bearer " + fakehub.Token(a.Name)} }

// Do sends a request as the person.
func (a *Actor) Do(method, path string, body any) *Response {
	a.s.t.Helper()
	return a.s.Do(method, path, body, a.Headers())
}

// Get is Do with GET and no body.
func (a *Actor) Get(path string) *Response {
	a.s.t.Helper()
	return a.Do(http.MethodGet, path, nil)
}
