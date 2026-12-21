package tasks

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/frankandreas/family-chore/backend-go/internal/pytext"
)

// ValueError is a body that breaks a rule of the schema's model (pydantic's ValueError in a validator).
type ValueError struct{ Msg string }

func (e *ValueError) Error() string { return e.Msg }

func invalid(format string, args ...any) error { return &ValueError{Msg: fmt.Sprintf(format, args...)} }

var days = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

var dayList = strings.Join(days, ", ")

func isDay(s string) bool {
	for _, d := range days {
		if d == s {
			return true
		}
	}
	return false
}

func timeOK(s string) bool {
	h, m, ok := pytext.HourMinute(s)
	return ok && h >= 0 && h < 24 && m >= 0 && m < 60
}

func length(s string, min, max int) bool {
	n := utf8.RuneCountInString(s)
	return n >= min && n <= max
}

func inRange(n *int64, min, max int64) bool { return n == nil || (*n >= min && *n <= max) }

// TaskCreate is the body of a new task (Python's TaskCreate).
type TaskCreate struct {
	Name                      string `json:"name" minLength:"1" maxLength:"100" doc:"Task name"`
	Description               string `json:"description" minLength:"1" maxLength:"500" doc:"Task description"`
	BasePoints                int64  `json:"base_points" minimum:"1" maximum:"1000" doc:"Base points (1-1000)"`
	AssignedRoleID            *int64 `json:"assigned_role_id,omitempty" nullable:"true"`
	ScheduleType              string `json:"schedule_type,omitempty" default:"daily"`
	DefaultDueTime            string `json:"default_due_time" doc:"Time in HH:MM format for daily, day name for weekly, or any value for recurring"`
	RecurrenceMinDays         *int64 `json:"recurrence_min_days,omitempty" nullable:"true" minimum:"1" maximum:"365"`
	RecurrenceMaxDays         *int64 `json:"recurrence_max_days,omitempty" nullable:"true" minimum:"1" maximum:"365"`
	RequiresPhotoVerification bool   `json:"requires_photo_verification,omitempty"`
}

// Validate checks the fields and the model's rules, as pydantic does for TaskCreate.
func (c TaskCreate) Validate() error {
	if !length(c.Name, 1, 100) || !length(c.Description, 1, 500) || c.BasePoints < 1 || c.BasePoints > 1000 ||
		!inRange(c.RecurrenceMinDays, 1, 365) || !inRange(c.RecurrenceMaxDays, 1, 365) {
		return invalid("a field is out of range")
	}
	switch c.ScheduleType {
	case "daily":
		if !timeOK(c.DefaultDueTime) {
			return invalid("For daily tasks, default_due_time must be in HH:MM format (00:00-23:59)")
		}
	case "weekly":
		if !isDay(c.DefaultDueTime) {
			return invalid("For weekly tasks, default_due_time must be a day name: %s", dayList)
		}
	case "recurring":
		if c.RecurrenceMinDays == nil || c.RecurrenceMaxDays == nil {
			return invalid("For recurring tasks, both recurrence_min_days and recurrence_max_days must be specified")
		}
		if *c.RecurrenceMinDays > *c.RecurrenceMaxDays {
			return invalid("recurrence_min_days must be less than or equal to recurrence_max_days")
		}
	default:
		return invalid(`schedule_type must be "daily", "weekly", or "recurring"`)
	}
	return nil
}

// TaskUpdate is the body of a task's change: every key optional, and a key that is not sent leaves the field alone. For
// the three fields that may be empty an explicit null clears them.
type TaskUpdate struct {
	Name                      *string `json:"name,omitempty" minLength:"1" maxLength:"100"`
	Description               *string `json:"description,omitempty" minLength:"1" maxLength:"500"`
	BasePoints                *int64  `json:"base_points,omitempty" minimum:"1" maximum:"1000"`
	AssignedRoleID            *int64  `json:"assigned_role_id,omitempty" nullable:"true"`
	ScheduleType              *string `json:"schedule_type,omitempty"`
	DefaultDueTime            *string `json:"default_due_time,omitempty"`
	RecurrenceMinDays         *int64  `json:"recurrence_min_days,omitempty" nullable:"true" minimum:"1" maximum:"365"`
	RecurrenceMaxDays         *int64  `json:"recurrence_max_days,omitempty" nullable:"true" minimum:"1" maximum:"365"`
	RequiresPhotoVerification *bool   `json:"requires_photo_verification,omitempty"`

	// set holds the keys the body had (pydantic's exclude_unset); nil for a value built in code, where a field counts
	// as set when it isn't nil.
	set map[string]bool
}

