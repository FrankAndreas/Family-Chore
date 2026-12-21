package api_test

// How the people of the hub become the app's rows: names, roles, hidden and returning people, what a row starts with.
// (Python tests these only through the login; they are the contract of hub_people.py.)

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-hub/go/hub"
	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/people"
)

// syncPeople has the app take over the hub's people now (the admin's people list asks the hub).
func syncPeople(t *testing.T, s *apitest.Server) {
	t.Helper()
	wantStatus(t, s.As(admin).Get("/users/admin"), 200)
}

func TestNamesSwappedInTheHubAreSwappedHere(t *testing.T) {
	s := apitest.New(t)
	s.Fake.Add("Ana", "CHILD")
	s.Fake.Add("Ben", "CHILD")
	syncPeople(t, s)
	ana, ben := row(t, s, "Ana"), row(t, s, "Ben")
	s.Fake.Edit("Ana", func(p *hub.Person) { p.Name = "Ben" })
	s.Fake.Edit("Ben", func(p *hub.Person) { p.Name = "Ana" })
	syncPeople(t, s)
	if got := row(t, s, "Ben"); got.ID != ana.ID {
		t.Fatalf("Ben is row %d, want %d", got.ID, ana.ID)
	}
	if got := row(t, s, "Ana"); got.ID != ben.ID {
		t.Fatalf("Ana is row %d, want %d", got.ID, ben.ID)
	}
}

func TestAPersonRemovedAndBackKeepsTheirPointsAndRole(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Lena", "Teenager")
	exec(t, s, "UPDATE users SET current_points = 30, lifetime_points = 80 WHERE nickname = 'Lena'")
	s.Fake.RemoveAccess("Lena")
	syncPeople(t, s)
	if lena := row(t, s, "Lena"); lena.IsActive || lena.CurrentPoints != 30 {
		t.Fatalf("hidden Lena = %+v", lena)
	}
	s.Fake.GiveAccess("Lena")
	syncPeople(t, s)
	if lena := row(t, s, "Lena"); !lena.IsActive || lena.CurrentPoints != 30 || lena.LifetimePoints != 80 || lena.RoleName != "Teenager" {
		t.Fatalf("returned Lena = %+v", lena)
	}
}

func TestAHiddenPersonsNameCanBeTakenBySomeoneNew(t *testing.T) {
	s := apitest.New(t)
	old := s.AddPerson("Lena", "Child")
	s.Fake.RemoveAccess("Lena")
	s.Fake.Add("Lena", "CHILD", fakehub.ID(50), fakehub.NoAccess())
	s.Fake.GiveAccess("Lena")
	syncPeople(t, s)
	if got := row(t, s, "Lena"); got.ID == old || got.HubID == nil || *got.HubID != 50 || !got.IsActive {
		t.Fatalf("new Lena = %+v (old row %d)", got, old)
	}
	if got := row(t, s, fmt.Sprintf("Lena (%d)", old)); got.ID != old || got.IsActive {
		t.Fatalf("old Lena = %+v", got)
	}
}

func TestANameThatDiffersOnlyInCaseStepsAside(t *testing.T) {
	s := apitest.New(t)
	old := s.AddPerson("lena", "Child")
	s.Fake.RemoveAccess("lena")
	s.Fake.Add("Lena", "CHILD", fakehub.ID(50))
	syncPeople(t, s)
	if got := row(t, s, "Lena"); got.ID == old || !got.IsActive {
		t.Fatalf("new Lena = %+v", got)
	}
	if got := row(t, s, fmt.Sprintf("lena (%d)", old)); got.ID != old || got.IsActive {
		t.Fatalf("old lena = %+v", got)
	}
}

func TestAChildIsNeverAdminHere(t *testing.T) {
	s := apitest.New(t)
	lena := s.AddPerson("Lena", "Child")
	exec(t, s, "UPDATE users SET role_id = ? WHERE id = ?", roleID(t, s, "Admin"), lena)
	syncPeople(t, s)
	if got := row(t, s, "Lena"); got.RoleName != "Child" {
		t.Fatalf("Lena's role = %s", got.RoleName)
	}
}

func TestAParentBecomesAdminAndKeepsTheirRowWhenDemoted(t *testing.T) {
	s := apitest.New(t)
	mia := s.AddPerson("Mia", "Admin")
	if got := row(t, s, "Mia"); got.RoleName != "Admin" {
		t.Fatalf("Mia's role = %s", got.RoleName)
	}
	s.Fake.SetRole("Mia", "CHILD")
	syncPeople(t, s)
	if got := row(t, s, "Mia"); got.ID != mia || got.RoleName != "Child" {
		t.Fatalf("demoted Mia = %+v", got)
	}
}

func TestANewPersonsRowStartsAsPythonsDoes(t *testing.T) {
	s := apitest.New(t)
	s.Fake.Add("Lena", "CHILD", fakehub.Language("fr"), fakehub.Color(""))
	syncPeople(t, s)
	var typeOf = func(column string) string {
		var typ string
		if err := s.DB.Conn.QueryRow("SELECT typeof(" + column + ") FROM users WHERE nickname = 'Lena'").Scan(&typ); err != nil {
			t.Fatal(err)
		}
		return typ
	}
	for column, want := range map[string]string{
		"notifications_enabled": "integer", "is_active": "integer", "current_streak": "integer",
		"current_points": "integer", "lifetime_points": "integer", "hub_id": "integer", "theme": "text",
		"email": "null", "last_task_date": "null", "current_goal_reward_id": "null", "color": "null",
		"preferred_language": "null", // a language the app doesn't know is no language
	} {
		if got := typeOf(column); got != want {
			t.Errorf("typeof(%s) = %s, want %s", column, got, want)
		}
	}
	var enabled, active, streak int
	if err := s.DB.Conn.QueryRow("SELECT CAST(notifications_enabled AS INTEGER), CAST(is_active AS INTEGER), current_streak FROM users WHERE nickname = 'Lena'").
		Scan(&enabled, &active, &streak); err != nil || enabled != 1 || active != 1 || streak != 0 {
		t.Fatalf("defaults = %d %d %d, %v", enabled, active, streak, err)
	}
	// The new child starts as Child, with the multiplier of the seeded role
	if got := row(t, s, "Lena"); got.RoleName != "Child" {
		t.Fatalf("role = %s", got.RoleName)
	}
}

