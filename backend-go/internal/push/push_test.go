package push_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/keys"
	"github.com/frankandreas/family-chore/backend-go/internal/push"
)

func pair(t *testing.T) (private, public string) {
	t.Helper()
	lines, err := keys.EnvLines()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(lines[0], "VAPID_PRIVATE_KEY="), strings.TrimPrefix(lines[1], "VAPID_PUBLIC_KEY=")
}

func TestParseKeys(t *testing.T) {
	private, public := pair(t)
	_, otherPublic := pair(t)
	std := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	cases := []struct {
		name, private, public string
		ok                    bool
	}{
		{"a generated pair", private, public, true},
		{"a PEM file path", "/app/private_key.pem", public, false},
		{"a PEM text", "-----BEGIN PRIVATE KEY-----\nMIGH\n-----END PRIVATE KEY-----", public, false},
		{"padded or standard base64 is not base64url raw", std, public, false},
		{"a public key that is not the private key's", private, otherPublic, false},
		{"a private key too short", private[:20], public, false},
		{"a public key too short", private, public[:40], false},
		{"no public key", private, "", false},
		{"no private key", "", public, false},
	}
	for _, c := range cases {
		if err := push.ParseKeys(c.private, c.public); (err == nil) != c.ok {
			t.Errorf("%s: ParseKeys = %v, ok = %v", c.name, err, c.ok)
		}
	}
}

func TestNoKeysMeansPushIsOff(t *testing.T) {
	s := apitest.New(t)
	svc, err := push.New(s.DB, push.Config{})
	if err != push.ErrNoKeys || svc.Enabled() {
		t.Fatalf("New = %v, enabled %v", err, svc.Enabled())
	}
	// A disabled service sends nothing and says nothing
	if err := svc.SendToUser(t.Context(), 1, "t", "b"); err != nil {
		t.Fatal(err)
	}
}

func TestAKeyThatCannotBeReadMeansPushIsOffAndAnError(t *testing.T) {
	s := apitest.New(t)
	_, public := pair(t)
	svc, err := push.New(s.DB, push.Config{Private: "/app/private_key.pem", Public: public})
	if err == nil || err == push.ErrNoKeys || svc == nil || svc.Enabled() {
		t.Fatalf("New = %v, %v", svc, err)
	}
}

// device is a browser's subscription: a real P-256 key and an auth secret, so the message can be encrypted for it.
func device(t *testing.T, endpoint string) (p256dh, auth string) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	rand.Read(secret)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(key.PublicKey().Bytes()), enc.EncodeToString(secret)
}

type pushServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
}

func newPushServer(status int) *pushServer {
	p := &pushServer{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.requests = append(p.requests, r)
		p.mu.Unlock()
		w.WriteHeader(status)
	}))
	return p
}

func subscribe(t *testing.T, s *apitest.Server, user int64, endpoint string) {
	t.Helper()
	p256dh, auth := device(t, endpoint)
	s.Exec("INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, created_at) VALUES (?, ?, ?, ?, '2026-12-19 12:00:00.000000')",
		user, endpoint, p256dh, auth)
}

func TestPushSendsToEveryDeviceOfTheUser(t *testing.T) {
	s := apitest.New(t)
	kim, lea := s.AddPerson("Kim", "Child"), s.AddPerson("Lea", "Child")
	server := newPushServer(http.StatusCreated)
	defer server.Close()
	private, public := pair(t)
	svc, err := push.New(s.DB, push.Config{Private: private, Public: public, Subject: "mailto:admin@example.com", Client: server.Client()})
	if err != nil || !svc.Enabled() {
		t.Fatalf("New = %v, %v", err, svc.Enabled())
	}
	subscribe(t, s, kim, server.URL+"/phone")
	subscribe(t, s, kim, server.URL+"/tablet")
	subscribe(t, s, lea, server.URL+"/other")
	if err := svc.SendToUser(t.Context(), kim, "Task Approved", "Your task was approved."); err != nil {
		t.Fatal(err)
	}
	if len(server.requests) != 2 {
		t.Fatalf("%d requests, want 2 (Lea's device gets none)", len(server.requests))
	}
	for _, r := range server.requests {
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
			t.Errorf("headers = %v", r.Header)
		}
		// VAPID: the signed claim and the public key
		if auth := r.Header.Get("Authorization"); !strings.HasPrefix(auth, "vapid t=") || !strings.HasSuffix(auth, ", k="+public) {
			t.Errorf("Authorization = %q", auth)
		}
	}
	if n := s.Count("SELECT count(*) FROM push_subscriptions"); n != 3 {
		t.Fatalf("%d subscriptions, want 3", n)
	}
}

// The push service says the subscription is gone (410, and 404): it is deleted. Another failure keeps it.
func TestPushDeletesGoneSubscription(t *testing.T) {
	for _, c := range []struct {
		status int
		kept   int
	}{{http.StatusGone, 0}, {http.StatusNotFound, 0}, {http.StatusInternalServerError, 1}, {http.StatusTooManyRequests, 1}} {
		s := apitest.New(t)
		kim := s.AddPerson("Kim", "Child")
		server := newPushServer(c.status)
		private, public := pair(t)
		svc, _ := push.New(s.DB, push.Config{Private: private, Public: public, Client: server.Client()})
		subscribe(t, s, kim, server.URL+"/phone")
		if err := svc.SendToUser(t.Context(), kim, "t", "b"); err != nil {
			t.Fatalf("%d: %v", c.status, err)
		}
		if n := s.Count("SELECT count(*) FROM push_subscriptions"); n != c.kept {
			t.Errorf("answer %d: %d subscriptions left, want %d", c.status, n, c.kept)
		}
		server.Close()
	}
}

func TestPushWithoutSubscriptionsSendsNothing(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	server := newPushServer(http.StatusCreated)
	defer server.Close()
	private, public := pair(t)
	svc, _ := push.New(s.DB, push.Config{Private: private, Public: public, Client: server.Client()})
	if err := svc.SendToUser(t.Context(), kim, "t", "b"); err != nil || len(server.requests) != 0 {
		t.Fatalf("err = %v, %d requests", err, len(server.requests))
	}
}

func TestOneBrokenDeviceDoesNotStopTheOthers(t *testing.T) {
	s := apitest.New(t)
	kim := s.AddPerson("Kim", "Child")
	server := newPushServer(http.StatusCreated)
	defer server.Close()
	private, public := pair(t)
	svc, _ := push.New(s.DB, push.Config{Private: private, Public: public, Client: server.Client()})
	// Its key is no key at all
	s.Exec("INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, created_at) VALUES (?, ?, 'x', 'y', '2026-12-19 12:00:00.000000')",
		kim, server.URL+"/broken")
	subscribe(t, s, kim, server.URL+"/phone")
	if err := svc.SendToUser(t.Context(), kim, "t", "b"); err != nil {
		t.Fatal(err)
	}
	if len(server.requests) != 1 {
		t.Fatalf("%d requests, want 1", len(server.requests))
	}
}
