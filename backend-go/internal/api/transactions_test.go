package api_test

// tests/unit/test_router_transactions.py, and what the history routes do that it doesn't say: who may read what, the
// filters, the order and the shape of a row.

import (
	"fmt"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func insertTransaction(s *apitest.Server, user int64, typ string, awarded int64, at time.Time, description any) int64 {
	s.T().Helper()
	s.Exec(`INSERT INTO transactions (user_id, type, base_points_value, multiplier_used, awarded_points, description, timestamp)
		VALUES (?, ?, 10, 1, ?, ?, ?)`, user, typ, awarded, description, at.UTC().Format("2006-01-02 15:04:05.000000"))
	return int64(s.Count("SELECT max(id) FROM transactions"))
}

func TestGetUserTransactionsApi(t *testing.T) {
	s := apitest.New(t)
	u := s.AddPerson("TxUserAPI", "Admin")
	insertTransaction(s, u, "EARN", 10, apitest.Today, nil)

	resp := s.As(admin).Get(fmt.Sprintf("/users/%d/transactions", u))
	wantStatus(t, resp, 200)
	if got := resp.List(); len(got) != 1 || got[0]["type"] != "EARN" {
		t.Fatalf("history = %s", resp.Body)
	}
	// Filter by type
	filtered := s.As(admin).Get(fmt.Sprintf("/users/%d/transactions?txn_type=REDEEM", u))
	if len(filtered.List()) != 0 {
		t.Fatalf("history = %s", filtered.Body)
	}
}

func TestGetAllTransactionsApi(t *testing.T) {
	s := apitest.New(t)
	resp := s.As(admin).Get("/transactions")
	wantStatus(t, resp, 200)
	if resp.List() == nil {
		t.Fatalf("answer = %s", resp.Body)
	}
	// Filter by user
	u := s.AddPerson("GlobalTxUser", "Admin")
	insertTransaction(s, u, "EARN", 5, apitest.Today, nil)
	if got := s.As(admin).Get(fmt.Sprintf("/transactions?user_id=%d", u)).List(); len(got) != 1 {
		t.Fatalf("history = %v", got)
	}
}

func TestATransactionIsAnsweredAsPythonDoes(t *testing.T) {
	s := apitest.New(t)
	u := s.AddPerson("Shape", "Admin")
	task := s.InsertTask(apitest.Task{Name: "T", BasePoints: 1, DefaultDueTime: "10:00"})
	instance := s.InsertInstance(task, u, apitest.Today, "PENDING")
	id1 := insertTransaction(s, u, "EARN", 10, time.Date(2026, 12, 19, 8, 30, 0, 123456000, time.UTC), "Dishes")
	s.Exec("UPDATE transactions SET reference_instance_id = ?, multiplier_used = 1.5 WHERE id = ?", instance, id1)
	id2 := insertTransaction(s, u, "PENALTY", -3, time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC), nil)

	got := s.As(admin).Get(fmt.Sprintf("/users/%d/transactions", u)).List()
	want := []map[string]any{
		{"user_id": float64(u), "type": "PENALTY", "base_points_value": 10.0, "multiplier_used": 1.0, "awarded_points": -3.0,
			"description": nil, "reference_instance_id": nil, "timestamp": "2026-12-19T09:00:00", "id": float64(id2)},
		{"user_id": float64(u), "type": "EARN", "base_points_value": 10.0, "multiplier_used": 1.5, "awarded_points": 10.0,
			"description": "Dishes", "reference_instance_id": float64(instance), "timestamp": "2026-12-19T08:30:00.123456", "id": float64(id1)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %v", got)
	}
}

func TestWhoMayReadTheHistory(t *testing.T) {
	s := apitest.New(t)
	kim, lea := s.AddPerson("Kim", "Child"), s.AddPerson("Lea", "Child")
	insertTransaction(s, lea, "EARN", 10, apitest.Today, nil)
	wantStatus(t, s.As("Kim").Get(fmt.Sprintf("/users/%d/transactions", kim)), 200)
	wantError(t, s.As("Kim").Get(fmt.Sprintf("/users/%d/transactions", lea)), 403, "Not authorized")
	wantStatus(t, s.As(admin).Get(fmt.Sprintf("/users/%d/transactions", lea)), 200)
	wantError(t, s.As("Kim").Get("/transactions"), 403, "Not enough permissions")
	wantStatus(t, s.Do("GET", fmt.Sprintf("/users/%d/transactions", kim), nil), 401)
	// An unknown person has no history, as in Python
	if got := s.As(admin).Get("/users/999/transactions").List(); len(got) != 0 {
		t.Fatalf("history = %v", got)
	}
}

func TestTheHistoryFilters(t *testing.T) {
	s := apitest.New(t)
	u := s.AddPerson("Filter", "Admin")
	day := func(d int) time.Time { return time.Date(2026, 12, d, 10, 0, 0, 0, time.UTC) }
	insertTransaction(s, u, "EARN", 10, day(10), "Clean Room")
	insertTransaction(s, u, "REDEEM", -5, day(15), "Ice Cream")
	insertTransaction(s, u, "PENALTY", -2, day(18), "Late")
	count := func(query string) int {
		t.Helper()
		r := s.As(admin).Get(fmt.Sprintf("/users/%d/transactions?%s", u, query))
		wantStatus(t, r, 200)
		return len(r.List())
	}
	for query, want := range map[string]int{
		"": 3, "txn_type=EARN": 1, "txn_type=PENALTY": 1, "search=ice": 1, "search=e": 3, "search=zzz": 0,
		"skip=1": 2, "limit=1": 1, "skip=2&limit=5": 1,
		"start_date=2026-12-15T10:00:00": 2, "start_date=2026-12-15": 2, "start_date=2026-12-15T10:00:01": 1,
		"end_date=2026-12-15T10:00:00": 2, "end_date=2026-12-15": 1, "end_date=" + url.QueryEscape("2026-12-15 10:00:00"): 2,
		"start_date=2026-12-11&end_date=2026-12-17": 1,
		// A zone is dropped, not converted (as SQLAlchemy stores the fields): 10:00 +05:00 is still 10:00
		"start_date=" + url.QueryEscape("2026-12-15T10:00:00+05:00"): 2,
		"start_date=2026-12-15T10:00:00Z":                            2,
		"start_date=1797328800":                                      2, // 2026-12-15 10:00:00 UTC as seconds since 1970
	} {
		if got := count(query); got != want {
			t.Errorf("%q: %d transactions, want %d", query, got, want)
		}
	}
	// Newest first; the global history takes the same filters and user_id 0 means everyone
	all := s.As(admin).Get("/transactions?txn_type=EARN&search=clean").List()
	if len(all) != 1 || all[0]["description"] != "Clean Room" {
		t.Fatalf("global = %v", all)
	}
	if got := s.As(admin).Get("/transactions?user_id=0").List(); len(got) != 3 {
		t.Fatalf("user_id=0: %v", got)
	}
}

func TestTheHistoryRefusesWhatPythonRefuses(t *testing.T) {
	s := apitest.New(t)
	u := s.AddPerson("Refuse", "Admin")
	path := fmt.Sprintf("/users/%d/transactions", u)
	for _, query := range []string{
		"txn_type=BONUS", "txn_type=earn", "search=" + string(make([]byte, 0)) + url.QueryEscape(fmt.Sprintf("%0201d", 0)),
		"start_date=yesterday", "end_date=2026-13-01", "start_date=2026-02-30", "skip=x", "limit=x",
	} {
		r := s.As(admin).Get(path + "?" + query)
		if r.Status != 422 {
			t.Errorf("%q: status = %d: %s", query, r.Status, r.Body)
		}
	}
	wantStatus(t, s.As(admin).Get("/users/abc/transactions"), 422)
	wantStatus(t, s.As(admin).Get("/transactions?user_id=abc"), 422)
}
