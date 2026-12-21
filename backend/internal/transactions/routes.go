package transactions

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/family-chore/backend-go/internal/apierr"
	"github.com/frankandreas/family-chore/backend-go/internal/auth"
	"github.com/frankandreas/family-chore/backend-go/internal/db"
	"github.com/frankandreas/family-chore/backend-go/internal/db/q"
)

// Deps is what the routes need.
type Deps struct {
	DB   *db.DB
	Auth *auth.Auth
}

// Transaction is a row of the history as it is answered (Python's schemas.Transaction).
type Transaction struct {
	UserID              int64   `json:"user_id"`
	Type                string  `json:"type"`
	BasePointsValue     int64   `json:"base_points_value"`
	MultiplierUsed      float64 `json:"multiplier_used"`
	AwardedPoints       int64   `json:"awarded_points"`
	Description         *string `json:"description" nullable:"true"`
	ReferenceInstanceID *int64  `json:"reference_instance_id" nullable:"true"`
	Timestamp           string  `json:"timestamp" format:"date-time"`
	ID                  int64   `json:"id"`
}

// Of is the row as it is answered.
func Of(t q.Transaction) Transaction {
	out := Transaction{
		UserID: t.UserID, Type: t.Type, BasePointsValue: t.BasePointsValue, MultiplierUsed: t.MultiplierUsed,
		AwardedPoints: t.AwardedPoints, Timestamp: t.Timestamp.ISO(), ID: t.ID,
	}
	if t.Description.Valid {
		out.Description = &t.Description.String
	}
	if t.ReferenceInstanceID.Valid {
		out.ReferenceInstanceID = &t.ReferenceInstanceID.Int64
	}
	return out
}

// pydantic's datetime: a date, or a date and a time with a "T", a space or an underscore between, an optional fraction
// and an optional zone. SQLAlchemy stores the fields as they are: a zone is dropped, not converted.
var datetimeRE = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})(?:[Tt _](\d{2}):(\d{2})(?::(\d{2})(?:[.,](\d+))?)?(?:[Zz]|[+-]\d{2}(?::?\d{2})?)?)?$`)

// ParseDateTime reads a query value as pydantic reads a datetime: as the stored layout holds it.
func ParseDateTime(s string) (time.Time, bool) {
	if m := datetimeRE.FindStringSubmatch(s); m != nil {
		n := func(i int) int {
			v, _ := strconv.Atoi(m[i])
			return v
		}
		var micro int
		if m[7] != "" {
			frac := m[7]
			if len(frac) > 6 {
				frac = frac[:6]
			}
			for len(frac) < 6 {
				frac += "0"
			}
			micro, _ = strconv.Atoi(frac)
		}
		t := time.Date(n(1), time.Month(n(2)), n(3), n(4), n(5), n(6), micro*1000, time.UTC)
		// time.Date rolls an impossible value over (Feb 30, hour 25); the same fields back means it was real
		if t.Year() != n(1) || int(t.Month()) != n(2) || t.Day() != n(3) || t.Hour() != n(4) || t.Minute() != n(5) ||
			t.Second() != n(6) || n(4) > 23 || n(5) > 59 || n(6) > 59 || n(2) == 0 || n(3) == 0 {
			return time.Time{}, false
		}
		return t, true
	}
	// A number is seconds since 1970 (milliseconds past 2e10), as pydantic reads it
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		if v > 20_000_000_000 || v < -20_000_000_000 {
			return time.UnixMilli(v).UTC(), true
		}
		return time.Unix(v, 0).UTC(), true
	}
	return time.Time{}, false
}

type HistoryParams struct {
	Skip      int64  `query:"skip" default:"0"`
	Limit     int64  `query:"limit" default:"100"`
	Type      string `query:"txn_type" enum:"EARN,REDEEM,PENALTY"`
	Search    string `query:"search" maxLength:"200"`
	StartDate string `query:"start_date"`
	EndDate   string `query:"end_date"`
}

func (p HistoryParams) filter() (Filter, error) {
	f := Filter{Skip: p.Skip, Limit: p.Limit, Type: p.Type, Search: p.Search}
	for _, one := range []struct {
		raw, name string
		to        **time.Time
	}{{p.StartDate, "start_date", &f.Start}, {p.EndDate, "end_date", &f.End}} {
		if one.raw == "" {
			continue
		}
		t, ok := ParseDateTime(one.raw)
		if !ok {
			return f, apierr.Invalid("Input should be a valid datetime or date", "query", one.name)
		}
		*one.to = &t
	}
	return f, nil
}

func asList(rows []q.Transaction) []Transaction {
	out := make([]Transaction, 0, len(rows))
	for _, row := range rows {
		out = append(out, Of(row))
	}
	return out
}

// Register adds the routes.
func Register(api huma.API, d Deps) {
	tags := []string{"Transactions"}

	auth.LoggedIn(api, d.Auth, huma.Operation{
		OperationID: "read_user_transactions", Method: http.MethodGet, Path: "/users/{user_id}/transactions",
		Tags: tags, Summary: "Read User Transactions", Description: "Get history for a specific user.",
	}, func(ctx context.Context, in *struct {
		UserID int64 `path:"user_id"`
		HistoryParams
	}) (*struct{ Body []Transaction }, error) {
		if auth.User(ctx).ID != in.UserID && !auth.IsAdmin(ctx) {
			return nil, apierr.New(http.StatusForbidden, "Not authorized", nil)
		}
		f, err := in.filter()
		if err != nil {
			return nil, err
		}
		f.UserID = in.UserID
		rows, err := List(ctx, d.DB.Q, f)
		if err != nil {
			return nil, err
		}
		return &struct{ Body []Transaction }{asList(rows)}, nil
	})

	auth.AdminRoute(api, d.Auth, huma.Operation{
		OperationID: "read_all_transactions", Method: http.MethodGet, Path: "/transactions", Tags: tags,
		Summary: "Read All Transactions", Description: "Get global history (for Admin/Family Dashboard).",
	}, func(ctx context.Context, in *struct {
		HistoryParams
		UserID int64 `query:"user_id"`
	}) (*struct{ Body []Transaction }, error) {
		f, err := in.filter()
		if err != nil {
			return nil, err
		}
		f.UserID = in.UserID
		rows, err := List(ctx, d.DB.Q, f)
		if err != nil {
			return nil, err
		}
		return &struct{ Body []Transaction }{asList(rows)}, nil
	})
}
