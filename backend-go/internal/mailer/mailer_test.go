package mailer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/config"
	"github.com/frankandreas/family-chore/backend-go/internal/mailer"
)

var mail = mailer.Mail{
	From: "chores@example.org", To: []string{"lena@example.org"}, Subject: "Subject", Text: "Text", HTML: "<p>Text</p>",
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(status int) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"message": "lena@example.org"}`))}
}

func captureLog(t *testing.T) *bytes.Buffer {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &logged
}

func TestMailConfigured(t *testing.T) {
	for name, tc := range map[string]struct {
		s    config.Settings
		want bool
	}{
		"key and from":    {config.Settings{ResendAPIKey: "k", MailFrom: "c@example.org"}, true},
		"from only":       {config.Settings{MailFrom: "c@example.org"}, false},
		"outbox and from": {config.Settings{MailOutbox: t.TempDir(), MailFrom: "c@example.org"}, true},
	} {
		if got := mailer.New(tc.s).Configured(); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	var none *mailer.Mailer
	if none.Configured() {
		t.Error("a nil mailer is configured")
	}
}

func TestQueueSendsInOrderAfterReturning(t *testing.T) {
	m := mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "c@example.org"})
	var mu sync.Mutex
	var sent []mailer.Mail
	release := make(chan struct{})
	m.Deliver = func(mail mailer.Mail) error {
		<-release
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, mail)
		return nil
	}
	m.Queue("lena@example.org", "One", "first", "", "Reminder")
	m.Queue("max@example.org", "Two", "second", "", "Reminder")
	// Queue returned although nothing was delivered yet
	mu.Lock()
	n := len(sent)
	mu.Unlock()
	if n != 0 {
		t.Fatalf("%d sent before release", n)
	}
	close(release)
	if !m.Wait(t.Context()) {
		t.Fatal("Wait was cut off")
	}
	if len(sent) != 2 || sent[0].Subject != "One" || sent[1].Subject != "Two" ||
		sent[0].To[0] != "lena@example.org" || sent[0].From != "c@example.org" {
		t.Errorf("sent %+v", sent)
	}
}

func TestQueueOnUnconfiguredMailerDoesNothing(t *testing.T) {
	m := mailer.New(config.Settings{})
	m.Deliver = func(mailer.Mail) error { t.Error("delivered"); return nil }
	m.Queue("lena@example.org", "S", "T", "", "Test")
	var none *mailer.Mailer
	none.Queue("lena@example.org", "S", "T", "", "Test")
	configured := mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "c@example.org"})
	configured.Deliver = func(mailer.Mail) error { t.Error("delivered to nobody"); return nil }
	configured.Queue("", "S", "T", "", "Test")
	if !m.Wait(t.Context()) || !configured.Wait(t.Context()) || !none.Wait(t.Context()) {
		t.Error("nothing was queued, but Wait waits")
	}
}

func TestResendRequest(t *testing.T) {
	m := mailer.New(config.Settings{ResendAPIKey: "re_test_key"})
	var sent *http.Request
	var body []byte
	m.SetTransport(transport(func(r *http.Request) (*http.Response, error) {
		sent = r
		body, _ = io.ReadAll(r.Body)
		return answer(200), nil
	}))
	if err := m.Resend(mail); err != nil {
		t.Fatal(err)
	}
	if sent.URL.String() != "https://api.resend.com/emails" || sent.Method != "POST" {
		t.Errorf("%s %s", sent.Method, sent.URL)
	}
	for name, want := range map[string]string{
		"Authorization": "Bearer re_test_key", "Content-Type": "application/json", "User-Agent": "family-chore",
	} {
		if got := sent.Header.Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	var got any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"from": "chores@example.org", "to": []any{"lena@example.org"}, "subject": "Subject", "text": "Text",
		"html": "<p>Text</p>",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s", body)
	}
	if m.Timeout() != 20*time.Second {
		t.Errorf("waits %s", m.Timeout())
	}
}

func TestRefusedMailFailsWithoutAddress(t *testing.T) {
	m := mailer.New(config.Settings{})
	for _, status := range []int{302, 401, 422, 500} {
		m.SetTransport(transport(func(*http.Request) (*http.Response, error) { return answer(status), nil }))
		if err := m.Resend(mail); err == nil || strings.Contains(err.Error(), "lena") {
			t.Errorf("%d: %v, want an error without the address", status, err)
		}
	}
}

func TestOutboxWritesFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "outbox")
	m := mailer.New(config.Settings{ResendAPIKey: "re_test_key", MailOutbox: dir})
	m.SetTransport(transport(func(*http.Request) (*http.Response, error) {
		t.Error("no mail leaves the machine")
		return nil, errors.New("no")
	}))
	other := mailer.Mail{From: mail.From, To: []string{"max@example.org"}, Subject: "Other", Text: "More\n\nlines"}
	for _, mail := range []mailer.Mail{mail, other} {
		if err := m.Resend(mail); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatalf("%v, %v", files, err)
	}
	var texts []string
	for _, f := range files {
		content, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(content))
	}
	// File names sort in the order the mails were written
	want := []string{
		`{"to":["lena@example.org"],"subject":"Subject","text":"Text"}` + "\n",
		`{"to":["max@example.org"],"subject":"Other","text":"More\n\nlines"}` + "\n",
	}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("%q, want %q", texts, want)
	}
}

func TestFailureLogsNoAddress(t *testing.T) {
	logged := captureLog(t)
	m := mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "c@example.org"})
	m.Deliver = func(mail mailer.Mail) error { return errors.New("can't reach lena@example.org") }
	link := "https://chores.example.org/secret"
	m.Queue("lena@example.org", "S", "Text "+link, link, "Reminder")
	if !m.Wait(t.Context()) {
		t.Fatal("cut off")
	}
	text := logged.String()
	if !strings.Contains(text, `msg="Reminder mail failed" error=*errors.errorString`) ||
		strings.Contains(text, "lena") || strings.Contains(text, "secret") || strings.Contains(text, "example.org") {
		t.Errorf("logged %q", text)
	}
}

func TestWaitIsBounded(t *testing.T) {
	m := mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "c@example.org"})
	release := make(chan struct{})
	m.Deliver = func(mailer.Mail) error { <-release; return nil }
	m.Queue("lena@example.org", "S", "T", "", "Test")
	ended, cancel := context_cancelled()
	defer cancel()
	if m.Wait(ended) {
		t.Error("a mail is waiting, but Wait says all is sent")
	}
	close(release)
	if !m.Wait(t.Context()) {
		t.Error("cut off")
	}
}

func context_cancelled() (ctx context.Context, cancel context.CancelFunc) {
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	return
}

func TestHTMLBodyEscapes(t *testing.T) {
	m := mailer.New(config.Settings{MailFrom: "c@example.org", ResendAPIKey: "k"})
	sent := make(chan mailer.Mail, 1)
	m.Deliver = func(mail mailer.Mail) error { sent <- mail; return nil }
	link := "https://chores.example.org/?a=1&b=2"
	text := "Hello <b>Lena</b>\n\nOpen:\n" + link + "\n\n\"Bye\" & more"
	m.Queue("lena@example.org", "Subject", text, link, "Test")
	want := mailer.Mail{
		From: "c@example.org", To: []string{"lena@example.org"}, Subject: "Subject", Text: text,
		HTML: `<p>Hello &lt;b&gt;Lena&lt;/b&gt;</p><p>Open:<br><a href="https://chores.example.org/?a=1&amp;b=2">` +
			`https://chores.example.org/?a=1&amp;b=2</a></p><p>&#34;Bye&#34; &amp; more</p>`,
	}
	if got := <-sent; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\nwant %+v", got, want)
	}
}

