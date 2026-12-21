package clock_test

import (
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/clock"
)

func TestTheRealClockTellsTheFamilysTime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	if got := (clock.Real{Loc: berlin}).Now().Location(); got != berlin {
		t.Fatalf("location = %v, want Europe/Berlin", got)
	}
}
