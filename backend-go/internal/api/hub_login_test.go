package api_test

// Logging in through the family hub, and the people the hub gives the chores app (spec 2026-10-30). Invented people.
// Ported from tests/unit/test_hub_login.py.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-hub/go/hub"
	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/schedule"
)

// hubWorld is the hub_client fixture: a client that logs in through the (fake) hub, with TestAdmin a row from before
// the hub (the conftest's admin_user).
func hubWorld(t *testing.T) *apitest.Server {
	t.Helper()
	s := apitest.New(t)
	exec(t, s, `INSERT INTO users (role_id, nickname, current_points, lifetime_points, current_streak,
		notifications_enabled, is_active) VALUES (?, ?, 0, 0, 0, 1, 1)`, roleID(t, s, "Admin"), admin)
	return s
}

func me(s *apitest.Server, name ...string) *apitest.Response {
	who := admin
	if len(name) > 0 {
		who = name[0]
	}
	return s.As(who).Get("/users/me")
}

func okJSON(t *testing.T, r *apitest.Response) map[string]any {
	t.Helper()
	wantStatus(t, r, 200)
	return r.JSON()
}

// Logging in

func TestNoLogin401(t *testing.T) {
	s := hubWorld(t)
	wantError(t, s.Do("GET", "/users/me", nil), 401, "not_logged_in")
}

func TestUnknownToken401(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, s.Do("GET", "/users/me", nil, apitest.Bearer("tok-nobody")), 401)
}

func TestMe(t *testing.T) {
	s := hubWorld(t)
	found := okJSON(t, me(s))
	if found["nickname"] != admin || found["role"].(map[string]any)["name"] != "Admin" {
		t.Fatalf("me = %v", found)
	}
}

func TestThemeFollowsTheHub(t *testing.T) {
	s := hubWorld(t)
	if got := okJSON(t, me(s))["theme"]; got != "aurora" {
		t.Fatalf("theme = %v", got)
	}
	// Passed on as the hub sends it: the page decides what it can show
	s.Fake.SetTheme(admin, "daely")
	if got := okJSON(t, me(s))["theme"]; got != "daely" {
		t.Fatalf("theme = %v", got)
	}
}

func TestCookieNeedsTheHeaderForChanges(t *testing.T) {
	s := hubWorld(t)
	body := map[string]any{"name": "Helper", "multiplier_value": 1.1}
	wantError(t, s.Do("POST", "/roles/", body, apitest.Cookie(admin, false)), 403, "csrf")
	wantStatus(t, s.Do("POST", "/roles/", body, apitest.Cookie(admin, true)), 200)
}

func TestNoAccess403(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Max", "PARENT", fakehub.NoAccess())
	wantError(t, me(s, "Max"), 403, "no_access")
}

func TestHubDown503(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Down(true)
	wantError(t, me(s), 503, "hub_unavailable")
}

func TestNoLoginThroughTheTunnel(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, s.Do("GET", "/users/me", nil, apitest.OutsideIP.With(bearer(admin))), 401)
}

func TestHubLoginUrl(t *testing.T) {
	s := hubWorld(t)
	t.Setenv("HUB_PUBLIC_URL", "https://home.local.example.ch")
	got := s.Do("GET", "/hub", nil).JSON()
	if got["login_url"] != "https://home.local.example.ch" || got["logout_url"] != "https://home.local.example.ch/logout" || len(got) != 2 {
		t.Fatalf("hub = %v", got)
	}
}

func TestRemovedEndpoints(t *testing.T) {
	s := hubWorld(t)
	headers := bearer(admin)
	adminID := int64(okJSON(t, me(s))["id"].(float64))
	notThere := func(r *apitest.Response) {
		t.Helper()
		if r.Status != 404 && r.Status != 405 {
			t.Fatalf("status = %d, want 404 or 405", r.Status)
		}
	}
	notThere(s.Do("POST", "/login/", map[string]any{"nickname": admin, "login_pin": "1234"}))
	notThere(s.Do("POST", "/users/", map[string]any{"nickname": "X", "login_pin": "1234", "role_id": 1}, headers))
	notThere(s.Do("PUT", fmt.Sprintf("/users/%d/password", adminID), map[string]any{"new_pin": "9999"}, headers))
	notThere(s.Do("PUT", fmt.Sprintf("/users/%d/language", adminID), map[string]any{"preferred_language": "en"}, headers))
}

