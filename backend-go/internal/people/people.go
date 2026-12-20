// Package people keeps the chore app's people in step with the family hub (Python's hub_people.py).
//
// Everyone the hub lets use the app gets a row here, linked by hub_id; the name and the language follow the hub. A hub
// parent is Admin here; a hub child keeps the game role a parent picked here (never Admin; a new child starts as
// Child). A row the hub no longer lists is hidden (is_active 0) with its points and history, until the person comes
// back or a parent deletes the data here. Rows from before the hub are linked by name the first time.
//
// The refresh state (when the last refresh finished, whether one is running) lives in a People value owned by the app
// (auth.Auth.People), not in package variables: each test gets its own.
package people

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/mattn/go-sqlite3"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/pytext"
)

const (
	// RefreshSeconds is how old the people may be before a request asks the hub again.
	RefreshSeconds = 60
	// BackoffSeconds: after the hub failed to answer, the next try waits this long (requests go on with the people
	// kept here).
	BackoffSeconds = 10
	// AdminRole is the game role of a hub parent, NewChildRole the one a new child starts with.
	AdminRole    = "Admin"
	NewChildRole = "Child"
)

// People refreshes the people from the hub: at most every RefreshSeconds unless forced, one refresh at a time.
type People struct {
	DB  *db.DB
	Hub *hub.Client
	Log *slog.Logger
	// Now is the clock of the refresh interval (nil: time.Now, which reads the monotonic clock).
	Now func() time.Time

	// mu guards the fields below. Who waits for a running refresh waits for its done channel, so a waiter can stop after
	// a timeout.
	mu      sync.Mutex
	last    time.Time // when the last refresh finished; zero: not yet
	running *refresh  // nil: none
	// fromHub: the rows whose address the last applied refresh took from the hub (the hub shares addresses with this app)
	fromHub map[int64]bool
}

// EmailFromHub is true when the person's address comes from the family hub as of the last applied refresh (false before
// any): then the app doesn't let it be changed here.
func (p *People) EmailFromHub(userID int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fromHub[userID]
}

// New is the people of the app's database, refreshed through client.
func New(conn *db.DB, client *hub.Client, log *slog.Logger) *People {
	return &People{DB: conn, Hub: client, Log: log}
}

func (p *People) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Forget makes the next chance refresh (tests, and the fake hub's changes).
func (p *People) Forget() {
	p.mu.Lock()
	p.last = time.Time{}
	p.mu.Unlock()
}

type refresh struct{ done chan struct{} }

// Refresh takes the app's people from the hub, at most every RefreshSeconds unless forced. Asked with the login of the
// person using the app; when the hub answers no one (that person has no access), nothing changes. One refresh at a
// time: other requests meanwhile go on with the people kept here instead of waiting for a slow hub. True: the hub was
// asked (hub.ErrUnavailable is still the error when it didn't answer); false: skipped, one was running or none due.
func (p *People) Refresh(ctx context.Context, login hub.Login, force bool) (bool, error) {
	p.mu.Lock()
	if p.running != nil || (!force && !p.last.IsZero() && p.now().Sub(p.last) < RefreshSeconds*time.Second) {
		p.mu.Unlock()
		return false, nil
	}
	mine := &refresh{done: make(chan struct{})}
	p.running = mine
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.running = nil
		close(mine.done)
		p.mu.Unlock()
	}()
	// The request that started it may hang up meanwhile: the refresh still ends (a half-aborted one helps no one)
	return true, p.fetchAndApply(context.WithoutCancel(ctx), login)
}

func (p *People) fetchAndApply(ctx context.Context, login hub.Login) error {
	people, err := p.Hub.FetchPeople(login)
	if err != nil {
		if errors.Is(err, hub.ErrUnavailable) {
			p.mu.Lock()
			p.last = p.now().Add(-(RefreshSeconds - BackoffSeconds) * time.Second)
			p.mu.Unlock()
		}
		return err
	}
	if len(people) == 0 {
		return nil
	}
	fromHub, err := p.apply(ctx, people)
	var sqliteErr sqlite3.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code == sqlite3.ErrConstraint {
		// Another process got there first: start from what it wrote
		fromHub, err = p.apply(ctx, people)
	}
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.fromHub = fromHub
	p.last = p.now()
	p.mu.Unlock()
	return nil
}

