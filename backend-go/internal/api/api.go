// Package api builds the HTTP handler: the chore app's routes, served with Huma on net/http.
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/events"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
)

// Deps is what the handlers need. Its fields come with the parts that use them.
type Deps struct {
	DB       *db.DB
	Settings config.Settings
	// Hub is the family hub as the chore app sees it.
	Hub *hub.Client
	// Clock is the app's time (nil: the real one); tests fix it.
	Clock clock.Clock
	// Events broadcasts the live updates (nil: nobody listens).
	Events events.Broker
	// Push sends notifications (nil: push is off).
	Push push.Sender
}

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
	return cors(mux, deps.Settings.AllowedOrigins())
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
	mux := http.NewServeMux()
	s := &server{Deps: deps, api: humago.New(exactRoot{mux}, newConfig())}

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
	return s, mux
}

// exactRoot registers the route "/" as exactly "/": Go's mux takes "GET /" for every path that has no route.
type exactRoot struct{ *http.ServeMux }

func (m exactRoot) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	if len(pattern) > 2 && pattern[len(pattern)-2:] == " /" {
		pattern += "{$}"
	}
	m.ServeMux.HandleFunc(pattern, handler)
}

func newConfig() huma.Config {
	cfg := huma.DefaultConfig("ChoreSpec MVP", "0.1.0")
	// No "$schema" property in response bodies: the answers are plain JSON
	cfg.CreateHooks = nil
	cfg.Transformers = append(cfg.Transformers, emptyLists)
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