// The people from the hub

func TestExistingAdminLinkedAtTheSwitch(t *testing.T) {
	s := hubWorld(t)
	before := row(t, s, admin)
	exec(t, s, "UPDATE users SET current_points = 42 WHERE id = ?", before.ID)
	me(s)
	linked := row(t, s, admin)
	person, _ := s.Fake.Person(admin)
	if linked.ID != before.ID || linked.HubID == nil || *linked.HubID != int64(person.ID) || linked.CurrentPoints != 42 {
		t.Fatalf("linked = %+v, hub person %+v", linked, person)
	}
}

func TestLinkingNeedsTheMatchingRole(t *testing.T) {
	s := hubWorld(t)
	exec(t, s, `INSERT INTO users (role_id, nickname, current_points, lifetime_points, current_streak, is_active)
		VALUES (?, 'Kid', 0, 0, 0, 1), (?, 'Ana', 0, 0, 0, 1)`, roleID(t, s, "Teenager"), roleID(t, s, "Child"))
	s.Fake.Add("Kid", "CHILD")
	// The hub calls Ana a parent: not the old child row
	s.Fake.Add("Ana", "PARENT")
	me(s)
	kid := row(t, s, "Kid")
	kidHub, _ := s.Fake.Person("Kid")
	if kid.HubID == nil || *kid.HubID != int64(kidHub.ID) || kid.RoleName != "Teenager" {
		t.Fatalf("kid = %+v", kid)
	}
	if n := count(t, s, "SELECT count(*) FROM users WHERE hub_id IS NULL"); n != 1 {
		t.Fatalf("%d rows without a hub id, want 1", n)
	}
	var active bool
	if err := s.DB.Conn.QueryRow("SELECT is_active FROM users WHERE hub_id IS NULL").Scan(&active); err != nil || active {
		t.Fatalf("old Ana is_active = %v, %v; want false", active, err)
	}
}

func TestOldRowsLinkedByNameOnlyAtTheSwitch(t *testing.T) {
	s := hubWorld(t)
	exec(t, s, `INSERT INTO users (role_id, nickname, current_points, lifetime_points, current_streak, is_active)
		VALUES (?, 'Beat', 0, 0, 0, 1)`, roleID(t, s, "Child"))
	me(s)
	s.Fake.Add("Beat", "CHILD")
	me(s, "Beat")
	if n := count(t, s, "SELECT count(*) FROM users WHERE nickname LIKE 'Beat%'"); n != 2 {
		t.Fatalf("%d rows like Beat, want 2", n)
	}
	if n := count(t, s, "SELECT count(*) FROM users WHERE nickname LIKE 'Beat%' AND hub_id IS NULL"); n != 1 {
		t.Fatalf("%d of them without a hub id, want 1", n)
	}
}

func TestRolesFollowTheHub(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Lena", "CHILD", fakehub.Language("en"))
	found := okJSON(t, me(s, "Lena"))
	if found["role"].(map[string]any)["name"] != "Child" || found["preferred_language"] != "en" {
		t.Fatalf("Lena = %v", found)
	}
	// A parent picks the game role of a child here
	exec(t, s, "UPDATE users SET role_id = ? WHERE nickname = 'Lena'", roleID(t, s, "Teenager"))
	s.Auth.People.Forget()
	roleOf := func() any { return okJSON(t, me(s, "Lena"))["role"].(map[string]any)["name"] }
	if got := roleOf(); got != "Teenager" {
		t.Fatalf("role = %v", got)
	}
	s.Fake.SetRole("Lena", "PARENT")
	if got := roleOf(); got != "Admin" {
		t.Fatalf("role = %v", got)
	}
	s.Fake.SetRole("Lena", "CHILD")
	if got := roleOf(); got != "Child" {
		t.Fatalf("role = %v", got)
	}
}