// A synchronous send never overlaps a queued one: one Resend call at a time
func TestSendNowRunsOneAtATimeWithTheQueue(t *testing.T) {
	m := mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "chores@example.org"})
	var mu sync.Mutex
	running, overlap, calls := 0, false, 0
	m.Deliver = func(mailer.Mail) error {
		mu.Lock()
		running++
		calls++
		if running > 1 {
			overlap = true
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return nil
	}
	for range 3 {
		m.Queue("a@example.org", "S", "T", "", "Test")
	}
	if err := m.SendNow("b@example.org", "S", "T", "", "Test"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.Wait(ctx)
	if overlap || calls != 4 {
		t.Fatalf("overlap = %v, calls = %d", overlap, calls)
	}
}

func TestSendNowReturnsTheFailure(t *testing.T) {
	m := mailer.New(config.Settings{ResendAPIKey: "k", MailFrom: "chores@example.org"})
	m.Deliver = func(mailer.Mail) error { return mailer.Status(422) }
	err := m.SendNow("b@example.org", "S", "T", "", "Test")
	if !mailer.Refused(err) {
		t.Fatalf("err = %v", err)
	}
	m.Deliver = func(mailer.Mail) error { return errors.New("dial b@example.org") }
	if err := m.SendNow("b@example.org", "S", "T", "", "Test"); err == nil || mailer.Refused(err) {
		t.Fatalf("err = %v", err)
	}
}
