// Package push sends web push notifications (webpush-go) with the server's VAPID keys. Without usable keys push is
// off: the Service stays, disabled, and the Settings page says so.
package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/SherClockHolmes/webpush-go"

	"github.com/frankandreas/family-chore/backend-go/internal/db"
)

// Sender sends a push message to every device a person has subscribed.
type Sender interface {
	// Enabled tells whether push is on: the server has its VAPID keys and can read them. The Settings page shows it.
	Enabled() bool
	SendToUser(ctx context.Context, userID int64, title, body string) error
}

// ErrNoKeys: no VAPID key is set at all, push is off (not an error of the setup, the choice of it).
var ErrNoKeys = errors.New("push: no VAPID keys are set")

// Config is what push needs: the two keys as VAPID_PRIVATE_KEY and VAPID_PUBLIC_KEY give them, the "sub" claim
// (VAPID_CLAIMS_EMAIL) and the HTTP client that reaches the push services (nil: one with a timeout).
type Config struct {
	Private, Public, Subject string
	Client                   webpush.HTTPClient
}

// ParseKeys checks the key pair as `backend generate-keys` prints it: the private key is the 32-byte P-256 scalar and
// the public key the 65-byte uncompressed point, both base64url without padding, and the public key is the private
// key's own. Anything else is refused, and so is a path to a PEM file, which Python's old generated keys were.
func ParseKeys(private, public string) error {
	if private == "" || public == "" {
		return errors.New("both VAPID_PRIVATE_KEY and VAPID_PUBLIC_KEY are needed")
	}
	raw, err := base64.RawURLEncoding.DecodeString(private)
	if err != nil {
		return errors.New("VAPID_PRIVATE_KEY is not a raw base64url key (a path to a PEM file is not supported; " +
			"run `backend generate-keys`)")
	}
	key, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return errors.New("VAPID_PRIVATE_KEY is not a P-256 private key of 32 bytes (run `backend generate-keys`)")
	}
	pub, err := base64.RawURLEncoding.DecodeString(public)
	if err != nil || !bytes.Equal(pub, key.PublicKey().Bytes()) {
		return errors.New("VAPID_PUBLIC_KEY is not the public key of VAPID_PRIVATE_KEY (raw base64url, 65 bytes)")
	}
	return nil
}

// Service is the Sender of the running app.
type Service struct {
	db      *db.DB
	cfg     Config
	enabled bool
}

// New is the Service for the keys. It is never nil: with no keys it is disabled and the error is ErrNoKeys, with a
// key that can't be used it is disabled and the error says why. The caller logs it and goes on (the start never
// fails over push). d may be nil for a disabled Service.
func New(d *db.DB, cfg Config) (*Service, error) {
	s := &Service{db: d, cfg: cfg}
	if cfg.Private == "" && cfg.Public == "" {
		return s, ErrNoKeys
	}
	if err := ParseKeys(cfg.Private, cfg.Public); err != nil {
		return s, err
	}
	if s.cfg.Client == nil {
		s.cfg.Client = &http.Client{Timeout: clientTimeout}
	}
	s.enabled = true
	return s, nil
}

// Enabled implements Sender.
func (s *Service) Enabled() bool { return s != nil && s.enabled }

// payload is Python's: {"title", "body", "data": {}}.
type payload struct {
	Title string         `json:"title"`
	Body  string         `json:"body"`
	Data  map[string]any `json:"data"`
}

// SendToUser sends the message to every device of the person. A push service that answers 404 or 410 says the
// subscription is gone: it is deleted. Any other failure is logged and the subscription kept (a push service that is
// down for an hour must not cost the family its subscriptions). It never runs inside a transaction.
func (s *Service) SendToUser(ctx context.Context, userID int64, title, body string) error {
	if !s.Enabled() {
		return nil
	}
	subs, err := s.db.Q.ListPushSubscriptionsOfUser(ctx, userID)
	if err != nil || len(subs) == 0 {
		return err
	}
	message, err := json.Marshal(payload{Title: title, Body: body, Data: map[string]any{}})
	if err != nil {
		return err
	}
	subject := strings.TrimPrefix(s.cfg.Subject, "mailto:")
	if strings.HasPrefix(s.cfg.Subject, "https:") {
		subject = s.cfg.Subject
	}
	for _, sub := range subs {
		resp, err := webpush.SendNotificationWithContext(ctx, message, &webpush.Subscription{
			Endpoint: sub.Endpoint, Keys: webpush.Keys{Auth: sub.Auth, P256dh: sub.P256dh},
		}, &webpush.Options{
			HTTPClient: s.cfg.Client, Subscriber: subject, VAPIDPublicKey: s.cfg.Public, VAPIDPrivateKey: s.cfg.Private,
			TTL: ttl,
		})
		if err != nil {
			slog.Error("Failed to send push", "user", userID, "subscription", sub.ID, "error", err)
			continue
		}
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound:
			if err := s.db.Tx(ctx, func(tx *db.Queries) error {
				return tx.DeletePushSubscriptionByEndpoint(ctx, sub.Endpoint)
			}); err != nil {
				return err
			}
			slog.Info("Removed stale push subscription", "user", userID, "subscription", sub.ID)
		case resp.StatusCode >= 300:
			slog.Error("Failed to send push", "user", userID, "subscription", sub.ID, "status", fmt.Sprint(resp.StatusCode))
		}
	}
	return nil
}