func TestOnlyChildrenGetAGameRoleHere(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Lena", "CHILD")
	s.Fake.Add("Mia", "PARENT")
	me(s, "Lena")
	me(s, "Mia")
	lena, mia := row(t, s, "Lena"), row(t, s, "Mia")
	put := func(id int64, body map[string]any) *apitest.Response {
		return s.Do("PUT", fmt.Sprintf("/users/%d", id), body, bearer(admin))
	}
	wantStatus(t, put(lena.ID, map[string]any{"role_id": roleID(t, s, "Teenager")}), 200)
	wantError(t, put(lena.ID, map[string]any{"role_id": roleID(t, s, "Admin")}), 400, "admin_from_hub")
	wantError(t, put(mia.ID, map[string]any{"role_id": roleID(t, s, "Child")}), 400, "role_from_hub")
	wantError(t, put(lena.ID, map[string]any{"nickname": "Lea"}), 400, "name_from_hub")
	wantStatus(t, put(lena.ID, map[string]any{"email": "lena@example.ch"}), 200)
}

// Removed in the hub: hidden with points and history, until a parent deletes them

func TestRemovedPersonHiddenAndDeleted(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Lena", "CHILD")
	lenaID := int64(okJSON(t, me(s, "Lena"))["id"].(float64))
	wantError(t, s.Do("DELETE", fmt.Sprintf("/users/%d", lenaID), nil, bearer(admin)), 409, "still_in_hub")
	s.Fake.RemoveAccess("Lena")
	for _, name := range nicknames(s.As(admin).Get("/users/").List()) {
		if name == "Lena" {
			t.Fatal("Lena is still in the people list")
		}
	}
	removed := nicknames(s.As(admin).Get("/users/removed").List())
	if len(removed) != 1 || removed[0] != "Lena" {
		t.Fatalf("removed = %v", removed)
	}
	wantStatus(t, s.Do("DELETE", fmt.Sprintf("/users/%d", lenaID), nil, bearer(admin)), 200)
}

func TestRemovedPersonGetsNoDailyTasks(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Lena", "CHILD")
	me(s, "Lena")
	s.Fake.RemoveAccess("Lena")
	s.As(admin).Get("/users/")
	s.InsertTask(apitest.Task{Name: "Tisch decken", Description: "Vor dem Essen", BasePoints: 10, ScheduleType: "daily", DefaultDueTime: "18:00"})
	if _, err := schedule.GenerateDaily(t.Context(), s.DB.Q, s.Clock.Now()); err != nil {
		t.Fatal(err)
	}
	lena := row(t, s, "Lena")
	if n := count(t, s, "SELECT count(*) FROM task_instances WHERE user_id = ?", lena.ID); n != 0 {
		t.Fatalf("Lena has %d instances", n)
	}
	if n := count(t, s, "SELECT count(*) FROM task_instances WHERE user_id = ?", row(t, s, admin).ID); n != 1 {
		t.Fatalf("the admin has %d instances", n)
	}
}

// From outside (through the Cloudflare tunnel) the Cloudflare Access login counts, passed on to the hub (2026-10-30)

func outside(name string, extra ...apitest.Headers) apitest.Headers {
	return apitest.Outside(name, extra...)
}

func TestCloudflareLoginFromOutside(t *testing.T) {
	s := hubWorld(t)
	found := s.Do("GET", "/users/me", nil, outside(admin))
	wantStatus(t, found, 200)
	if found.JSON()["nickname"] != admin {
		t.Fatalf("me = %s", found.Body)
	}
}

func TestAHubLoginCountsForNothingOutside(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, s.Do("GET", "/users/me", nil, apitest.OutsideIP.With(bearer(admin))), 401)
}

func TestChangesFromOutsideNeedTheHeader(t *testing.T) {
	s := hubWorld(t)
	body := map[string]any{"name": "Helper", "multiplier_value": 1.1}
	wantError(t, s.Do("POST", "/roles/", body, outside(admin)), 403, "csrf")
	wantStatus(t, s.Do("POST", "/roles/", body, outside(admin, apitest.CSRF)), 200)
}

func TestUnknownToTheHubFromOutside(t *testing.T) {
	s := hubWorld(t)
	wantError(t, s.Do("GET", "/users/me", nil, outside("Nobody")), 403, "no_access")
}

func TestLogoutFromOutsideIsCloudflares(t *testing.T) {
	s := hubWorld(t)
	t.Setenv("HUB_PUBLIC_URL", "https://home.local.example.ch")
	if got := s.Do("GET", "/hub", nil, apitest.OutsideIP).JSON()["logout_url"]; got != "/cdn-cgi/access/logout" {
		t.Fatalf("logout_url = %v", got)
	}
	if got := s.Do("GET", "/hub", nil).JSON()["logout_url"]; got != "https://home.local.example.ch/logout" {
		t.Fatalf("logout_url = %v", got)
	}
}

