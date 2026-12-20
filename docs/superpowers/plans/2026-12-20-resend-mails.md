# Mails through Resend Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The Go backend mails the daily reminder and "approval needed" through Resend, to addresses from the hub (when the chore tile shares them) or typed on the Settings page.

**Architecture:** family-hub's mailer copied into `backend-go/internal/mailer` (background queue, one at a time), mail texts in `internal/mails`, the 07:00 job and the task-completion branch hand mails to it next to their pushes. The hub's address arrives through the shared module (new release `go/v0.3.0`) and is written into `users.email` by the people refresh; whether it came from the hub is kept in memory. No schema change.

**Tech Stack:** Go 1.27 (Docker, `scripts/go-dev.sh`), Huma v2, sqlc, React/TypeScript frontend, Resend HTTP API.

**Spec:** `docs/superpowers/specs/2026-12-20-resend-mails-design.md`

## Global Constraints

- Go only; nothing in `backend/` (Python) changes. No schema change, no migration; stored e-mails stay text as Python stores them.
- Settings (environment, case-sensitive): `RESEND_API_KEY`, `MAIL_FROM` (both needed for mails), `MAIL_OUTBOX` (folder: mails written as files instead of sent), `APP_PUBLIC_URL` (optional; no link in mails without it).
- Resend: `POST https://api.resend.com/emails`, `Authorization: Bearer <key>`, `User-Agent: family-chore`, 20 s timeout, body `{from,to,subject,text,html}`.
- Mails go out in the background, after the answer / after the transaction commits; a failure is logged with the error kind only. No address, link or key in any log line.
- Recipients: exactly the push's sets (`PendingDailyUsers` at 07:00, `NotifiableAdmins` on IN_REVIEW) that have an address. Mail does not depend on push.
- Language: the person's `preferred_language` if `de` or `en`, else the family default (`system_settings` key `default_language`), else `de`.
- Tests never call Resend (replace `Deliver`, or `MAIL_OUTBOX`). Invented data only.
- Go runs in Docker only; check `df -h /home` before building images (stop under 3 GB); never `docker prune`; never touch containers you didn't start. Stage by path, never `git add -A`. Commit trailers:
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` and `Claude-Session: https://claude.ai/code/session_01NaVs8nzhNJ7e8GkLRptRp1`.

## Review Focus

1. Resend hangs or answers 5xx at 07:00: the reminder job and later mails still finish; push is not delayed (Task 2 test `TestReminderMailsDoNotWaitForResend`).
2. A hub address that another chore user already has, or two users swapping addresses in one refresh: no UNIQUE error, the refresh succeeds (Task 5 tests `TestHubAddressTakesOverFromAnotherUser`, `TestSwappedHubAddresses`).
3. Push keys missing but mail configured: the 07:00 reminder still mails (Task 2 `TestReminderMailsWithoutPush`).
4. A person with notifications off, inactive, or without an address gets no mail; a child never gets the approval mail (Task 2 `TestApprovalMailOnlyToNotifiableAdminsWithAddress`, `TestReminderSkipsPeopleWithoutAddress`).
5. Task names or nicknames with `<`, `&` or quotes: the HTML part escapes them (Task 1 `TestHTMLBodyEscapes`).

---

### Task 1: Mailer, settings and mail status

**Files:**
- Create: `backend-go/internal/mailer/mailer.go`, `mailer_test.go` (from `git -C ~/work/family-hub show HEAD:backend/internal/mailer/mailer.go`, adapted)
- Create: `backend-go/internal/mails/mails.go`, `mails_test.go`
- Modify: `backend-go/internal/config/config.go` (+ test), `backend-go/cmd/backend/main.go`, `backend-go/internal/notifications/routes.go` (+ test)

**Interfaces:**
- Produces:
  - `config.Settings` fields `ResendAPIKey, MailFrom, MailOutbox, AppPublicURL string`; `func (s Settings) MailConfigured() bool` (key and sender set, or outbox and sender set).
  - `mailer.Mail{From string; To []string; Subject, Text, HTML string}`; `func mailer.New(s config.Settings) *Mailer`; field `Deliver func(Mail) error` (tests replace it); `func (m *Mailer) Configured() bool`; `func (m *Mailer) Queue(to, subject, text, link, kind string)` (returns at once; no-op on a nil or unconfigured mailer or empty `to`); `func (m *Mailer) Wait(ctx context.Context) bool`.
  - `mails.Lang(preferred sql.NullString, familyDefault string) string` → `"de"` or `"en"`.
  - `mails.Reminder(lang, nickname string, tasks []string, link string) (subject, text string)`; `mails.ApprovalNeeded(lang, child, task, link string) (subject, text string)`; `mails.Test(lang string) (subject, text string)`.
  - `GET /notifications/mail/status` (logged in) → `{"configured": bool}`.

