# Mails through Resend (Go backend) — design

Status: draft for Andreas's approval, 2026-12-20. Builder check done.

## Why

The chore app used to send two mails, but SMTP was never set up, so they only reached the log. SMTP was removed in
PR #132, with the promise that mails come back through Resend once the backend is Go. Andreas wants both mails back,
next to the push messages that send the same two messages today:

1. **Daily reminder** at 07:00 (the family's time zone, same moment as the push reminder) to everyone with open tasks.
2. **Approval needed** to the parents when a child completes a task that needs review.

The NAS runs Python today; mails arrive once it runs Go. The deploy comes later.

## Goals

- The two mails, sent through the Resend API, from the Go backend only.
- Addresses from the family hub when the chore tile shares e-mails; otherwise the address each person types on the
  Settings page.
- Nothing about mails is shown as working when it can't: no Resend settings → the e-mail part of Settings is disabled
  with a short note (the same rule Andreas set for push keys).

## Non-goals

- Mails from Python (Python only keeps the address field).
- The hub as the family's mail sender (considered, see Approaches; possible later).
- New mail types, schedules, digests, unsubscribe links, HTML templates beyond the hub's simple text + HTML pair.
- A schema change: the database stays byte-compatible with Python (the way back stays open).

## Anti-goals

- A mail to someone who switched notifications off, or to a hidden/removed person.
- An address, link or API key in a log line.
- A slow or broken Resend that holds an answer, the reminder job or the daily reset.

## Approaches (Andreas picked 2)

1. **The hub sends all mails through a new API.** One Resend key, one sender, apps never see addresses. But apps talk to
   the hub only with the logged-in person's session; the 07:00 reminder has none, so the hub would need per-app secrets
   and a new inbound door that lets apps mail the family under the hub's name. Work in two repos, the risky part in
   the program every app depends on. Possible later: chore's sending sits behind one function.
2. **Chore sends itself; addresses from the hub when shared (picked).** family-hub's mailer copied into `backend-go`,
   chore's own `RESEND_API_KEY` and `MAIL_FROM`. The shared Go module passes the hub's address on (new release). This
   is what family-job-tracking does.
3. **Chore sends itself; addresses only from Settings.** One repo, but each person types the address again and it can
   drift from the hub's.

## Design

### family-hub: shared module `go/` v0.3.0

- `hub.Person` gets `Email string` and `EmailShared bool`. The hub's `/api/session` and `/api/apps/{key}/people` add
  the key `email` only when the app's tile shares addresses (value: the confirmed address, or null). Key present →
  `EmailShared = true` (Email may be ""); key absent → false.
- `fakehub` can be told to share an address, for apps' tests.
- A normal PR in family-hub (feat, no change to the hub's own behaviour); Andreas merges, then the tag `go/v0.3.0` is
  pushed (Andreas's call who pushes it). Chore moves to v0.3.0.

### Chore Go backend

- **Settings:** `APP_PUBLIC_URL` (optional, for the link), `RESEND_API_KEY`, `MAIL_FROM` (e.g. `Chores <chores@example.org>`), both needed for mails; `MAIL_OUTBOX`
  (a folder: mails are written there as files instead of sent, for tests and the e2e run), as in family-hub.
  Mails are configured when the key and the sender are set.
- **Mailer:** family-hub's `backend/internal/mailer` adapted: one at a time, in the background, after the answer,
  20 s timeout, `User-Agent: family-chore` (Resend sits behind Cloudflare), failure logged with the error kind only.
  `Wait` is called on shutdown (bounded) so a queued mail isn't lost on a normal stop.
- **Addresses:** at every hub login and refresh, when the hub shares addresses (`EmailShared`), the user's `email`
  becomes the hub's (or NULL when the hub has none confirmed); when it doesn't, the app's own stays. The users table's
  e-mail is unique: when the hub's address is already held by another chore user, the other user's address is
  cleared without notice (the hub is the authority; its addresses are unique too). All clearing happens before any
  address is set, so swapped addresses never hit the unique constraint. When the tile stops sharing, each person keeps
  the last address, and the field becomes editable again. `GET /users/me` (and the user lists the page
  reads) gain `email_from_hub: bool`; Go keeps it in memory from the last hub answer per person (no column).
  `PUT` of a user's e-mail while `email_from_hub` is true: the address is ignored (the page doesn't send it).
- **Who gets mail:** an active person (`is_active`; a person hidden or removed in the hub is made inactive by the
  people refresh) with notifications on (the existing switch, "Enable notifications", covers push and mail) and an
  address. Exactly the people who get the push today (`PendingDailyUsers`, `NotifiableAdmins`), plus the address.
- **Mail does not depend on push.** Each has its own gate: push needs its keys, mail needs `mail_configured`. A NAS
  without push keys still sends mails (today `jobs.Reminder` returns early when push is off: it is split so the mail
  part runs on its own).
- **Daily reminder (07:00):** one mail per person in the push's set, listing the same tasks that put them there (their
  daily tasks still pending and due today). Subject and text in the person's language (`preferred_language`, else the
  family default; German and English), with a link to the app when `APP_PUBLIC_URL` is set (new, optional: the address
  the family opens the chore app at; no link without it). Sent by the 07:00 job, after the push when push is on.
