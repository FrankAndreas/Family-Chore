// Package auth says who is logged in: the family hub's login (Python's dependencies.py).
//
// At home the browser sends the hub's cookie hub_session (set for local.<domain>, so every family app gets it); tests
// and scripts may send the same token as Authorization: Bearer. The hub says whose login it is and whether they may use
// the chores app; the app's people come from the hub too (package people). No PINs here.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/people"
)

const (
	CookieName = "hub_session"
	// CSRFHeader: with the cookie, a change must carry this header. Another site can make the browser send the cookie
	// (sibling apps share the site), but not a custom header without this app allowing it.
	CSRFHeader = "X-Requested-With"
	CSRFValue  = "chores"
	// TunnelHeader: Cloudflare sets it on everything through its tunnel.
	TunnelHeader = "Cf-Connecting-Ip"
	// CloudflareHeader: from outside, Cloudflare Access sends the login it checked (the person's e-mail code).
	CloudflareHeader = "Cf-Access-Jwt-Assertion"
	// AdminRoleName is the game role of a hub parent.
	AdminRoleName = "Admin"
	// RenewHeader: the hub login is in its last week; the page sends the browser once through the hub, which renews it
	// (api.ts).
	RenewHeader = "X-Hub-Renew"
)

var safeMethods = map[string]bool{http.MethodGet: true, http.MethodHead: true, http.MethodOptions: true}

// Current is the person behind a request: their row and game role, and whether they count as Admin for it.
type Current struct {
	User db.User
	Role q.Role
	// Admin: the row's role is Admin and the hub agrees that the person is a parent.
	Admin bool
}

type forcedKey struct {
	person int
	login  string // hub.Key of the login
}

type look struct{ theme, color string }

// Auth resolves the requests' logins. It owns the app's People and the memory of forced refreshes, so each test starts
// afresh.
type Auth struct {
	DB     *db.DB
	Hub    *hub.Client
	People *people.People
	Log    *slog.Logger

	mu sync.Mutex
	// The login theme and colour a people refresh was last forced for, per hub person and login: one person's logins on
	// several devices can carry different looks and mustn't take turns forcing (family-sized, so never pruned)
	forcedFor map[forcedKey]look
}

// New is the login of the app's database, asked through client, with its own People.
func New(conn *db.DB, client *hub.Client, log *slog.Logger) *Auth {
	return &Auth{DB: conn, Hub: client, People: people.New(conn, client, log), Log: log}
}

func (a *Auth) log() *slog.Logger {
	if a.Log != nil {
		return a.Log
	}
	return slog.Default()
}

// Forget drops the memory of forced refreshes (tests).
func (a *Auth) Forget() {
	a.mu.Lock()
	a.forcedFor = nil
	a.mu.Unlock()
}

// IsOutside says whether the request came through the Cloudflare tunnel.
func IsOutside(r *http.Request) bool {
	_, ok := r.Header[TunnelHeader]
	return ok
}

// RequestToken is the hub token of the request (empty: none), and whether it came as the cookie.
func RequestToken(r *http.Request) (string, bool) {
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if strings.EqualFold(scheme, "bearer") && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value), false
	}
	// Two cookies of one name: Starlette's parser keeps the last, so do we
	if cookies := r.CookiesNamed(CookieName); len(cookies) > 0 {
		if value := cookies[len(cookies)-1].Value; value != "" {
			return value, true
		}
	}
	return "", false
}

// RequestLogin is the request's login (nil: none), and whether a change needs the header. From outside (Cloudflare
// sets Cf-Connecting-Ip on everything through its tunnel) only Cloudflare Access's login counts: a hub login arriving
// that way can only be a stolen home cookie (family-hub README, "For apps"), and Cloudflare's own cookie comes with
// every request. At home the hub's token; a Cloudflare token there is passed on as one and is no login.
func RequestLogin(r *http.Request) (*hub.Login, bool) {
	if IsOutside(r) {
		ip := r.Header.Get(TunnelHeader)
		if assertion := r.Header.Get(CloudflareHeader); assertion != "" {
			return &hub.Login{Token: assertion, OutsideIP: &ip}, true
		}
		return nil, true
	}
	token, fromCookie := RequestToken(r)
	if token == "" {
		return nil, fromCookie
	}
	return &hub.Login{Token: token}, fromCookie
}

