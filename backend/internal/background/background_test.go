package background

import (
	"testing"
	"time"
)

func TestWaitWaitsForWhatRuns(t *testing.T) {
	release := make(chan struct{})
	finished := make(chan struct{})
	Go(func() { <-release; close(finished) })
	if Wait(20 * time.Millisecond) {
		t.Fatal("Wait returned while a job runs")
	}
	close(release)
	if !Wait(5 * time.Second) {
		t.Fatal("Wait timed out after the job was released")
	}
	select {
	case <-finished:
	default:
		t.Fatal("Wait returned before the job ended")
	}
}

func TestWaitWithNothingRunningReturnsAtOnce(t *testing.T) {
	if !Wait(time.Second) {
		t.Fatal("Wait = false with nothing running")
	}
}