func TestOutsideWithoutCloudflaresLogin(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, s.Do("GET", "/users/me", nil, apitest.OutsideIP), 401)
}

func TestAHubCookieBesideCloudflaresLoginCountsForNothing(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Mia", "CHILD")
	cookie := apitest.Cookie("Mia", false)
	if got := s.Do("GET", "/users/me", nil, outside(admin, cookie)).JSON()["nickname"]; got != admin {
		t.Fatalf("nickname = %v", got)
	}
	if got := s.Do("GET", "/users/me", nil, outside(admin, bearer("Mia"))).JSON()["nickname"]; got != admin {
		t.Fatalf("nickname = %v", got)
	}
}

func TestTwoHubCookiesTheLastCounts(t *testing.T) {
	// Starlette's cookie parser keeps the last of two cookies of one name; Go's r.Cookie the first
	s := hubWorld(t)
	s.Fake.Add("Mia", "CHILD")
	cookies := "hub_session=" + fakehub.Token("Nobody") + "; hub_session=" + fakehub.Token("Mia")
	got := s.Do("GET", "/users/me", nil, apitest.Headers{"Cookie": cookies})
	if got.Status != 200 || got.JSON()["nickname"] != "Mia" {
		t.Fatalf("status %d, body %s", got.Status, got.Body)
	}
}

func TestACloudflareTokenAtHomeIsNoLogin(t *testing.T) {
	// Which login a request carries depends on where it came from, never on the token's text (security review
	// 2026-10-31): at home Cloudflare's token goes to the hub as a hub login, which it is not
	s := hubWorld(t)
	for _, text := range []string{fakehub.CloudflareToken(admin), "cf:" + fakehub.CloudflareToken(admin)} {
		wantStatus(t, s.Do("GET", "/users/me", nil, apitest.Bearer(text)), 401)
		wantStatus(t, s.Do("GET", "/users/me", nil, apitest.Headers{"Cookie": "hub_session=" + text}), 401)
	}
}

func TestThePeopleListFromOutsideAsksTheHubWithCloudflaresLogin(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Mia", "CHILD")
	var mu sync.Mutex
	var asked []map[string]string
	s.Client.Transport = func(path string, headers map[string]string) (int, []byte, error) {
		if strings.HasSuffix(path, "/people") {
			mu.Lock()
			asked = append(asked, headers)
			mu.Unlock()
		}
		return s.Fake.Transport(path, headers)
	}
	found := s.Do("GET", "/users/admin", nil, outside(admin, bearer("Mia")))
	wantStatus(t, found, 200)
	if !strings.Contains(strings.Join(nicknames(found.List()), ","), "Mia") {
		t.Fatalf("people = %s", found.Body)
	}
	if len(asked) == 0 {
		t.Fatal("the hub wasn't asked for the people")
	}
	for _, headers := range asked {
		if headers["Cf-Access-Jwt-Assertion"] != fakehub.CloudflareToken(admin) || headers["Cf-Connecting-Ip"] == "" {
			t.Fatalf("the people were asked with %v", headers)
		}
	}
}

func TestSomeoneUnknownOutsideGetsInOnceTheHubKnowsThem(t *testing.T) {
	// A "not logged in" from outside may be a hub without Cloudflare's keys or a just-confirmed address: not kept
	s := hubWorld(t)
	wantStatus(t, s.Do("GET", "/users/me", nil, outside("Mia")), 403)
	s.Fake.Add("Mia", "CHILD", fakehub.ID(99))
	wantStatus(t, s.Do("GET", "/users/me", nil, outside("Mia")), 200)
}

func TestChangesFromOutsideNeedTheHeaderForUploadsAndDeletesToo(t *testing.T) {
	s := hubWorld(t)
	upload := s.Do("POST", "/tasks/1/upload-photo", nil, outside(admin))
	wantError(t, upload, 403, "csrf")
	wantError(t, s.Do("DELETE", "/tasks/1", nil, outside(admin)), 403, "csrf")
}

