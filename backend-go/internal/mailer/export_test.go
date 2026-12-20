package mailer

import (
	"net/http"
	"time"
)

// SetTransport replaces the way to Resend, and Timeout is how long one mail may take.
func (m *Mailer) SetTransport(transport http.RoundTripper) { m.client.Transport = transport }

func (m *Mailer) Timeout() time.Duration { return m.client.Timeout }

// Resend is the real delivery (the field Deliver is what tests replace).
func (m *Mailer) Resend(mail Mail) error { return m.resend(mail) }