// UnmarshalJSON notes which keys the body had.
func (u *TaskUpdate) UnmarshalJSON(body []byte) error {
	type plain TaskUpdate
	if err := json.Unmarshal(body, (*plain)(u)); err != nil {
		return err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(body, &keys); err != nil {
		return err
	}
	u.set = map[string]bool{}
	for k := range keys {
		u.set[k] = true
	}
	return nil
}

func (u TaskUpdate) has(key string, present bool) bool {
	if u.set != nil {
		return u.set[key]
	}
	return present
}

func val[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// Validate checks the fields and TaskUpdate's rule: when a schedule_type is sent, the time (and the days) must fit it.
func (u TaskUpdate) Validate() error {
	if (u.Name != nil && !length(*u.Name, 1, 100)) || (u.Description != nil && !length(*u.Description, 1, 500)) ||
		(u.BasePoints != nil && (*u.BasePoints < 1 || *u.BasePoints > 1000)) ||
		!inRange(u.RecurrenceMinDays, 1, 365) || !inRange(u.RecurrenceMaxDays, 1, 365) {
		return invalid("a field is out of range")
	}
	// Python: `if self.schedule_type:`, so an empty one checks nothing
	switch val(u.ScheduleType) {
	case "daily":
		if val(u.DefaultDueTime) == "" {
			return invalid("default_due_time (HH:MM) is required when setting schedule_type to daily")
		}
		if !timeOK(*u.DefaultDueTime) {
			return invalid("For daily tasks, default_due_time must be in HH:MM format")
		}
	case "weekly":
		if val(u.DefaultDueTime) == "" {
			return invalid("default_due_time is required when setting schedule_type to weekly: %s", dayList)
		}
		if !isDay(*u.DefaultDueTime) {
			return invalid("For weekly tasks, default_due_time must be a day name: %s", dayList)
		}
	case "recurring":
		// `if min and max`: a zero counts as missing
		if val(u.RecurrenceMinDays) != 0 && val(u.RecurrenceMaxDays) != 0 && *u.RecurrenceMinDays > *u.RecurrenceMaxDays {
			return invalid("recurrence_min_days must be <= recurrence_max_days")
		}
	}
	return nil
}

// ImportItem is one task of an import: like TaskCreate, but with the role's name, and it takes German schedule words.
type ImportItem struct {
	Name                      string  `json:"name" minLength:"1" maxLength:"100" doc:"Task name"`
	Description               string  `json:"description" minLength:"1" maxLength:"500" doc:"Task description"`
	BasePoints                int64   `json:"base_points" minimum:"1" maximum:"1000" doc:"Base points (1-1000)"`
	AssignedRole              *string `json:"assigned_role,omitempty" nullable:"true" doc:"Role name (e.g., 'Child', 'Teenager')"`
	ScheduleType              string  `json:"schedule_type,omitempty" default:"daily" doc:"Schedule type: daily, weekly, or recurring"`
	DefaultDueTime            string  `json:"default_due_time" doc:"Time in HH:MM format for daily, day name for weekly, or any value for recurring"`
	RecurrenceMinDays         *int64  `json:"recurrence_min_days,omitempty" nullable:"true" minimum:"1" maximum:"365"`
	RecurrenceMaxDays         *int64  `json:"recurrence_max_days,omitempty" nullable:"true" minimum:"1" maximum:"365"`
	RequiresPhotoVerification bool    `json:"requires_photo_verification,omitempty"`
}

// Validate checks the item and normalises it as Python's TaskImportItem does: "täglich" and "wöchentlich" become daily
// and weekly, and a weekly task given a time instead of a day becomes a recurring one every 7 days.
func (i *ImportItem) Validate() error {
	if !length(i.Name, 1, 100) || !length(i.Description, 1, 500) || i.BasePoints < 1 || i.BasePoints > 1000 ||
		!inRange(i.RecurrenceMinDays, 1, 365) || !inRange(i.RecurrenceMaxDays, 1, 365) {
		return invalid("a field is out of range")
	}
	switch strings.ToLower(i.ScheduleType) {
	case "täglich":
		i.ScheduleType = "daily"
	case "wöchentlich":
		i.ScheduleType = "weekly"
	}
	switch i.ScheduleType {
	case "daily":
		h, m, ok := pytext.HourMinute(i.DefaultDueTime)
		if !ok {
			return invalid("For daily tasks, default_due_time must be in HH:MM format")
		}
		if !(h >= 0 && h < 24 && m >= 0 && m < 60) {
			return invalid("Hour must be 0-23 and minute must be 0-59")
		}
	case "weekly":
		if isDay(i.DefaultDueTime) {
			return nil
		}
		// A time on a weekly task: a recurring task every 7 days; the time stays as it was
		if timeOK(i.DefaultDueTime) {
			seven := int64(7)
			i.ScheduleType, i.RecurrenceMinDays, i.RecurrenceMaxDays = "recurring", &seven, &seven
			return nil
		}
		return invalid("For weekly tasks, default_due_time must be a day name (e.g. Monday)")
	case "recurring":
		if i.RecurrenceMinDays == nil || i.RecurrenceMaxDays == nil {
			return invalid("For recurring tasks, both recurrence_min_days and recurrence_max_days required")
		}
		if *i.RecurrenceMinDays > *i.RecurrenceMaxDays {
			return invalid("recurrence_min_days must be <= recurrence_max_days")
		}
	default:
		return invalid(`schedule_type must be "daily", "weekly", or "recurring"`)
	}
	return nil
}

// NullKey is the first key the body sent as null although the field can't be empty (Python stored it, and failed on the
// column or on its own answer with a 500); "" when there is none. The kind is what the 422 names.
func (u TaskUpdate) NullKey() (key, kind string) {
	checks := []struct {
		key, kind string
		null      bool
	}{
		{"name", "string", u.Name == nil}, {"description", "string", u.Description == nil},
		{"base_points", "integer", u.BasePoints == nil}, {"schedule_type", "string", u.ScheduleType == nil},
		{"default_due_time", "string", u.DefaultDueTime == nil}, {"requires_photo_verification", "boolean", u.RequiresPhotoVerification == nil},
	}
	for _, c := range checks {
		if c.null && u.set[c.key] {
			return c.key, c.kind
		}
	}
	return "", ""
}