func notLoggedIn() error {
	return &apierr.Error{
		Status: http.StatusUnauthorized, Detail: "not_logged_in", Headers: http.Header{"Www-Authenticate": {"Bearer"}},
	}
}

func noAccess() error { return apierr.New(http.StatusForbidden, "no_access", nil) }

// Resolve is the person behind the request's login, and whether the hub login asks to be renewed. The errors are the
// API's answers: 401 not_logged_in (with WWW-Authenticate), 403 csrf, 403 no_access, 503 hub_unavailable; anything
// else is an error 500.
func (a *Auth) Resolve(r *http.Request) (Current, bool, error) {
	login, needsHeader := RequestLogin(r)
	if login == nil {
		return Current{}, false, notLoggedIn()
	}
	if needsHeader && !safeMethods[r.Method] && r.Header.Get(CSRFHeader) != CSRFValue {
		return Current{}, false, apierr.New(http.StatusForbidden, "csrf", nil)
	}
	cur, renew, err := a.resolve(r.Context(), *login, IsOutside(r))
	if errors.Is(err, hub.ErrUnavailable) {
		a.log().Warn("The family hub can't be reached", "error", err)
		return Current{}, false, apierr.New(http.StatusServiceUnavailable, "hub_unavailable", nil)
	}
	if err != nil {
		return Current{}, false, err
	}
	return cur, renew, nil
}

func (a *Auth) active(ctx context.Context, hubID int) (q.ActiveUserByHubIDRow, bool, error) {
	row, err := a.DB.Q.ActiveUserByHubID(ctx, sql.NullInt64{Int64: int64(hubID), Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return row, false, nil
	}
	return row, err == nil, err
}

func (a *Auth) forced(key forcedKey) (look, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l, ok := a.forcedFor[key]
	return l, ok
}

func (a *Auth) setForced(key forcedKey, l look) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.forcedFor == nil {
		a.forcedFor = map[forcedKey]look{}
	}
	a.forcedFor[key] = l
}

func (a *Auth) settled(key forcedKey) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.forcedFor, key)
}

func (a *Auth) resolve(ctx context.Context, login hub.Login, outside bool) (Current, bool, error) {
	session, err := a.Hub.Session(login)
	if err != nil {
		return Current{}, false, err
	}
	person := session.Person
	if person == nil {
		if outside {
			// Cloudflare let the address in, but the hub knows no one with it (not confirmed there)
			return Current{}, false, noAccess()
		}
		return Current{}, false, notLoggedIn()
	}
	if !session.Access {
		return Current{}, false, noAccess()
	}
	if _, err := a.People.Refresh(ctx, login, false); err != nil {
		return Current{}, false, err
	}
	row, found, err := a.active(ctx, person.ID)
	if err != nil {
		return Current{}, false, err
	}
	// reload is the row as the last refresh left it. Removed from the hub a moment ago, whatever the kept login says:
	// the row still has its old role, which must not count any more
	reload := func() error {
		row, found, err = a.active(ctx, person.ID)
		if err == nil && !found {
			err = noAccess()
		}
		return err
	}
	if !found {
		// Given access a moment ago: the people kept here are older than that
		if _, err := a.People.Refresh(ctx, login, true); err != nil {
			return Current{}, false, err
		}
		if row, found, err = a.active(ctx, person.ID); err != nil {
			return Current{}, false, err
		}
	}
	key := forcedKey{person.ID, hub.Key(login)}
	hubLook := look{person.Theme, person.Color}
	switch {
	case !found:
		// Another request of theirs was refreshing at the same moment: wait for it, then look again (app integration
		// review 2026-11-07)
		a.People.WaitForRunning(ctx, hub.TimeoutSeconds*time.Second)
		if row, found, err = a.active(ctx, person.ID); err != nil {
			return Current{}, false, err
		}
	case (row.Role.Name == AdminRoleName) != (person.Role == "PARENT"):
		// The hub's role is newer than the row's (refreshed once a minute)
		if _, err := a.People.Refresh(ctx, login, true); err != nil {
			return Current{}, false, err
		}
		if err := reload(); err != nil {
			return Current{}, false, err
		}
	case (look{row.User.Theme.String, row.User.Color.String}) != hubLook:
		// The look or colour picked in the hub a moment ago (light themes design 2026-11-29, person colours
		// 2026-11-29). The kept login can also be older than the people: during an outage the person kept here still
		// answers. Once per person and login look: when the login is the older one, another refresh can't settle it
		// (light themes minors)
		if was, ok := a.forced(key); !ok || was != hubLook {
			ran, err := a.People.Refresh(ctx, login, true)
			switch {
			case errors.Is(err, hub.ErrUnavailable):
				// An outage must not cause a hub call per request
				a.setForced(key, hubLook)
			case err != nil:
				return Current{}, false, err
			case ran:
				a.setForced(key, hubLook)
			default:
				// Another refresh was running and may have fetched the people from before the change: wait for it,
				// and leave this unmarked so the next request can force again
				a.People.WaitForRunning(ctx, hub.TimeoutSeconds*time.Second)
			}
			if err := reload(); err != nil {
				return Current{}, false, err
			}
		}
	default:
		// Row and login agree: what was forced for an older look must not stand in the way when it changes back
		a.settled(key)
	}
	if !found {
		return Current{}, false, noAccess()
	}
	cur := Current{User: row.User, Role: row.Role}
	// The row says Admin and the hub says parent: both must agree, so a refresh that couldn't settle a demotion (one was
	// running, or the hub listed no one for this login) never leaves more rights than the lower of the two
	cur.Admin = row.Role.Name == AdminRoleName && person.Role == "PARENT"
	return cur, session.Renew, nil
}

