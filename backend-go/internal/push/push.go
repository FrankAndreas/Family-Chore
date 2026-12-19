// Package push sends web push notifications. Task 6 fills it in; until then the API takes any Sender, or none (push
// off).
package push

import "context"

// Sender sends a push message to every device a person has subscribed.
type Sender interface {
	// Enabled tells whether push is on: the server has its VAPID keys and can read them. The Settings page shows it.
	Enabled() bool
	SendToUser(ctx context.Context, userID int64, title, body string) error
}
