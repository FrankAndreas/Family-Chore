package push

import (
	"context"
	"log/slog"

	"github.com/frankandreas/family-chore/backend-go/internal/background"
)

// Message is one push for one person.
type Message struct {
	User        int64
	Title, Body string
}

// Later sends the messages beside the request, one after the other, after the answer and never inside a transaction:
// a slow push service must not hold the answer. The stop waits for them (background.Wait). A nil or disabled sender
// sends nothing. A failure is logged.
func Later(ctx context.Context, s Sender, messages ...Message) {
	if s == nil || !s.Enabled() || len(messages) == 0 {
		return
	}
	// The client may hang up; the push goes out all the same
	ctx = context.WithoutCancel(ctx)
	background.Go(func() {
		for _, m := range messages {
			if err := s.SendToUser(ctx, m.User, m.Title, m.Body); err != nil {
				slog.Error("Failed to send push", "user", m.User, "error", err)
			}
		}
	})
}