// WaitForRunning waits until a refresh another request is running has finished, at most d and not longer than ctx.
// Only for a person the app doesn't know yet: their first requests often come together, and the one that didn't
// refresh would answer "no access" a moment before the other one adds them. Everyone else goes on without waiting.
func (p *People) WaitForRunning(ctx context.Context, d time.Duration) {
	p.mu.Lock()
	running := p.running
	p.mu.Unlock()
	if running == nil {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-running.done:
	case <-ctx.Done():
	case <-timer.C:
	}
}

func nullable(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func language(l string) sql.NullString {
	if l == "de" || l == "en" {
		return sql.NullString{String: l, Valid: true}
	}
	return sql.NullString{}
}

// apply is Python's _apply, in one transaction (the hub was asked before, nothing slow runs inside). It answers whose
// address the hub gave (by row id), for the caller to keep once the transaction has committed.
func (p *People) apply(ctx context.Context, people []hub.Person) (map[int64]bool, error) {
	fromHub := map[int64]bool{}
	err := p.DB.Tx(ctx, func(tx *db.Queries) error {
		// A rerun after a lost race starts from nothing
		fromHub = map[int64]bool{}
		rows, err := tx.AllUsers(ctx)
		if err != nil {
			return err
		}
		roles, err := tx.ListAllRoles(ctx)
		if err != nil {
			return err
		}
		roleName := map[int64]string{}
		for _, role := range roles {
			roleName[role.ID] = role.Name
		}
		isAdmin := func(row q.User) bool { return roleName[row.RoleID] == AdminRole }
		isParent := func(person hub.Person) bool { return person.Role == "PARENT" }

		byHub := map[int64]q.User{}
		for _, row := range rows {
			if row.HubID.Valid {
				byHub[row.HubID.Int64] = row
			}
		}
		// Rows from before the hub are linked by name at the switch only (while no row has a hub id yet): a hub parent
		// to an Admin row, a hub child to any other. Later a new person with an old name would take over that row's
		// points
		atSwitch := len(byHub) == 0
		unlinked := map[string]q.User{}
		if atSwitch {
			for _, row := range rows {
				unlinked[pytext.Casefold(row.Nickname)] = row
			}
		}
		matched := map[int]q.User{}
		for _, person := range people {
			row, ok := byHub[int64(person.ID)]
			if !ok {
				key := pytext.Casefold(person.Name)
				if candidate, found := unlinked[key]; found && isAdmin(candidate) == isParent(person) {
					row, ok = candidate, true
					delete(unlinked, key)
				}
			}
			if ok {
				matched[person.ID] = row
			}
		}
		listed := map[int64]bool{}
		hubName := map[int64]string{}
		for _, person := range people {
			if row, ok := matched[person.ID]; ok {
				listed[row.ID] = true
				hubName[row.ID] = person.Name
			}
		}

		// Names are unique here too: before renaming, every row in the way steps aside (names may be swapped in the
		// hub, or a hidden person's name taken by someone new, who then keeps it)
		wanted := map[string]bool{}
		for _, name := range hubName {
			wanted[pytext.Casefold(name)] = true
		}
		for _, person := range people {
			if _, ok := matched[person.ID]; !ok {
				wanted[pytext.Casefold(person.Name)] = true
			}
		}
		for _, row := range rows {
			var aside string
			switch {
			case listed[row.ID] && row.Nickname != hubName[row.ID]:
				aside = fmt.Sprintf("~%d", row.ID)
			case !listed[row.ID] && wanted[pytext.Casefold(row.Nickname)]:
				aside = fmt.Sprintf("%s (%d)", row.Nickname, row.ID)
			default:
				continue
			}
			if err := tx.SetUserNickname(ctx, q.SetUserNicknameParams{Nickname: aside, ID: row.ID}); err != nil {
				return err
			}
		}

		// A role the app doesn't have yet is created (Child with its multiplier)
		roleID := func(name string) (int64, error) {
			role, err := tx.GetRoleByName(ctx, name)
			if errors.Is(err, sql.ErrNoRows) {
				multiplier := 1.0
				if name == NewChildRole {
					multiplier = 1.5
				}
				if err = tx.CreateRole(ctx, q.CreateRoleParams{Name: name, MultiplierValue: multiplier}); err != nil {
					return 0, err
				}
				role, err = tx.GetRoleByName(ctx, name)
			}
			return role.ID, err
		}
		adminID, err := roleID(AdminRole)
		if err != nil {
			return err
		}
		// What the hub says about a person decides the row's role: a parent is Admin, a child is never Admin (their game
		// role is a parent's choice here)
		pick := func(person hub.Person, current int64) (int64, error) {
			switch {
			case isParent(person):
				return adminID, nil
			case current == 0 || current == adminID:
				return roleID(NewChildRole)
			}
			return current, nil
		}

		// The updates in id order (the rows the hub no longer lists are hidden), then the new rows
		personOf := map[int64]hub.Person{}
		for _, person := range people {
			if row, ok := matched[person.ID]; ok {
				personOf[row.ID] = person
			}
		}
		for _, row := range rows {
			if !listed[row.ID] {
				if err := tx.HideUser(ctx, row.ID); err != nil {
					return err
				}
				continue
			}
			person := personOf[row.ID]
			role, err := pick(person, row.RoleID)
			if err != nil {
				return err
			}
			err = tx.SyncUserFromHub(ctx, q.SyncUserFromHubParams{
				HubID: sql.NullInt64{Int64: int64(person.ID), Valid: true}, Nickname: person.Name, RoleID: role,
				PreferredLanguage: language(person.Language), Theme: sql.NullString{String: person.Theme, Valid: true},
				Color: nullable(person.Color), ID: row.ID,
			})
			if err != nil {
				return err
			}
		}
		for _, person := range people {
			if _, ok := matched[person.ID]; ok {
				continue
			}
			role, err := pick(person, 0)
			if err != nil {
				return err
			}
			err = tx.InsertUserFromHub(ctx, q.InsertUserFromHubParams{
				HubID: sql.NullInt64{Int64: int64(person.ID), Valid: true}, Nickname: person.Name, RoleID: role,
				PreferredLanguage: language(person.Language), Theme: sql.NullString{String: person.Theme, Valid: true},
				Color: nullable(person.Color),
			})
			if err != nil {
				return err
			}
		}
		// The addresses the hub shares (stored as it sent them; none: NULL). Before any is set, every other row that has
		// an incoming address lets go of it (the hub is right: a typed address may be taken by its owner, addresses may
		// be swapped), as the column is unique. A person the hub doesn't share addresses of keeps theirs.
		for _, person := range people {
			if person.EmailShared && person.Email != "" {
				err := tx.ClearEmailHeldByOthers(ctx, q.ClearEmailHeldByOthersParams{
					Email: sql.NullString{String: person.Email, Valid: true}, HubID: sql.NullInt64{Int64: int64(person.ID), Valid: true},
				})
				if err != nil {
					return err
				}
			}
		}
		// An address the hub gave to two people stays with the first in the answer, the others get none (the column is
		// unique, and one bad answer must not cost every login)
		taken := map[string]bool{}
		for _, person := range people {
			if !person.EmailShared {
				continue
			}
			email := person.Email
			if taken[email] {
				email = ""
			}
			if email != "" {
				taken[email] = true
			}
			id, err := tx.SetUserEmailByHubID(ctx, q.SetUserEmailByHubIDParams{
				Email: nullable(email), HubID: sql.NullInt64{Int64: int64(person.ID), Valid: true},
			})
			if err != nil {
				return err
			}
			fromHub[id] = true
		}
		return nil
	})
	return fromHub, err
}
