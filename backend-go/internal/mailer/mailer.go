// Package mailer sends the app's mails through the Resend API: the daily reminder, the approval request, the test mail.
//
// Mails go out after the answer: Resend's round trip must not hold a request, a transaction or the 07:00 job. One at a
// time is plenty for a family. No address, link or key reaches a log line. Adapted from family-hub's mailer.
package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/frankandreas/family-chore/backend-go/internal/config"
)

const (
	resendURL = "https://api.resend.com/emails"
	// timeout: a Resend that hangs never holds the mails behind it for ever.
	timeout = 20 * time.Second
)

// Mail is what Resend gets.
type Mail struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text"`
	HTML    string   `json:"html"`
}

// Mailer sends mails in the background, one after the other.
type Mailer struct {
	// Deliver sends one mail. Tests replace it, before the first one.
	Deliver func(Mail) error

	settings config.Settings
	client   http.Client

	mu      sync.Mutex
	waiting []job
	// idle is closed once everything handed over is sent (or has failed); nil while nothing was ever handed over.
	idle    chan struct{}
	sending bool
	written int

	// deliver is held while one mail is on its way, so queued and immediate sends never overlap.
	deliver sync.Mutex
}

type job struct {
	mail Mail
	kind string
}

// New is the mailer with these settings.
func New(s config.Settings) *Mailer {
	m := &Mailer{settings: s, client: http.Client{Timeout: timeout}}
	m.Deliver = m.resend
	return m
}

// Configured tells whether mails are set up (false for a nil mailer).
func (m *Mailer) Configured() bool { return m != nil && m.settings.MailConfigured() }

// Queue mails `text` to one address in the background: it returns at once. link is the link in the text, made
// clickable in the HTML part (may be empty). kind names the mail in a failure's log line. Nothing happens on a nil or
// unconfigured mailer or without an address.
func (m *Mailer) Queue(to, subject, text, link, kind string) {
	if !m.Configured() || to == "" {
		return
	}
	mail := Mail{m.settings.MailFrom, []string{to}, subject, text, htmlBody(text, link)}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.waiting = append(m.waiting, job{mail, kind})
	if !m.sending {
		m.sending, m.idle = true, make(chan struct{})
		go m.run()
	}
}

// deliverOne sends one mail, after any other that is on its way.
func (m *Mailer) deliverOne(mail Mail) error {
	m.deliver.Lock()
	defer m.deliver.Unlock()
	return m.Deliver(mail)
}

// SendNow sends one mail and waits for the result (at most the client's timeout, plus the mails ahead of it). It
// runs one at a time with the queue. A failure is logged by kind only and returned: Refused tells a status of
// Resend from the rest. A nil or unconfigured mailer, or no address, is an error too.
func (m *Mailer) SendNow(to, subject, text, link, kind string) error {
	if !m.Configured() || to == "" {
		return errors.New("mails are not set up")
	}
	err := m.deliverOne(Mail{m.settings.MailFrom, []string{to}, subject, text, htmlBody(text, link)})
	if err != nil {
		slog.Warn(kind+" mail failed", "error", errorKind(err))
	}
	return err
}

// Refused tells whether Resend answered with a status that is no success (and not that it could not be reached).
func Refused(err error) bool {
	var st Status
	return errors.As(err, &st)
}

// run sends what waits, and ends when nothing does.
func (m *Mailer) run() {
	for {
		m.mu.Lock()
		if len(m.waiting) == 0 {
			m.sending = false
			close(m.idle)
			m.mu.Unlock()
			return
		}
		next := m.waiting[0]
		m.waiting = m.waiting[1:]
		m.mu.Unlock()
		if err := m.deliverOne(next.mail); err != nil {
			// Whatever went wrong, nobody waits for it
			slog.Warn(next.kind+" mail failed", "error", errorKind(err))
		}
	}
}

// Wait waits until the mails handed over so far are sent or have failed, at most until ctx ends: then it is false.
func (m *Mailer) Wait(ctx context.Context) bool {
	if m == nil {
		return true
	}
	m.mu.Lock()
	idle, sending := m.idle, m.sending
	m.mu.Unlock()
	if !sending {
		return true
	}
	select {
	case <-idle:
		return true
	case <-ctx.Done():
		return false
	}
}

// Status is the status of an answer that is no success.
type Status int

func (e Status) Error() string { return fmt.Sprintf("status %d", int(e)) }

// errorKind says what went wrong without the error's text, which may have addresses in it: "status <n>", "timeout",
// or the type of the innermost error.
func errorKind(err error) string {
	var st Status
	var slow net.Error
	switch {
	case errors.As(err, &st):
		return st.Error()
	case errors.As(err, &slow) && slow.Timeout():
		return "timeout"
	}
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner
	}
	return fmt.Sprintf("%T", err)
}

func (m *Mailer) resend(mail Mail) error {
	if m.settings.MailOutbox != "" {
		return m.keep(m.settings.MailOutbox, mail)
	}
	body, err := json.Marshal(mail)
	if err != nil {
		return err
	}
	request, err := http.NewRequest(http.MethodPost, resendURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+m.settings.ResendAPIKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "family-chore")
	answer, err := m.client.Do(request)
	if err != nil {
		return err
	}
	answer.Body.Close()
	if answer.StatusCode < 200 || answer.StatusCode > 299 {
		return Status(answer.StatusCode)
	}
	return nil
}

// keep writes the mail as a JSON file in the outbox folder (tests and the e2e run read the mails there instead of
// sending them); the names sort in the order the mails were written.
func (m *Mailer) keep(dir string, mail Mail) error {
	line, err := json.Marshal(struct {
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		Text    string   `json:"text"`
	}{mail.To, mail.Subject, mail.Text})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	m.mu.Lock()
	m.written++
	name := fmt.Sprintf("%d-%06d.json", time.Now().UnixNano(), m.written)
	m.mu.Unlock()
	return os.WriteFile(filepath.Join(dir, name), append(line, '\n'), 0o644)
}

// htmlBody is the text as simple HTML with the link clickable, everything escaped.
func htmlBody(text, link string) string {
	safe := html.EscapeString(text)
	if link != "" {
		link = html.EscapeString(link)
		safe = strings.ReplaceAll(safe, link, `<a href="`+link+`">`+link+`</a>`)
	}
	return "<p>" + strings.NewReplacer("\n\n", "</p><p>", "\n", "<br>").Replace(safe) + "</p>"
}
