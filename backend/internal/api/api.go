// Package api builds the HTTP handler: the chore app's routes, served with Huma on net/http.
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/family-chore/backend-go/internal/analytics"
	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/backup"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/jobs"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
	"github.com/frankandreas/family-chore/backend-go/internal/notifications"
	"github.com/frankandreas/family-chore/backend-go/internal/photos"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
	"github.com/frankandreas/family-chore/backend-go/internal/ratelimit"
	"github.com/frankandreas/family-chore/backend-go/internal/rewards"
	"github.com/frankandreas/family-chore/backend-go/internal/roles"
	"github.com/frankandreas/family-chore/backend-go/internal/system"
	"github.com/frankandreas/family-chore/backend-go/internal/tasks"
	"github.com/frankandreas/family-chore/backend-go/internal/themes"
	"github.com/frankandreas/family-chore/backend-go/internal/transactions"
	"github.com/frankandreas/family-chore/backend-go/internal/users"
	"github.com/frankandreas/family-chore/backend-go/internal/wall"
)

// Deps is what the handlers need. Its fields come with the parts that use them.
type Deps struct {
	DB       *db.DB
	Settings config.Settings
	// Hub is the family hub as the chore app sees it.
	Hub *hub.Client
	// Auth resolves the logins and owns the people refresh (nil: a new one for DB and Hub).
	Auth *auth.Auth
	// Clock is the app's time (nil: the real one); tests fix it.
	Clock clock.Clock
	// Events broadcasts the live updates and serves GET /events when it is an *events.Hub (nil, or another Broker: the
	// stream is a Hub of its own, which only the routes of this API feed when nothing else broadcasts to it).
	Events events.Broker
	// Push sends notifications (nil: push is off).
	Push push.Sender
	// Mail sends the mails (nil: one is made from Settings).
	Mail *mailer.Mailer
	// Backups makes the app's backups, for POST /backups/run (nil: that route says it can't).
	Backups *backup.Manager
	// UploadsDir is the folder of the task photos (empty: "uploads", relative to the working directory).
	UploadsDir string
	// BodyTime is how long a request's body may take to arrive (0: 2 minutes).
	BodyTime time.Duration
}

// DefaultBodyTime is long enough for a 10 MB photo over a slow phone connection, and no longer.
const DefaultBodyTime = 2 * time.Minute

type server struct {
	Deps
	api huma.API
}

type rootOutput struct {
	Body struct {
		Message string `json:"message"`
	}
}

// New returns the API handler: the routes behind CORS as Python's CORSMiddleware makes it.
func New(deps Deps) http.Handler {
	_, mux := newServer(deps)
	return cors(fastAPIErrors(mux), deps.Settings.AllowedOrigins())
}

// Document is the API's OpenAPI document, as JSON (served at /openapi.json too). The frontend's types are generated
// from it.
func Document() ([]byte, error) {
	s, _ := newServer(Deps{})
	return json.MarshalIndent(s.api.OpenAPI(), "", "  ")
}

func newServer(deps Deps) (*server, *http.ServeMux) {
	if deps.Clock == nil {
		deps.Clock = clock.Real{}
	}
	if deps.Auth == nil {
		deps.Auth = auth.New(deps.DB, deps.Hub, nil)
	}
	if deps.Mail == nil {
		deps.Mail = mailer.New(deps.Settings)
	}
	if deps.UploadsDir == "" {
		deps.UploadsDir = "uploads"
	}
	if deps.BodyTime == 0 {
		deps.BodyTime = DefaultBodyTime
	}
	// The live stream: the Hub given, or one made here (the broker itself when none was given)
	hub, _ := deps.Events.(*events.Hub)
	if hub == nil {
		hub = events.NewHub(events.DefaultBuffer)
		if deps.Events == nil {
			deps.Events = hub
		}
	}
	// slowapi's "20/minute" per client for uploads; TESTING=True switches it off, as in Python
	var limiter *ratelimit.Limiter
	if deps.Settings.Testing != "True" {
		limiter = ratelimit.New(20, time.Minute, deps.Clock.Now)
	}
	mux := http.NewServeMux()
	s := &server{Deps: deps, api: jsonOnly{humago.New(exactRoot{mux}, newConfig())}}
	s.api.UseMiddleware(bodyDeadline(deps.BodyTime), auth.WithRequest, exactCase(s.api))

	huma.Register(s.api, huma.Operation{
		OperationID: "read_root",
		Method:      http.MethodGet,
		Path:        "/",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*rootOutput, error) {
		out := &rootOutput{}
		out.Body.Message = "Welcome to ChoreSpec API"
		return out, nil
	})
	users.Register(s.api, users.Deps{
		DB: deps.DB, Auth: deps.Auth, Hub: deps.Hub, Clock: deps.Clock, Events: deps.Events, Push: deps.Push,
	})
	roles.Register(s.api, roles.Deps{DB: deps.DB, Auth: deps.Auth})
	themes.Register(s.api, themes.Deps{DB: deps.DB, Auth: deps.Auth})
	tasks.Register(s.api, tasks.Deps{DB: deps.DB, Auth: deps.Auth, Clock: deps.Clock, Events: deps.Events, Push: deps.Push, Mail: deps.Mail,
		AppURL: deps.Settings.AppPublicURL, UploadsDir: deps.UploadsDir, Limiter: limiter})
	rewards.Register(s.api, rewards.Deps{DB: deps.DB, Auth: deps.Auth, Clock: deps.Clock, Events: deps.Events})
	transactions.Register(s.api, transactions.Deps{DB: deps.DB, Auth: deps.Auth})
	analytics.Register(s.api, analytics.Deps{DB: deps.DB, Auth: deps.Auth, Clock: deps.Clock})
	photos.Register(s.api, photos.Deps{Auth: deps.Auth, Dir: deps.UploadsDir})
	system.Register(s.api, system.Deps{DB: deps.DB, Auth: deps.Auth, Clock: deps.Clock, Events: deps.Events})
	notifications.Register(s.api, notifications.Deps{
		DB: deps.DB, Auth: deps.Auth, Clock: deps.Clock, Push: deps.Push, PublicKey: deps.Settings.VapidPublicKey, Mail: deps.Mail,
		Limiter: limiter, AppURL: deps.Settings.AppPublicURL,
	})
	jobs.Register(s.api, jobs.RouteDeps{Auth: deps.Auth, Backups: deps.Backups})
	wall.Register(s.api, wall.Deps{DB: deps.DB, Clock: deps.Clock, Key: deps.Settings.WallKey})
	events.Register(s.api, deps.Auth, hub)
	allowUnknownProperties(s.api.OpenAPI().Components.Schemas)
	return s, mux
}

