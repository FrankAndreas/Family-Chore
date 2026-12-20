package stored

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"time"
)

// DateLayout is how a DATE column is stored (SQLAlchemy's Date on SQLite): "2026-12-19", nothing else.
const DateLayout = "2006-01-02"

// Date is a DATE column: scanned from the stored text, written as exactly "YYYY-MM-DD" (the driver would write a
// timestamp for a time.Time). It holds a day: the time of day is dropped.
type Date struct{ time.Time }

// NullDate is a nullable DATE column.
type NullDate = sql.Null[Date]

// DayOf is the date t has on its own clock: the family's date for a time from the app's clock.
func DayOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// DateOf is the UTC calendar day of t.
func DateOf(t time.Time) Date {
	y, m, d := t.UTC().Date()
	return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// Scan implements sql.Scanner. The driver may already have parsed a DATE column into a time.Time.
func (d *Date) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		*d = DateOf(time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, time.UTC))
	case string:
		return d.parse(v)
	case []byte:
		return d.parse(string(v))
	default:
		return fmt.Errorf("stored.Date: cannot scan %T", src)
	}
	return nil
}

func (d *Date) parse(s string) error {
	parsed, err := time.ParseInLocation(DateLayout, s, time.UTC)
	if err != nil {
		return fmt.Errorf("stored.Date: %w", err)
	}
	d.Time = parsed
	return nil
}

// Value implements driver.Valuer.
func (d Date) Value() (driver.Value, error) { return d.Time.Format(DateLayout), nil }

// String is the day as stored.
func (d Date) String() string { return d.Time.Format(DateLayout) }

// ISO is a datetime column's value as pydantic writes a naive datetime: "2026-12-19T12:00:00", with ".ffffff" when
// there are microseconds.
func (t Time) ISO() string {
	if t.Nanosecond() == 0 {
		return t.UTC().Format("2006-01-02T15:04:05")
	}
	return t.UTC().Format("2006-01-02T15:04:05.000000")
}
