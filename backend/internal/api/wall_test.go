package api_test

import (
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/config"
)

// GET /wall: today's chores for the family hub's screen on the wall, by a key instead of a login (family-hub's spec
// 2027-01-01 wall today). Invented names.

const wallKey = "wall-test-key"

var theWall = apitest.Headers{"X-Wall-Key": wallKey}

func withWallKey(key string) apitest.Option {
	return apitest.WithSettings(config.Settings{Testing: "True", HubAppKey: "chores", WallKey: key})
}

func TestWallShowsTodaysChores(t *testing.T) {
	s := apitest.New(t, withWallKey(wallKey))
	if got := strings.TrimSpace(string(s.Do("GET", "/wall", nil, theWall).Body)); got != `{"date":"2026-12-19","people":[]}` {
		t.Errorf("without chores: %s", got)
	}
	max, lena, mama, gone := s.InsertUser("Max", "Child"), s.InsertUser("lena", "Child"), s.InsertUser("Mama", "Admin"), s.InsertUser("Anna", "Child")
	s.Exec("UPDATE users SET color = '#ff0000' WHERE id = ?", lena)
	s.Exec("UPDATE users SET is_active = 0 WHERE id = ?", gone)
	room, table, waste := s.InsertTask(apitest.Task{Name: "Zimmer"}), s.InsertTask(apitest.Task{Name: "Tisch decken"}), s.InsertTask(apitest.Task{Name: "Abfall"})
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC) }
	s.InsertInstance(room, lena, at(19, 23, 59), "PENDING")
	s.InsertInstance(table, lena, at(19, 8, 0), "PENDING") // late, but still to do today
	s.InsertInstance(waste, lena, at(19, 0, 0), "COMPLETED")
	s.InsertInstance(waste, max, at(19, 17, 0), "IN_REVIEW")
	s.InsertInstance(table, mama, at(19, 17, 0), "COMPLETED")
	s.InsertInstance(waste, gone, at(19, 17, 0), "PENDING")
	// Yesterday's and tomorrow's don't count
	s.InsertInstance(room, max, at(18, 23, 59), "PENDING")
	s.InsertInstance(room, max, at(20, 0, 0), "PENDING")
	r := s.Do("GET", "/wall", nil, theWall)
	want := `{"date":"2026-12-19","people":[{"name":"lena","color":"#ff0000","open":["Tisch decken","Zimmer"]},` +
		`{"name":"Mama","color":null,"open":[]},{"name":"Max","color":null,"open":[]}]}`
	if got := strings.TrimSpace(string(r.Body)); r.Status != 200 || got != want {
		t.Errorf("%d\ngot  %s\nwant %s", r.Status, got, want)
	}
}

func TestWallNeedsTheKeyAtHome(t *testing.T) {
	s := apitest.New(t, withWallKey(wallKey))
	for _, h := range []apitest.Headers{{}, {"X-Wall-Key": ""}, {"X-Wall-Key": "wall-test-kez"}, theWall.With(apitest.OutsideIP), apitest.Cookie(admin, true)} {
		wantError(t, s.Do("GET", "/wall", nil, h), 403, "wall_key")
	}
	// Without a key of its own the app gives nobody anything, an empty key included
	off := apitest.New(t)
	for _, h := range []apitest.Headers{{}, {"X-Wall-Key": ""}, theWall} {
		wantError(t, off.Do("GET", "/wall", nil, h), 404, "wall_off")
	}
}
