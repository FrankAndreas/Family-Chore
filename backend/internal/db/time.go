package db

import "github.com/frankandreas/family-chore/backend-go/internal/db/stored"

// Time is a datetime column, and NullTime one that may be NULL.
type (
	Time     = stored.Time
	NullTime = stored.NullTime
)
