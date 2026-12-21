// Package transactions is the owner of the points history (Python's services/transaction_service.py and the
// transaction part of crud.py): the factories that write EARN, REDEEM and PENALTY rows, the cleanup used when a task or
// a person is deleted, and the history routes.
//
// Like Python's, the functions here do not own the database transaction: the caller passes the one it is in.
package transactions

import (
	"context"
	"database/sql"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
	"github.com/frankandreas/family-chore/backend-go/internal/db/stored"
)

func text(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

// RecordEarn writes an EARN transaction (task completion, bonuses) and returns its id.
func RecordEarn(ctx context.Context, tx *db.Queries, userID, basePoints int64, multiplier float64, awardedPoints int64,
	description string, referenceInstanceID *int64, at time.Time) (int64, error) {
	ref := sql.NullInt64{}
	if referenceInstanceID != nil {
		ref = sql.NullInt64{Int64: *referenceInstanceID, Valid: true}
	}
	return tx.InsertTransaction(ctx, q.InsertTransactionParams{
		UserID: userID, Type: "EARN", BasePointsValue: basePoints, MultiplierUsed: multiplier,
		AwardedPoints: awardedPoints, Description: text(description), ReferenceInstanceID: ref,
		Timestamp: stored.Time{Time: at},
	})
}

// RecordRedeem writes a REDEEM transaction (a reward redemption): the awarded points are always negative, points spent.
func RecordRedeem(ctx context.Context, tx *db.Queries, userID, costPoints int64, description string, at time.Time) (int64, error) {
	return tx.InsertTransaction(ctx, q.InsertTransactionParams{
		UserID: userID, Type: "REDEEM", BasePointsValue: costPoints, MultiplierUsed: 1.0,
		AwardedPoints: -costPoints, Description: text(description), Timestamp: stored.Time{Time: at},
	})
}

// RecordPenalty writes a PENALTY transaction (an admin deduction): the awarded points are always negative.
func RecordPenalty(ctx context.Context, tx *db.Queries, userID, points int64, reason string, at time.Time) (int64, error) {
	return tx.InsertTransaction(ctx, q.InsertTransactionParams{
		UserID: userID, Type: "PENALTY", BasePointsValue: points, MultiplierUsed: 1.0,
		AwardedPoints: -points, Description: text(reason), Timestamp: stored.Time{Time: at},
	})
}

// DetachInstanceReferences clears the link of the transactions that point at the task instances, so deleting the
// instances leaves no dangling reference and the history stays. Returns the number of rows changed.
func DetachInstanceReferences(ctx context.Context, tx *db.Queries, instanceIDs []int64) (int64, error) {
	if len(instanceIDs) == 0 {
		return 0, nil
	}
	ids := make([]sql.NullInt64, len(instanceIDs))
	for i, id := range instanceIDs {
		ids[i] = sql.NullInt64{Int64: id, Valid: true}
	}
	return tx.DetachInstanceReferences(ctx, ids)
}

// DeleteUserTransactions deletes all of a person's transactions. Returns the number of rows deleted.
func DeleteUserTransactions(ctx context.Context, tx *db.Queries, userID int64) (int64, error) {
	return tx.DeleteUserTransactions(ctx, userID)
}

// Filter is what the history can be narrowed by; the zero value of a field means no filter (Python's `if x:`).
type Filter struct {
	// UserID is only for the global history; a person's own history always has one.
	UserID int64
	// Type is EARN, REDEEM or PENALTY.
	Type string
	// Search is a part of the description, either case.
	Search string
	// Start and End bound the timestamp, both inclusive.
	Start, End *time.Time
	Skip       int64
	Limit      int64
}

// List is the history, newest first (Python's get_user_transactions and get_all_transactions).
func List(ctx context.Context, tx *db.Queries, f Filter) ([]q.Transaction, error) {
	p := q.ListTransactionsParams{PageLimit: f.Limit, PageOffset: f.Skip}
	if f.UserID != 0 {
		p.UserID = f.UserID
	}
	if f.Type != "" {
		p.TxnType = f.Type
	}
	if f.Search != "" {
		p.Search = "%" + f.Search + "%"
	}
	if f.Start != nil {
		p.StartDate = stored.Time{Time: *f.Start}
	}
	if f.End != nil {
		p.EndDate = stored.Time{Time: *f.End}
	}
	return tx.ListTransactions(ctx, p)
}
