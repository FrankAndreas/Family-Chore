// Package wall gives the family hub today's chores for its screen on the wall (family-hub's spec 2027-01-01 wall today).
// Nobody is logged in there: the hub shows it is the hub by WALL_KEY, at home only.
package wall

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/clock"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
)

// Deps is what the route needs.
type Deps struct {
	DB    *db.DB
	Clock clock.Clock
	// Key is WALL_KEY; empty: the route gives nobody anything.
	Key string
}

// WallChores are the chores of a day.
type WallChores struct {
	Date   string       `json:"date"`
	People []WallPerson `json:"people"`
}

// WallPerson is somebody who has chores that day, and the names of those still to do (none: all done, or waiting for a
// parent's look).
type WallPerson struct {
	Name  string   `json:"name"`
	Color *string  `json:"color" nullable:"true"`
	Open  []string `json:"open"`
}

// Register adds the route.
func Register(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "read_wall", Method: http.MethodGet, Path: "/wall", Tags: []string{"Wall"}, Summary: "Read Wall",
		Description: "Today's chores for the family hub's screen on the wall; protected by a shared key, not a login.",
	}, func(ctx context.Context, in *struct {
		Key string `header:"X-Wall-Key"`
	}) (*struct{ Body WallChores }, error) {
		if d.Key == "" {
			return nil, apierr.New(http.StatusNotFound, "wall_off", nil)
		}
		if auth.IsOutside(auth.Request(ctx)) || !same(in.Key, d.Key) {
			slog.Warn("/wall: a wrong or missing key, or a request from outside")
			return nil, apierr.New(http.StatusForbidden, "wall_key", nil)
		}
		start := schedule.StartOfDay(d.Clock.Now())
		rows, err := d.DB.Q.ListDayForWall(ctx, q.ListDayForWallParams{
			DueTime: start, DueTime_2: stored.Time{Time: start.AddDate(0, 0, 1)},
		})
		if err != nil {
			return nil, err
		}
		out := WallChores{Date: stored.DayOf(start.Time).String(), People: []WallPerson{}}
		var last int64
		for _, row := range rows {
			// By person: the rows of one follow each other
			if len(out.People) == 0 || row.UserID != last {
				last = row.UserID
				person := WallPerson{Name: row.Nickname, Open: []string{}}
				if row.Color.Valid {
					person.Color = &row.Color.String
				}
				out.People = append(out.People, person)
			}
			if person := &out.People[len(out.People)-1]; row.Status == "PENDING" {
				person.Open = append(person.Open, row.Task)
			}
		}
		return &struct{ Body WallChores }{out}, nil
	})
}

// same compares in a time that tells nothing of the key.
func same(given, key string) bool {
	a, b := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(key))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}