type (
	currentKey struct{}
	requestKey struct{}
)

// Middleware is the Huma operation middleware of the routes behind the login: it resolves the person (User, IsAdmin),
// sets X-Hub-Renew when the hub asks, or answers the error.
func (a *Auth) Middleware(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, _ := humago.Unwrap(ctx)
		cur, renew, err := a.Resolve(r)
		if err != nil {
			apierr.Write(api, ctx, err)
			return
		}
		if renew {
			ctx = &renewing{ctx}
		}
		next(huma.WithValue(ctx, currentKey{}, cur))
	}
}

// AdminOnly is Middleware that lets only an Admin through (403 "Not enough permissions").
func (a *Auth) AdminOnly(api huma.API) func(huma.Context, func(huma.Context)) {
	login := a.Middleware(api)
	return func(ctx huma.Context, next func(huma.Context)) {
		login(ctx, func(ctx huma.Context) {
			if !ctx.Context().Value(currentKey{}).(Current).Admin {
				apierr.Write(api, ctx, apierr.New(http.StatusForbidden, "Not enough permissions", nil))
				return
			}
			next(ctx)
		})
	}
}

// WithRequest is the API-wide middleware that gives every handler its HTTP request (Request).
func WithRequest(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	next(huma.WithValue(ctx, requestKey{}, r))
}

// Request is the HTTP request of a handler's context (every operation has it, see WithRequest).
func Request(ctx context.Context) *http.Request { return ctx.Value(requestKey{}).(*http.Request) }

// renewing adds X-Hub-Renew to an answer that went well: an error answer doesn't ask for the renewal (the next
// request will).
type renewing struct{ inner }

// inner names the embedded context otherwise than Context, which huma.Context has as a method
type inner = huma.Context

func (c *renewing) SetStatus(code int) {
	if code < http.StatusBadRequest {
		c.inner.SetHeader(RenewHeader, "1")
	}
	c.inner.SetStatus(code)
}

// Unwrap lets humago.Unwrap reach the request.
func (c *renewing) Unwrap() huma.Context { return c.inner }

// Who is the person behind the request.
func Who(ctx context.Context) Current { return ctx.Value(currentKey{}).(Current) }

// User is the row of the person behind the request.
func User(ctx context.Context) *db.User {
	u := Who(ctx).User
	return &u
}

// IsAdmin says whether the person behind the request is an Admin.
func IsAdmin(ctx context.Context) bool { return Who(ctx).Admin }

// LoggedIn registers an operation behind the hub login (and the change header of a cookie login).
func LoggedIn[I, O any](api huma.API, a *Auth, op huma.Operation, handler func(context.Context, *I) (*O, error)) {
	op.Middlewares = append(op.Middlewares, a.Middleware(api))
	huma.Register(api, op, handler)
}

// AdminRoute registers an operation only an Admin may call.
func AdminRoute[I, O any](api huma.API, a *Auth, op huma.Operation, handler func(context.Context, *I) (*O, error)) {
	op.Middlewares = append(op.Middlewares, a.AdminOnly(api))
	huma.Register(api, op, handler)
}