- [ ] **Step 1: Failing tests**
  - `TestMailConfigured`: key+from → true; from only → false; outbox+from → true.
  - `TestQueueSendsInOrderAfterReturning` (two mails, `Deliver` records them, `Wait` true, order kept), `TestQueueOnUnconfiguredMailerDoesNothing`, `TestResendRequest` (httptest transport: URL, method, Bearer header, `User-Agent: family-chore`, JSON body fields), `TestOutboxWritesFile`, `TestFailureLogsNoAddress` (log buffer contains neither the address nor the link), `TestHTMLBodyEscapes` (`<b>&"` in text → escaped in HTML, link is an `<a href>`).
  - `TestMailTexts`: `Reminder("en","Ben",["Dishes","Bins"],"https://c.example")` subject `Your Daily Chores Await!`, text contains `Hi Ben`, both task names and the link; `Reminder("de",…)` subject `Deine Aufgaben für heute warten!`, text starts `Hallo Ben`; `ApprovalNeeded("en","Ben","Dishes","")` subject `Approval Required: Dishes`, text contains `Ben` and no `http`; `ApprovalNeeded("de",…)` subject `Genehmigung nötig: Dishes`; `Lang` cases: `fr`→family default, `en`→`en`, null with default `""`→`de`.
  - `TestMailStatus`: configured settings → `{"configured":true}`, else false.
- [ ] **Step 2:** run `scripts/go-dev.sh go test ./internal/mailer/ ./internal/mails/ ./internal/config/ ./internal/notifications/` → FAIL (undefined).
- [ ] **Step 3:** implement. Adapt the hub's mailer (drop its config/neterr imports: write a small error-kind helper or reuse one in this repo); `Queue` replaces `SendLink`. In `main.go`: build the mailer, log once "Mails are on" / "Mails are off: RESEND_API_KEY or MAIL_FROM is not set", pass it to notifications, jobs and tasks deps, and on shutdown call `Wait` with a 25 s bound after the server stops.
- [ ] **Step 4:** the same command → PASS; then `go vet ./... && go test -race ./...` → PASS.
- [ ] **Step 5:** commit `feat(go): mailer for Resend and the mail texts`.

### Task 2: The two mails

**Files:**
- Modify: `backend-go/internal/jobs/jobs.go` (+ `jobs_test.go`), `backend-go/internal/tasks/routes.go` (+ its tests), `backend-go/internal/db/queries/*.sql` + regenerated `internal/db/q` (one query), `backend-go/internal/notifications/notifications.go` if the query helper lives there.