func TestEventsAndUploadsNeedALoginFromOutside(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, s.Do("GET", "/uploads/x.jpg", nil, apitest.OutsideIP), 401)
	wantStatus(t, s.Do("GET", "/events", nil, apitest.OutsideIP), 401)
}

// App integration review 2026-11-07: someone who only opens this app never opens the hub, which renews a login. In its
// last week the hub says so, and the page sends the browser through the hub once (frontend api.ts)
func TestALoginInItsLastWeekIsRenewedThroughTheHub(t *testing.T) {
	s := hubWorld(t)
	if got := me(s).Header.Get("X-Hub-Renew"); got != "" {
		t.Fatalf("X-Hub-Renew = %q before the last week", got)
	}
	s.Fake.Renewing(admin)
	s.Client.Forget(nil)
	if got := me(s).Header.Get("X-Hub-Renew"); got != "1" {
		t.Fatalf("X-Hub-Renew = %q", got)
	}
	// A login from outside is Cloudflare's: nothing for the hub to renew
	if got := s.Do("GET", "/users/me", nil, outside(admin)).Header.Get("X-Hub-Renew"); got != "" {
		t.Fatalf("X-Hub-Renew = %q from outside", got)
	}
}

// An error answer doesn't ask for the renewal (the next request will)
func TestTheRenewHeaderGoesOnlyWithAnswersThatWentWell(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Renewing(admin)
	s.Client.Forget(nil)
	r := s.As(admin).Do("PUT", "/users/99999", map[string]any{"email": "a@example.ch"})
	wantStatus(t, r, 404)
	if got := r.Header.Get("X-Hub-Renew"); got != "" {
		t.Fatalf("X-Hub-Renew = %q on an error", got)
	}
}

// App integration review 2026-11-07 (as in the budget app): the first requests of someone given access come together;
// the one that finds another refreshing waits for it instead of answering "no access"
func TestANewPersonsRequestsAtTheSameMoment(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, me(s), 200)
	s.Fake.Add("Mia", "CHILD")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s.Client.Transport = func(path string, headers map[string]string) (int, []byte, error) {
		if strings.HasSuffix(path, "/people") {
			// The other request's refresh: it holds on until the moment is over
			once.Do(func() { close(entered); <-release })
		}
		return s.Fake.Transport(path, headers)
	}
	other := make(chan error)
	go func() {
		_, err := s.Auth.People.Refresh(context.Background(), hub.Login{Token: fakehub.Token("Mia")}, true)
		other <- err
	}()
	<-entered
	time.AfterFunc(200*time.Millisecond, func() { close(release) })
	r := me(s, "Mia")
	if err := <-other; err != nil {
		t.Fatal(err)
	}
	wantStatus(t, r, 200)
}

// The person's look (light themes design 2026-11-29)

func TestThemeChangeInTheHubIsSeenAtOnce(t *testing.T) {
	// A person picks another look in the hub and comes back: the login is asked anew, but the people kept here are
	// younger than their refresh interval. Their stored theme must not win
	s := hubWorld(t)
	if got := okJSON(t, me(s))["theme"]; got != "aurora" {
		t.Fatalf("theme = %v", got)
	}
	s.Fake.Edit(admin, func(p *hub.Person) { p.Theme = "pastel" })
	s.Client.Forget(nil)
	if got := okJSON(t, me(s))["theme"]; got != "pastel" {
		t.Fatalf("theme = %v", got)
	}
}

func TestALookThatDiffersDuringAnOutageKeepsThePersonIn(t *testing.T) {
	// The kept login (or its grace answer while the hub is down) can carry an older theme than the people kept here:
	// during an outage that must not turn into "hub can't be reached"
	s := hubWorld(t)
	wantStatus(t, me(s), 200)
	exec(t, s, "UPDATE users SET theme = 'pastel' WHERE nickname = ?", admin)
	s.Fake.Down(true)
	r := me(s)
	wantStatus(t, r, 200)
	if r.JSON()["theme"] != "pastel" {
		t.Fatalf("me = %s", r.Body)
	}
}

// countPeople counts the requests for the people list, other than those of the login "except" (nil: all).
func countPeople(s *apitest.Server, calls *int, only func(headers map[string]string) bool) {
	s.Client.Transport = func(path string, headers map[string]string) (int, []byte, error) {
		if strings.HasSuffix(path, "/people") && (only == nil || only(headers)) {
			*calls++
		}
		return s.Fake.Transport(path, headers)
	}
}

