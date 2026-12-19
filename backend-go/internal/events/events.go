// Package events is the live updates' side of the API (GET /events). Task 6 fills it in; until then the API takes any
// Broker, or none.
package events

// Broker sends a message to everyone who listens to the live stream. A broadcast never blocks on a listener that has
// gone away.
type Broker interface {
	Broadcast(message map[string]any)
}