**Interfaces:**
- Consumes: Task 1's `Mailer.Queue`, `mails.*`, `Settings.AppPublicURL`.
- Produces: `jobs.Deps` and `tasks.Deps` gain `Mail *mailer.Mailer` and `AppURL string`; `notifications.PendingDailyTaskNames(ctx, d, userID int64, now time.Time) ([]string, error)` (the person's daily task instances still PENDING and due today — the same condition `PendingDailyUsers` uses, by name, ordered by name).

- [ ] **Step 1: Failing tests** (fake `Deliver`, invented people):
  - `TestReminderMailsPeopleWithOpenDailyTasks`: Ben (en, address, pending daily "Dishes") gets one mail with subject `Your Daily Chores Await!` containing `Dishes`; Anna (de, address, nothing pending) gets none.
  - `TestReminderMailsWithoutPush`: `Push` nil, mail configured → Ben's mail still sent.
  - `TestReminderSkipsPeopleWithoutAddress`; notifications-off and inactive people get neither push nor mail (existing set).
  - `TestReminderMailsDoNotWaitForResend`: `Deliver` blocks until the test releases it; `Reminder` returns within 1 s and the push was sent.
  - `TestApprovalMailOnlyToNotifiableAdminsWithAddress`: a photo completion (IN_REVIEW) by child Ben of "Dishes" → one mail to admin Anna (`Genehmigung nötig: Dishes`, German), none to admin Carl without address, none to Ben; a completion without review → no mail.
  - `TestApprovalMailAfterCommit`: a completion whose transaction fails sends no mail.
- [ ] **Step 2:** run `scripts/go-dev.sh go test ./internal/jobs/ ./internal/tasks/` → FAIL.
- [ ] **Step 3:** implement. Split `Reminder`: the push part keeps its early return when push is off; the mail part runs when `Mail.Configured()`. Link: `AppURL` as is. In tasks, collect mails like `pushes` inside the transaction and `Queue` them after it, next to `d.pushTo`.
- [ ] **Step 4:** the same command → PASS; full `go vet ./... && go test -race ./...` → PASS; `sqlc diff` clean.
- [ ] **Step 5:** commit `feat(go): the daily reminder and approval mails`.

### Task 3: Test mail

**Files:** Modify `backend-go/internal/notifications/routes.go` (+ test); `backend-go/internal/api/api.go` if the limiter is wired there.

**Interfaces:** Produces `POST /notifications/mail/test` (logged in) → 202 `{"message": "Test mail sent"}`; 400 `{"detail": "Mails are not set up on this server"}` when not configured; 400 `{"detail": "You have no e-mail address"}` when the caller has none. Counts in the existing 20/minute limiter (per client and path).

- [ ] **Step 1: Failing tests** `TestTestMailGoesToCaller` (mail to the caller's address, subject from `mails.Test` in their language), `TestTestMailNotConfigured`, `TestTestMailWithoutAddress`, `TestTestMailRateLimited` (21st within a minute → 429).
- [ ] **Step 2:** run `scripts/go-dev.sh go test ./internal/notifications/ ./internal/api/` → FAIL.
- [ ] **Step 3:** implement.
- [ ] **Step 4:** same command → PASS; full suite → PASS.
- [ ] **Step 5:** commit `feat(go): send a test mail`.

### Task 4: family-hub shared module passes the address on (other repo)

**Files (in `~/work/family-hub`, branch `feat/go-module-email`):** `go/hub/client.go` (+ `client_test.go`), `go/hub/fakehub/fakehub.go` (+ test), the module's README/CHANGELOG if it has one.

**Interfaces:** Produces in `github.com/frankandreas/family-hub/go/hub`: `Person` gains `Email string` and `EmailShared bool`. The JSON key `email` present (string or null) → `EmailShared = true`, `Email` the string or `""`; key absent → `false`, `""`. Same for every place the client builds a `Person` (session and app-people list). `fakehub` gets a way to share addresses (e.g. `fakehub.Person.Email *string` with a `ShareEmail bool` on the fake hub) so apps can test both cases.

- [ ] **Step 1: Failing tests** `TestPersonEmailShared` (key with address), `TestPersonEmailSharedButNone` (`"email": null` → shared, empty), `TestPersonEmailNotShared` (no key), and the fakehub test that a shared address reaches a client.
- [ ] **Step 2:** run the module's tests in Docker (`docker run --rm -v ~/work/family-hub/go:/src -w /src golang:1.27.5-trixie go test ./...`, or family-hub's own `scripts/go-dev.sh` if it covers `go/`) → FAIL.
- [ ] **Step 3:** implement; no change to the hub server.
- [ ] **Step 4:** tests PASS, `go vet` clean.
- [ ] **Step 5:** commit `feat(go): the hub client passes on a shared e-mail address`, push the branch, open the PR in family-hub. **Stop here:** Andreas merges; the tag `go/v0.3.0` is pushed by Andreas or on his word. Tasks 5–6 wait for the tag (Task 6's frontend part may go first).

### Task 5: Addresses from the hub

**Files:** Modify `backend-go/go.mod`/`go.sum` (family-hub/go v0.3.0), `backend-go/internal/people/people.go` (+ test file), `backend-go/internal/schemas/schemas.go`, `backend-go/internal/users/users.go` (+ tests), queries for setting/clearing e-mail (+ regenerated `q`).

**Interfaces:**
- Consumes: Task 4's `hub.Person.Email`, `EmailShared`.
- Produces: `func (p *People) EmailFromHub(userID int64) bool` (from the last applied refresh; false before any). `schemas.User` gains `EmailFromHub bool \`json:"email_from_hub"\`` on every response that carries `email`.

- [ ] **Step 1: Failing tests** (fakehub, invented people):
  - `TestHubAddressIsStored`: shared `ben@example.org` → Ben's row has it, `EmailFromHub` true, `GET /users/me` has `"email_from_hub": true`.
  - `TestHubSharesButHasNoAddress`: shared null → `email` NULL.
  - `TestNotSharedKeepsOwnAddress`: not shared → typed address stays, `email_from_hub` false.
  - `TestHubAddressTakesOverFromAnotherUser`: Anna's typed `ben@example.org`, hub gives Ben that address → Anna's cleared, Ben's set, no error.
  - `TestSwappedHubAddresses`: Anna `a@…`/Ben `b@…`, hub swaps them → both stored swapped, no UNIQUE error.
  - `TestSharingSwitchedOffKeepsLastAddress`: shared, then not shared → address stays, `email_from_hub` false, a PUT may change it.
  - `TestPutEmailIgnoredWhenFromHub`: PUT `/users/{id}` with another address while from hub → stored address unchanged, 200.
  - Stored text: the hub's address stored exactly as the hub sent it (no case change).
- [ ] **Step 2:** run `scripts/go-dev.sh go test ./internal/people/ ./internal/users/ ./internal/api/` → FAIL.
- [ ] **Step 3:** implement in `apply`, inside its transaction: first clear every row whose e-mail equals an incoming shared address held by another row, then set the addresses; keep the per-user `EmailFromHub` map, swapped in after the commit.
- [ ] **Step 4:** same command → PASS; full suite, `sqlc diff`, gofmt → clean.
- [ ] **Step 5:** commit `feat(go): e-mail addresses from the family hub`.

### Task 6: Settings page and docs

**Files:** Modify `frontend/src/pages/SettingsPage.tsx`, `frontend/src/locales/en.json`, `de.json`, `frontend/src/types.ts` (`email_from_hub?: boolean`), its tests if the page has any (`frontend/src/**/__tests__` or `*.test.tsx`), `README_DOCKER.md`, `.env.example`, `docker-compose.yml` (commented `RESEND_API_KEY`, `MAIL_FROM`, `APP_PUBLIC_URL`; `stop_grace_period: 30s` on the backend so queued mails are sent on a stop — also named in the README's NAS compose notes), `docs/superpowers/specs/2026-12-19-go-backend-design.md` (one line under Deliberate differences: mails exist in Go only).

**Interfaces:** Consumes `GET /notifications/mail/status`, `POST /notifications/mail/test`, `email_from_hub`.

- New locale keys (en / de):
  - `settings.emailFromHub`: `From the family hub` / `Aus dem Familien-Hub`
  - `settings.mailNotConfigured`: `Mails are not set up on this server.` / `E-Mails sind auf diesem Server nicht eingerichtet.`
  - `settings.sendTestMail`: `Send test mail` / `Test-Mail senden`
  - `settings.testMailSent`: `Test mail sent` / `Test-Mail gesendet`

- [ ] **Step 1: Failing tests** (Vitest/RTL, as the repo's frontend tests do): field read-only with the hub note when `email_from_hub`; field and button disabled with the note when status is false or the status call fails (Python answers 404); the button posts to `/notifications/mail/test` and shows the sent text; the PUT body omits `email` when `email_from_hub`.
- [ ] **Step 2:** run the frontend tests in `node:26` Docker → FAIL.
- [ ] **Step 3:** implement; README_DOCKER.md: a "Mails" section (Resend key, sender on a domain verified at Resend, `APP_PUBLIC_URL`, the hub tile's "share e-mail" switch, "send a test mail" in the checklist of "Trying the Go backend").
- [ ] **Step 4:** frontend tests and lint PASS; e2e with `E2E_BACKEND=go` and `=python` PASS.
- [ ] **Step 5:** commit `feat: mail settings on the Settings page`.

### Finish

- [ ] Whole-branch review on the most capable model (`migration-reviewer`: against the spec, security points: no addresses or key in logs, no mail to the wrong person, the way back to Python).
- [ ] Push `feat/resend-mails`, open PR `feat: mails through Resend`, watch CI.