func TestALookTheKeptLoginLagsBehindIsRefreshedOnce(t *testing.T) {
	// The people kept here already have the new theme, the login the client keeps (up to a minute, or its grace answer
	// during an outage) still the old one: one forced refresh can't settle that, so it isn't repeated on every request
	s := hubWorld(t)
	if got := okJSON(t, me(s))["theme"]; got != "aurora" {
		t.Fatalf("theme = %v", got)
	}
	s.Fake.Edit(admin, func(p *hub.Person) { p.Theme = "pastel" })
	exec(t, s, "UPDATE users SET theme = 'pastel' WHERE nickname = ?", admin)
	calls := 0
	countPeople(s, &calls, nil)
	for range 3 {
		wantStatus(t, me(s), 200)
	}
	if calls > 1 {
		t.Fatalf("the people were fetched %d times", calls)
	}
}

func TestALookSetBackIsSeenAtOnce(t *testing.T) {
	// A parent changes a colour A to B in the hub: the kept login still says A, one forced refresh is made. Later the
	// person sets A again themselves: login A, stored B. What was forced for the old look must not stand in the way
	s := hubWorld(t)
	wantStatus(t, me(s), 200)
	s.Fake.Edit(admin, func(p *hub.Person) { p.Color = "#22c55e" })
	exec(t, s, "UPDATE users SET color = '#22c55e' WHERE nickname = ?", admin)
	if got := okJSON(t, me(s))["color"]; got != "#22c55e" { // the kept login says A, stored B: forced once
		t.Fatalf("color = %v", got)
	}
	s.Client.Forget(nil)
	if got := okJSON(t, me(s))["color"]; got != "#22c55e" { // the login has caught up: nothing to force any more
		t.Fatalf("color = %v", got)
	}
	s.Fake.Edit(admin, func(p *hub.Person) { p.Color = "" })
	s.Client.Forget(nil)
	if got := okJSON(t, me(s))["color"]; got != nil {
		t.Fatalf("color = %v", got)
	}
}