- **Approval needed:** in exactly the branch where the approval push is sent today (a completion that goes to
  `IN_REVIEW`, i.e. with a photo), after the transaction commits: one mail per admin in `NotifiableAdmins` with an
  address: who completed which task, with the link.
- **Addresses are as fresh as the last hub refresh** (someone using the app; refresh every 60 s while in use). Overnight
  the 07:00 job uses what the last refresh brought: a changed or removed hub address reaches chore the next time anyone
  opens the app. Accepted (my call): refreshing without a login needs the per-app secret of approach 1.
- **Test mail:** `POST /notifications/mail/test` sends a short test mail to the caller's saved address and waits for
  Resend's answer: 200 when sent, 502 when Resend refuses it or can't be reached, 400 with a clear detail when mails
  aren't configured or the caller has no address; 20 a minute like uploads and at most 5 a person a day (429). Settings gets a "Send test
  mail" button. (My call: job-tracking has one, and it is the only way to check Resend on the NAS.)
- **Status:** `GET /notifications/mail/status` (logged in) answers `{"configured": bool}`; Python has no such route (404), which the page reads as not configured.

### Frontend (Settings page)

- The e-mail field is read-only with a note "From the family hub" when `email_from_hub`.
- When the mail status is not configured (or the route is missing) the field and the test button are disabled with a note "Mails are not set up on
  this server" (de/en).
- The description under "Enable notifications" stays: daily reminders and approval requests (push and mail).
- Python answers have no `email_from_hub` and no mail status route: the page treats missing as false (Python: the
  e-mail field and the mail part are both disabled, as Python sends no mails).

### Deploy notes (README_DOCKER.md)

- `RESEND_API_KEY` and `MAIL_FROM` in the NAS `.env`; the sender's domain verified at Resend (the hub's domain works).
- In the hub: switch on "share e-mail" on the chore tile to use the hub's addresses.
- Checklist line: send a test mail from Settings.

## Constraints

- Go only; Python code unchanged. No schema change; stored e-mails stay as Python would store them.
- Invented test data only; Resend is never called from tests or CI (`Send` replaced, or `MAIL_OUTBOX`).
- Same rules as the Go port: Go in Docker only, stage by path, PR titles `feat:`.

## Left to the builder

- The exact mail wording (short, friendly, de/en), within the content above.
- Where the in-memory `email_from_hub` lives and how the user lists carry it.
- Whether the e2e run checks a mail in `MAIL_OUTBOX` (nice to have).

## Andreas's alone

- Merging both PRs; pushing the `go/v0.3.0` tag (or saying I may); the Resend key and sender on the NAS; the hub tile
  switch.
