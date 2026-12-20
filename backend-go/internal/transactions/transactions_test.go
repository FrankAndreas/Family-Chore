package transactions_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/transactions"
)

// Ports of tests/unit/test_transaction_service.py, test_crud_transactions.py and the history part of
// test_transactions.py (its Penalty tests are ported on the route, in internal/api/penalize_test.go).

func ptr[T any](v T) *T { return &v }

var jan1 = time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)

func do(t *testing.T, s *apitest.Server, fn func(tx *db.Queries) error) {
	t.Helper()
	if err := s.DB.Tx(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, s *apitest.Server, id int64) q.Transaction {
	t.Helper()
	txn, err := s.DB.Q.GetTransaction(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return txn
}

// testUser is the fixture: "TxTestUser", 100 points, 500 lifetime (role 1).
func testUser(s *apitest.Server) int64 {
	s.T().Helper()
	id := s.InsertUser("TxTestUser", "Admin")
	s.Exec("UPDATE users SET current_points = 100, lifetime_points = 500 WHERE id = ?", id)
	return id
}

// testTaskInstance is the fixture: a task and its instance for reference_instance_id tests.
func testTaskInstance(s *apitest.Server, user int64) int64 {
	task := s.InsertTask(apitest.Task{Name: "TxTask", Description: "test", DefaultDueTime: "12:00", BasePoints: 50, ScheduleType: "one_off"})
	return s.InsertInstance(task, user, jan1, "PENDING")
}

func count(s *apitest.Server, user int64) int {
	return s.Count("SELECT count(*) FROM transactions WHERE user_id = ?", user)
}

// record_earn

func TestRecordEarnCreatesEarnTransaction(t *testing.T) {
	s := apitest.New(t)
	user := testUser(s)
	instance := testTaskInstance(s, user)
	var id int64
	do(t, s, func(tx *db.Queries) (err error) {
		id, err = transactions.RecordEarn(t.Context(), tx, user, 50, 1.5, 80, "Completed task: TxTask (+5 Daily Bonus)", &instance, jan1)
		return err
	})
	txn := get(t, s, id)
	if txn.ID == 0 || txn.Type != "EARN" || txn.UserID != user || txn.BasePointsValue != 50 || txn.MultiplierUsed != 1.5 ||
		txn.AwardedPoints != 80 || txn.Description.String != "Completed task: TxTask (+5 Daily Bonus)" ||
		txn.ReferenceInstanceID.Int64 != instance || !txn.Timestamp.Equal(jan1) {
		t.Fatalf("transaction = %+v", txn)
	}
}

func TestEarnWithoutInstanceReference(t *testing.T) {
	s := apitest.New(t)
	user := testUser(s)
	var id int64
	do(t, s, func(tx *db.Queries) (err error) {
		id, err = transactions.RecordEarn(t.Context(), tx, user, 10, 1.0, 10, "Bonus points", nil, jan1)
		return err
	})
	if txn := get(t, s, id); txn.ReferenceInstanceID.Valid || txn.Type != "EARN" {
		t.Fatalf("transaction = %+v", txn)
	}
}

func TestDoesNotAutoCommit(t *testing.T) {
	// The function writes inside the caller's transaction: when the caller rolls back, nothing stays
	s := apitest.New(t)
	user := testUser(s)
	err := s.DB.Tx(t.Context(), func(tx *db.Queries) error {
		if _, err := transactions.RecordEarn(t.Context(), tx, user, 10, 1.0, 10, "test", nil, jan1); err != nil {
			return err
		}
		return errors.New("roll back")
	})
	if err == nil {
		t.Fatal("no error")
	}
	if n := s.Count("SELECT count(*) FROM transactions WHERE description = 'test'"); n != 0 {
		t.Fatalf("%d transactions stayed", n)
	}
}

// record_redeem

func TestRecordRedeemCreatesRedeemTransaction(t *testing.T) {
	s := apitest.New(t)
	user := testUser(s)
	var id int64
	do(t, s, func(tx *db.Queries) (err error) {
		id, err = transactions.RecordRedeem(t.Context(), tx, user, 75, "Redeemed reward: Ice Cream", jan1)
		return err
	})
	txn := get(t, s, id)
	if txn.Type != "REDEEM" || txn.BasePointsValue != 75 || txn.MultiplierUsed != 1.0 ||
		txn.AwardedPoints != -75 /* Negative for spend */ || txn.Description.String != "Redeemed reward: Ice Cream" {
		t.Fatalf("transaction = %+v", txn)
	}
}

func TestRedeemSplitWithDescription(t *testing.T) {
	s := apitest.New(t)
	user := testUser(s)
	var id int64
	do(t, s, func(tx *db.Queries) (err error) {
		id, err = transactions.RecordRedeem(t.Context(), tx, user, 30, "Redeemed reward: Movie Night (Split)", jan1)
		return err
	})
	txn := get(t, s, id)
	if txn.AwardedPoints != -30 || !strings.Contains(txn.Description.String, "(Split)") {
		t.Fatalf("transaction = %+v", txn)
	}
}

// record_penalty

func TestRecordPenaltyCreatesPenaltyTransaction(t *testing.T) {
	s := apitest.New(t)
	user := testUser(s)
	var id int64
	do(t, s, func(tx *db.Queries) (err error) {
		id, err = transactions.RecordPenalty(t.Context(), tx, user, 20, "Misbehaved at dinner", jan1)
		return err
	})
	txn := get(t, s, id)
	if txn.Type != "PENALTY" || txn.BasePointsValue != 20 || txn.MultiplierUsed != 1.0 || txn.AwardedPoints != -20 ||
		txn.Description.String != "Misbehaved at dinner" || txn.ReferenceInstanceID.Valid {
		t.Fatalf("transaction = %+v", txn)
	}
}

// detach_instance_references

func TestNullsOutReferences(t *testing.T) {
	s := apitest.New(t)
	user := testUser(s)
	instance := testTaskInstance(s, user)
	var id, n int64
	do(t, s, func(tx *db.Queries) (err error) {
		id, err = transactions.RecordEarn(t.Context(), tx, user, 10, 1.0, 10, "ref test", &instance, jan1)
		return err
	})
	if got := get(t, s, id).ReferenceInstanceID.Int64; got != instance {
		t.Fatalf("reference = %d", got)
	}
	do(t, s, func(tx *db.Queries) (err error) {
		n, err = transactions.DetachInstanceReferences(t.Context(), tx, []int64{instance})
		return err
	})
	if get(t, s, id).ReferenceInstanceID.Valid || n != 1 {
		t.Fatalf("reference = %+v, count = %d", get(t, s, id).ReferenceInstanceID, n)
	}
}

func TestEmptyListReturnsZero(t *testing.T) {
	s := apitest.New(t)
	var n int64 = -1
	do(t, s, func(tx *db.Queries) (err error) {
		n, err = transactions.DetachInstanceReferences(t.Context(), tx, nil)
		return err
	})
	if n != 0 {
		t.Fatalf("count = %d", n)
	}
}

func TestNoMatchingIdsReturnsZero(t *testing.T) {
	s := apitest.New(t)
	var n int64 = -1
	do(t, s, func(tx *db.Queries) (err error) {
		n, err = transactions.DetachInstanceReferences(t.Context(), tx, []int64{99999})
		return err
	})
	if n != 0 {
		t.Fatalf("count = %d", n)
	}
}

// delete_user_transactions

func TestDeletesAllUserTransactions(t *testing.T) {
	s := apitest.New(t)
	user := testUser(s)
	do(t, s, func(tx *db.Queries) error {
		if _, err := transactions.RecordEarn(t.Context(), tx, user, 10, 1.0, 10, "t1", nil, jan1); err != nil {
			return err
		}
		_, err := transactions.RecordPenalty(t.Context(), tx, user, 5, "t2", jan1)
		return err
	})
	if got := count(s, user); got != 2 {
		t.Fatalf("remaining = %d", got)
	}
	var n int64
	do(t, s, func(tx *db.Queries) (err error) {
		n, err = transactions.DeleteUserTransactions(t.Context(), tx, user)
		return err
	})
	if got := count(s, user); got != 0 || n != 2 {
		t.Fatalf("remaining = %d, count = %d", got, n)
	}
}

func TestDoesNotAffectOtherUsers(t *testing.T) {
	s := apitest.New(t)
	a, b := s.InsertUser("UserA", "Admin"), s.InsertUser("UserB", "Admin")
	do(t, s, func(tx *db.Queries) error {
		for i, u := range []int64{a, b} {
			if _, err := transactions.RecordEarn(t.Context(), tx, u, 10, 1.0, 10, string(rune('a'+i)), nil, jan1); err != nil {
				return err
			}
		}
		return nil
	})
	do(t, s, func(tx *db.Queries) error {
		_, err := transactions.DeleteUserTransactions(t.Context(), tx, a)
		return err
	})
	if count(s, a) != 0 || count(s, b) != 1 {
		t.Fatalf("a = %d, b = %d", count(s, a), count(s, b))
	}
}

// test_crud_transactions.py

func insertTx(s *apitest.Server, user int64, typ string, base, awarded int64, at time.Time, description *string) {
	s.T().Helper()
	d := sql.NullString{}
	if description != nil {
		d = sql.NullString{String: *description, Valid: true}
	}
	s.Exec(`INSERT INTO transactions (user_id, type, base_points_value, multiplier_used, awarded_points, description, timestamp)
		VALUES (?, ?, ?, 1.0, ?, ?, ?)`, user, typ, base, awarded, d, at.Format("2006-01-02 15:04:05.000000"))
}

func list(t *testing.T, s *apitest.Server, f transactions.Filter) []q.Transaction {
	t.Helper()
	if f.Limit == 0 {
		f.Limit = 100
	}
	rows, err := transactions.List(t.Context(), s.DB.Q, f)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestGetUserTransactions(t *testing.T) {
	s := apitest.New(t)
	user := s.InsertUser("TxCRUDUser", "Admin")
	now := apitest.Today
	insertTx(s, user, "EARN", 10, 10, now, nil)
	insertTx(s, user, "REDEEM", 0, -5, now, nil)

	// Get all
	if got := list(t, s, transactions.Filter{UserID: user}); len(got) != 2 {
		t.Fatalf("all = %d", len(got))
	}
	// Filter by type
	earn := list(t, s, transactions.Filter{UserID: user, Type: "EARN"})
	if len(earn) != 1 || earn[0].Type != "EARN" {
		t.Fatalf("earn = %+v", earn)
	}
	// Filter by date (future)
	future := now.AddDate(0, 0, 1)
	if got := list(t, s, transactions.Filter{UserID: user, Start: &future}); len(got) != 0 {
		t.Fatalf("future = %d", len(got))
	}
}

func TestGetAllTransactions(t *testing.T) {
	s := apitest.New(t)
	u1, u2 := s.InsertUser("U1", "Admin"), s.InsertUser("U2", "Admin")
	now := apitest.Today
	insertTx(s, u1, "EARN", 10, 10, now, nil)
	insertTx(s, u2, "EARN", 10, 10, now, nil)

	// Get all
	if got := list(t, s, transactions.Filter{}); len(got) < 2 {
		t.Fatalf("all = %d", len(got))
	}
	// Filter by user
	only := list(t, s, transactions.Filter{UserID: u1})
	if len(only) != 1 || only[0].UserID != u1 {
		t.Fatalf("u1 = %+v", only)
	}
	// Filter by search
	insertTx(s, u1, "EARN", 10, 10, now, ptr("UniqueTaskName"))
	found := list(t, s, transactions.Filter{Search: "Unique"})
	if len(found) != 1 || found[0].Description.String != "UniqueTaskName" {
		t.Fatalf("search = %+v", found)
	}
}

// test_transactions.py, TestTransactionHistory

func TestGetUserTransactionsReturnsCorrectHistory(t *testing.T) {
	s := apitest.New(t)
	user := s.InsertUser("HistoryUser", "Child")
	now := apitest.Today
	insertTx(s, user, "EARN", 10, 10, now.Add(-2*time.Hour), ptr("Task A"))
	insertTx(s, user, "REDEEM", 20, -5, now.Add(-1*time.Hour), ptr("Reward B"))

	got := list(t, s, transactions.Filter{UserID: user})
	// Should be ordered by timestamp desc
	if len(got) != 2 || got[0].Type != "REDEEM" || got[1].Type != "EARN" || got[0].ID < got[1].ID {
		t.Fatalf("history = %+v", got)
	}
}

func TestGetAllTransactionsReturnsGlobalHistory(t *testing.T) {
	s := apitest.New(t)
	u1, u2 := s.InsertUser("User1", "Child"), s.InsertUser("User2", "Child")
	now := apitest.Today
	insertTx(s, u1, "EARN", 10, 10, now.Add(-10*time.Minute), ptr("Task 1"))
	insertTx(s, u2, "EARN", 20, 20, now.Add(-5*time.Minute), ptr("Task 2"))

	users := map[int64]bool{}
	for _, row := range list(t, s, transactions.Filter{}) {
		users[row.UserID] = true
	}
	if !users[u1] || !users[u2] {
		t.Fatalf("users = %v", users)
	}
}

func TestPaginationWorks(t *testing.T) {
	s := apitest.New(t)
	user := s.InsertUser("PageUser", "Child")
	now := apitest.Today
	for i := range 15 {
		insertTx(s, user, "EARN", 10, 10, now.Add(-time.Duration(i)*time.Minute), ptr("Task "+string(rune('A'+i))))
	}
	page1 := list(t, s, transactions.Filter{UserID: user, Skip: 0, Limit: 10})
	page2 := list(t, s, transactions.Filter{UserID: user, Skip: 10, Limit: 10})
	if len(page1) != 10 || len(page2) != 5 {
		t.Fatalf("pages = %d, %d", len(page1), len(page2))
	}
}

func TestFilteringTransactions(t *testing.T) {
	s := apitest.New(t)
	user := s.InsertUser("FilterUser", "Child")
	now := apitest.Today
	insertTx(s, user, "EARN", 10, 10, now.AddDate(0, 0, -1), ptr("Clean Room"))
	insertTx(s, user, "REDEEM", 50, -50, now, ptr("Ice Cream"))

	// Filter by Type
	earn := list(t, s, transactions.Filter{UserID: user, Type: "EARN"})
	if len(earn) != 1 || earn[0].Description.String != "Clean Room" {
		t.Fatalf("earn = %+v", earn)
	}
	redeem := list(t, s, transactions.Filter{UserID: user, Type: "REDEEM"})
	if len(redeem) != 1 || redeem[0].Description.String != "Ice Cream" {
		t.Fatalf("redeem = %+v", redeem)
	}
	// Filter by Search
	if got := list(t, s, transactions.Filter{UserID: user, Search: "Ice"}); len(got) != 1 || got[0].Description.String != "Ice Cream" {
		t.Fatalf("search = %+v", got)
	}
	if got := list(t, s, transactions.Filter{UserID: user, Search: "Pizza"}); len(got) != 0 {
		t.Fatalf("search miss = %+v", got)
	}
	// Filter by User (Global)
	if got := list(t, s, transactions.Filter{UserID: user}); len(got) != 2 {
		t.Fatalf("global = %d", len(got))
	}
}

// What the filters do that the Python tests don't say.

func TestSearchIgnoresCaseAndDateBoundsAreInclusive(t *testing.T) {
	s := apitest.New(t)
	user := s.InsertUser("Bounds", "Child")
	at := apitest.Today
	insertTx(s, user, "EARN", 10, 10, at, ptr("Clean Room"))
	if got := list(t, s, transactions.Filter{UserID: user, Search: "clean ROOM"}); len(got) != 1 {
		t.Fatalf("case-insensitive search = %d", len(got))
	}
	if got := list(t, s, transactions.Filter{UserID: user, Start: &at, End: &at}); len(got) != 1 {
		t.Fatalf("both bounds on the timestamp = %d", len(got))
	}
	before := at.Add(-time.Microsecond)
	if got := list(t, s, transactions.Filter{UserID: user, End: &before}); len(got) != 0 {
		t.Fatalf("end before = %d", len(got))
	}
}