func TestASkippedForcedRefreshIsTriedAgain(t *testing.T) {
	// Another request's refresh was running (it may have fetched the people from before the change): a forced refresh
	// that did nothing must not count as made. (Here another refresh really runs, with the people from before the
	// change.)
	s := hubWorld(t)
	if got := okJSON(t, me(s))["theme"]; got != "aurora" {
		t.Fatalf("theme = %v", got)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	asked := 0 // people requests other than the other refresh's
	s.Client.Transport = func(path string, h map[string]string) (int, []byte, error) {
		status, body, err := s.Fake.Transport(path, h)
		if strings.HasSuffix(path, "/people") {
			first := false
			once.Do(func() { first = true })
			if first {
				// The other refresh: fetched now, before the change, and slow to finish
				close(entered)
				<-release
			} else {
				asked++
			}
		}
		return status, body, err
	}
	other := make(chan error)
	go func() {
		_, err := s.Auth.People.Refresh(context.Background(), hub.Login{Token: fakehub.Token(admin)}, true)
		other <- err
	}()
	<-entered
	s.Fake.Edit(admin, func(p *hub.Person) { p.Theme = "pastel" })
	s.Client.Forget(nil)
	time.AfterFunc(200*time.Millisecond, func() { close(release) })
	if got := okJSON(t, me(s))["theme"]; got != "aurora" {
		t.Fatalf("theme = %v", got)
	}
	if err := <-other; err != nil {
		t.Fatal(err)
	}
	if asked != 0 {
		t.Fatalf("the forced refresh wasn't skipped (%d people requests)", asked)
	}
	if got := okJSON(t, me(s))["theme"]; got != "pastel" {
		t.Fatalf("theme = %v", got)
	}
}

func TestTwoLoginsOfOnePersonDontTakeTurns(t *testing.T) {
	// Phone and tablet: the phone's login says the look the people kept here have, the tablet's kept login an older
	// one. The phone's requests must not make the tablet's force a hub call again each time, not even with the hub down
	s := hubWorld(t)
	if got := okJSON(t, me(s))["theme"]; got != "aurora" {
		t.Fatalf("theme = %v", got)
	}
	s.Fake.Edit(admin, func(p *hub.Person) { p.Theme = "pastel" })
	exec(t, s, "UPDATE users SET theme = 'pastel' WHERE nickname = ?", admin)
	s.Client.Forget(nil)
	// The tablet's login is the admin's, and its session still carries the old look
	calls := 0
	s.Client.Transport = func(path string, h map[string]string) (int, []byte, error) {
		tablet := h["Authorization"] == "Bearer tablet-tok"
		if tablet {
			h = bearer(admin)
			if strings.HasSuffix(path, "/people") {
				calls++
			}
		}
		status, body, err := s.Fake.Transport(path, h)
		if tablet && err == nil && strings.HasPrefix(path, "/api/session") {
			var answer map[string]any
			if err := json.Unmarshal(body, &answer); err != nil {
				return 0, nil, err
			}
			answer["person"].(map[string]any)["theme"] = "aurora"
			body, err = json.Marshal(answer)
			return status, body, err
		}
		return status, body, err
	}
	phone, tablet := bearer(admin), apitest.Bearer("tablet-tok")
	get := func(h apitest.Headers) *apitest.Response { return s.Do("GET", "/users/me", nil, h) }
	for range 6 {
		wantStatus(t, get(phone), 200)
		wantStatus(t, get(tablet), 200)
	}
	if calls > 1 {
		t.Fatalf("the tablet's login fetched the people %d times", calls)
	}
	s.Auth.Forget()
	calls = 0
	s.Fake.Down(true)
	for range 6 {
		wantStatus(t, get(phone), 200)
		wantStatus(t, get(tablet), 200)
	}
	if calls > 1 {
		t.Fatalf("the tablet's login asked for the people %d times with the hub down", calls)
	}
}

// The person's colour (person colours design 2026-11-29)

func TestColourFollowsTheHub(t *testing.T) {
	s := hubWorld(t)
	s.Fake.Add("Mia", "CHILD", fakehub.Color("#f97316"))
	s.Client.Forget(nil)
	s.Auth.People.Forget()
	if got := okJSON(t, me(s, "Mia"))["color"]; got != "#f97316" {
		t.Fatalf("color = %v", got)
	}
	listed := map[string]any{}
	for _, u := range s.As(admin).Get("/users/").List() {
		listed[u["nickname"].(string)] = u["color"]
	}
	if listed["Mia"] != "#f97316" {
		t.Fatalf("listed = %v", listed)
	}
}

func TestColourChangeInTheHubIsSeenAtOnce(t *testing.T) {
	// As the theme: the people kept here are younger than their refresh interval, the stored colour must not win
	s := hubWorld(t)
	if got := okJSON(t, me(s))["color"]; got != nil {
		t.Fatalf("color = %v", got)
	}
	s.Fake.Edit(admin, func(p *hub.Person) { p.Color = "#22c55e" })
	s.Client.Forget(nil)
	if got := okJSON(t, me(s))["color"]; got != "#22c55e" {
		t.Fatalf("color = %v", got)
	}
}

func TestAColourThatDiffersDuringAnOutageKeepsThePersonIn(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, me(s), 200)
	exec(t, s, "UPDATE users SET color = '#22c55e' WHERE nickname = ?", admin)
	s.Fake.Down(true)
	r := me(s)
	wantStatus(t, r, 200)
	if r.JSON()["color"] != "#22c55e" {
		t.Fatalf("me = %s", r.Body)
	}
}

func TestAColourTheKeptLoginLagsBehindIsRefreshedOnce(t *testing.T) {
	s := hubWorld(t)
	wantStatus(t, me(s), 200)
	s.Fake.Edit(admin, func(p *hub.Person) { p.Color = "#22c55e" })
	exec(t, s, "UPDATE users SET color = '#22c55e' WHERE nickname = ?", admin)
	calls := 0
	countPeople(s, &calls, nil)
	for range 3 {
		wantStatus(t, me(s), 200)
	}
	if calls > 1 {
		t.Fatalf("the people were fetched %d times", calls)
	}
}

func TestTheMigrationLeavesTheColourEmpty(t *testing.T) {
	t.Skip("tests Python's Alembic migration to b2c3d4e5f6a7 and on; Go doesn't migrate (the schema is checked by " +
		"db.TestSchemaMatchesPython). A row with a NULL colour reads as null: TestColourChangeInTheHubIsSeenAtOnce")
}