func TestAHubThatListsNoPeopleChangesNothing(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Lena", "Child")
	s.Client.Transport = func(path string, h map[string]string) (int, []byte, error) {
		if strings.HasSuffix(path, "/people") {
			return 200, []byte("[]"), nil
		}
		return s.Fake.Transport(path, h)
	}
	syncPeople(t, s)
	if got := row(t, s, "Lena"); !got.IsActive {
		t.Fatal("Lena was hidden by an empty list")
	}
}

func TestAHubThatDoesntAnswerIsAskedAgainOnlyAfterAPause(t *testing.T) {
	// Requests go on with the people kept here instead of each waiting for a hub that is down
	s := apitest.New(t)
	wantStatus(t, s.As(admin).Get("/users/me"), 200)
	asked := 0
	s.Client.Transport = func(path string, h map[string]string) (int, []byte, error) {
		if strings.HasSuffix(path, "/people") {
			asked++
			return 0, nil, fmt.Errorf("%w: down", hub.ErrUnavailable)
		}
		return s.Fake.Transport(path, h)
	}
	now := time.Unix(1000, 0)
	s.Auth.People.Now = func() time.Time { return now }
	s.Auth.People.Forget()
	me := func() *apitest.Response { return s.As(admin).Get("/users/me") }
	wantError(t, me(), 503, "hub_unavailable")
	wantStatus(t, me(), 200)
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
	now = now.Add((people.BackoffSeconds + 1) * time.Second)
	wantError(t, me(), 503, "hub_unavailable")
	if asked != 2 {
		t.Fatalf("asked %d times", asked)
	}
}

func TestPeopleAreRefreshedOnceAMinute(t *testing.T) {
	s := apitest.New(t)
	calls := 0
	countPeople(s, &calls, nil)
	now := time.Unix(1000, 0)
	s.Auth.People.Now = func() time.Time { return now }
	for range 3 {
		wantStatus(t, s.As(admin).Get("/users/me"), 200)
	}
	if calls != 1 {
		t.Fatalf("the people were fetched %d times", calls)
	}
	now = now.Add(people.RefreshSeconds*time.Second + time.Second)
	wantStatus(t, s.As(admin).Get("/users/me"), 200)
	if calls != 2 {
		t.Fatalf("the people were fetched %d times after a minute", calls)
	}
}

func TestSomeoneJustRemovedKeepsNoOldRights(t *testing.T) {
	// The kept login still says they may use the app, and their role changed: the refresh that settles it hides them,
	// and the request is "no access" (the row still has its old role, which must not count any more)
	s := apitest.New(t)
	s.AddPerson("Mia", "Admin")
	wantStatus(t, s.As("Mia").Get("/users/me"), 200)
	s.Fake.Edit("Mia", func(p *hub.Person) { p.Role = "CHILD" })
	s.Client.Forget(nil)
	inner := s.Fake.Transport
	s.Client.Transport = func(path string, h map[string]string) (int, []byte, error) {
		status, body, err := inner(path, h)
		if strings.HasSuffix(path, "/people") && err == nil {
			// The people list no longer has Mia
			var kept []string
			for _, item := range splitJSONList(string(body)) {
				if !strings.Contains(item, `"name":"Mia"`) {
					kept = append(kept, item)
				}
			}
			body = []byte("[" + strings.Join(kept, ",") + "]")
		}
		return status, body, err
	}
	s.Auth.People.Forget()
	wantError(t, s.As("Mia").Do("POST", "/roles/", map[string]any{"name": "X", "multiplier_value": 1.0}), 403, "no_access")
	if got := row(t, s, "Mia"); got.IsActive {
		t.Fatal("Mia is still active")
	}
}

// splitJSONList splits a JSON list of flat objects into its objects' texts.
func splitJSONList(list string) []string {
	list = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(list), "["), "]")
	var items []string
	depth, start := 0, 0
	for i, r := range list {
		switch r {
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			depth--
			if depth == 0 {
				items = append(items, list[start:i+1])
			}
		}
	}
	return items
}

func TestADemotedParentHasNoAdminRightsWhileTheRefreshIsBusy(t *testing.T) {
	// Another request's refresh is running (so this one is skipped) while the hub already says CHILD: the row says
	// Admin, the hub says child, and the lower of the two counts for the request
	s := apitest.New(t)
	s.AddPerson("Mia", "Admin")
	wantStatus(t, s.As("Mia").Get("/users/me"), 200)
	s.Fake.SetRole("Mia", "CHILD")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s.Client.Transport = func(path string, h map[string]string) (int, []byte, error) {
		if strings.HasSuffix(path, "/people") {
			once.Do(func() { close(entered); <-release })
		}
		return s.Fake.Transport(path, h)
	}
	other := make(chan error)
	go func() {
		_, err := s.Auth.People.Refresh(context.Background(), hub.Login{Token: fakehub.Token(admin)}, true)
		other <- err
	}()
	<-entered
	defer func() { close(release); <-other }()
	wantError(t, s.As("Mia").Do("POST", "/roles/", map[string]any{"name": "X", "multiplier_value": 1.0}), 403,
		"Not enough permissions")
}