// bodyDeadline cuts off the reading of a request's body that takes longer than d (a client that stops sending, or
// sends slower than a photo is worth). Only requests with a body: a deadline on a bodiless request would end a stream
// such as /events when it passes.
func bodyDeadline(d time.Duration) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if r, w := humago.Unwrap(ctx); r.Body != nil && r.Body != http.NoBody {
			// A writer without deadlines (tests' recorder) is fine: nothing slow there
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(d))
		}
		next(ctx)
	}
}

// jsonOnly answers in JSON whatever the request accepts (FastAPI did): the plain-text format is only for the 500, which
// picks it itself.
type jsonOnly struct{ huma.API }

func (j jsonOnly) Negotiate(accept string) (string, error) {
	ct, err := j.API.Negotiate(accept)
	if ct == "text/plain" {
		ct = "application/json"
	}
	return ct, err
}

// exactRoot registers a route that ends in a slash as exactly that path: Go's mux takes "GET /users/" for every path
// below it, FastAPI's routes are exact.
type exactRoot struct{ *http.ServeMux }

func (m exactRoot) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	if strings.HasSuffix(pattern, "/") {
		pattern += "{$}"
	}
	m.ServeMux.HandleFunc(pattern, handler)
}

// allowUnknownProperties makes the request bodies take properties they don't know and ignore them, as pydantic does
// (Huma refuses them with "additionalProperties": false). Dropping the keyword, not setting it to true, keeps
// "additionalProperties" out of the document's types. Called when every route is registered.
func allowUnknownProperties(r huma.Registry) {
	for _, schema := range r.Map() {
		if allowed, ok := schema.AdditionalProperties.(bool); ok && !allowed {
			schema.AdditionalProperties = nil
		}
	}
}

func newConfig() huma.Config {
	cfg := huma.DefaultConfig("ChoreSpec MVP", "0.1.0")
	// No "$schema" property in response bodies: the answers are plain JSON
	cfg.CreateHooks = nil
	cfg.Transformers = append(cfg.Transformers, emptyLists)
	// A failure nobody planned for is answered as Starlette did: plain text
	cfg.Formats["text/plain"] = apierr.TextFormat
	return cfg
}

// emptyLists is applied to every response body: a nil slice is sent as [], not null, so no route has to remember it.
// A field tagged nullable stays null when nil. The value is copied, never changed in place.
func emptyLists(_ huma.Context, _ string, v any) (any, error) {
	if v == nil {
		return v, nil
	}
	copied := reflect.New(reflect.TypeOf(v)).Elem()
	copied.Set(reflect.ValueOf(v))
	fillLists(copied, false)
	return copied.Interface(), nil
}

// fillLists walks v (settable) through structs, pointers, slices and maps. nullable: v is a field that may be null.
func fillLists(v reflect.Value, nullable bool) {
	switch v.Kind() {
	case reflect.Slice:
		if v.IsNil() {
			if !nullable && v.Type().Elem().Kind() != reflect.Uint8 {
				v.Set(reflect.MakeSlice(v.Type(), 0, 0))
			}
			return
		}
		// Elements are shared with the caller's slice: copy before changing them
		copied := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(copied, v)
		for i := range copied.Len() {
			fillLists(copied.Index(i), false)
		}
		v.Set(copied)
	case reflect.Pointer:
		if !v.IsNil() {
			copied := reflect.New(v.Type().Elem())
			copied.Elem().Set(v.Elem())
			fillLists(copied.Elem(), false)
			v.Set(copied)
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		copied := reflect.MakeMapWithSize(v.Type(), v.Len())
		for _, key := range v.MapKeys() {
			elem := reflect.New(v.Type().Elem()).Elem()
			elem.Set(v.MapIndex(key))
			fillLists(elem, false)
			copied.SetMapIndex(key, elem)
		}
		v.Set(copied)
	case reflect.Struct:
		for i := range v.NumField() {
			field := v.Type().Field(i)
			if field.IsExported() {
				fillLists(v.Field(i), field.Tag.Get("nullable") == "true")
			}
		}
	}
}
