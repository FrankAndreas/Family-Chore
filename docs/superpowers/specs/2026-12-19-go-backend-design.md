# The chore app's backend in Go — design

Status: draft for Andreas's approval, 2026-12-19. Builder check done.

## Why

The NAS has 1.75 GB of RAM and swaps. Every family app that moved its backend from Python to Go dropped to a fraction
of the memory (inventory 76 → 9 MiB, hub ~100 → 22 MiB, brightville ~58 → 12.5 MiB at rest). The chore app is next.
In the long run only Go is needed (Andreas); Python stays only as the reference and the way back until the NAS has
run Go.

Groundwork already merged: Postgres removed (PR #131), SMTP removed and push no longer tied to an e-mail address
(PR #132).

## Goals

- A **drop-in** Go backend: the same API (paths, bodies, status codes, `detail` codes), the same SQLite file and
  schema, the same environment variables, the same `data/`, `uploads/`, `backups/` folders, the same frontend.
- Python and Go can take turns on the same database during the NAS trial; nothing is converted either way.
- Every Python test ported 1:1 (`test_foo_bar` → `TestFooBar`, same assertions), BDD scenarios included.
- Memory (my call, from the earlier moves): **≤ 20 MiB at rest** and **≤ 40 MiB 30 s after a photo upload**
  (brightville: 12.5 at rest, 20–31 after uploads). Above that, tune (memtrim, libvips cache) before the PR.

## Non-goals and anti-goals

- No API cleanups, no new features, no frontend changes except the push one below.
- **No mail.** Resend comes after the switch, as a new feature (agreed order; see memory/plan of 2026-12-19).
- Anti-goal: anything that closes the way back to Python before Andreas has seen Go run on the NAS.
- Anti-goal: tests against real data. Invented data only; the repo is public.

## Constraints

- Feature freeze on the Python backend from this design's approval until the NAS switch.
- Nothing installed on the laptop: Go runs in Docker through `scripts/go-dev.sh` (copied from family-hub,
  `GO_DIR=backend-go`). Check `df -h /home` before building images; stop under 3 GB. Never `docker prune`.
- Merging, the NAS, package visibility and deleting packages are Andreas's alone.

## Approaches

1. **A Go port next to Python, switched by image (picked).** The path of the four earlier moves: `backend-go/`, its
   own image `ghcr.io/frankandreas/family-chore-backend-go`, switched (and switched back) by the image line on the NAS.
2. *A rewrite with API cleanups:* rejected, it breaks the drop-in and the way back, and the frontend would change.
3. *Tuning Python:* rejected, the earlier moves showed the gain is in the runtime, not the settings.

## How (decided)

**Stack and layout.** As in family-inventory's `backend/`: Huma on net/http, sqlc, mattn/go-sqlite3, slog. One
SQLite connection (nothing slow inside a transaction: no HTTP, pictures or file reads). Image tag scheme and CI job
beside the Python ones.

**Database version.** Python tracks the schema with Alembic (`alembic_version`, today's head `c3d4e5f6a7b8`).
During the trial Go keeps that: at start it reads `alembic_version`, accepts exactly `c3d4e5f6a7b8`, and refuses to
start on any other value (older: "start the Python backend once to migrate"; unknown/newer: refuse). A database
without tables is created with Python's schema byte-for-byte (checked with `dump-schema.sh`) and stamped
`c3d4e5f6a7b8`. Python's "tables but no `alembic_version`" path (stamp head) is ported too. Stored values match what
Python writes (times as `YYYY-MM-DD HH:MM:SS.ffffff`, booleans 0/1). Per Andreas, only Go is needed later: after the
cleanup (Python deleted) Go moves to its own numbered migrations — not part of this work.

**Start-up**, in Python's order: open and check/create the schema; seed the roles (`seed_data`); the "daily reset if
not done today"; read `default_timezone` from system settings (default `Europe/Berlin`, created if missing). Time zone
database embedded (`time/tzdata`). A broken step logs and continues where Python does.

**Scheduler.** Three jobs, all in the `default_timezone`: the daily reset (the day's tasks) at **00:00** (Andreas,
after the first port ran it at 00:00 UTC). The app's day is the family's day: the app's clock tells the time in
`default_timezone`, so due dates, weekly days, streaks, the recurring cooldown and the reset record all take that date
(Python's day was the UTC day, so its local-midnight job found the UTC date unchanged and never created anything: tasks
only appeared at a restart or by the parent's "Daily reset" button). Times stored as instants (`completed_at`,
transactions) stay UTC; the analytics group them by the family's date (in Go, since SQLite knows no time zones); **07:00 push reminders** (people with
notifications on and a daily task still pending; Andreas: at midnight they reached everyone asleep); 02:00 backup. No library needed: a small loop computing the next run.

**Logins.** The hub client from `github.com/frankandreas/family-hub/go@v0.2.0`, with this app's own rules ported with
their refusal tests: the CSRF header check (`403 csrf`), the `X-Hub-Renew` renewal (at most once a day), the
"removed in the hub" handling, linking a hub person at first login, Admin = hub parent. `migration-reviewer` after
this task.

**Photos.** Upload with the shared `pictures` module (libvips) instead of Pillow: **JPEG, PNG, WebP, GIF and HEIC** (Andreas: iPhone photos now work; BMP/TIFF, which Pillow took, are
refused), same 10 MB limit, the same status codes and `detail` texts for the other refusals,
same file naming and the `uploads/` folder; `20/minute` per client as slowapi does; `GET /uploads/{filename}` only
with a login and only inside `uploads/`. Memory trim after each upload (brightville's `memtrim`, `MALLOC_ARENA_MAX=2`).
The stored picture is not byte-identical to Pillow's (accepted difference); its size and format rules are.

**Live updates.** `GET /events` as Python: `connected` first, `ping` every 30 s, the same event types and payloads,
`X-Accel-Buffering: no`. Closing a stream never blocks a broadcast.

**Push.** `webpush-go` with the keys from `VAPID_PRIVATE_KEY`/`VAPID_PUBLIC_KEY` (the base64url format
`generate_keys` prints, which the NAS uses). A subscription the push service answers 404/410 for is deleted, as now.
**Without keys, push is off** (Andreas). The same when a key is set but can't be read, e.g. a PEM file path left
from Python's old generated keys (my call: the Go start never fails over push; an error is logged): Go does not generate keys (Python's generated keys were lost on every update
anyway); `GET /notifications/push/vapid-public-key` answers `{"public_key": ""}`, and the **Settings page** shows push
as not available, with the switch/button disabled and a line saying push isn't set up on this server. That frontend
change works with both backends (Python always has a key). `generate_keys` becomes a Go command
(`backend generate-keys`), so the README's key step keeps working on the Go image.

**Backups.** The app's own: the 02:00 job and `POST /backups/run` (Admin), `chorespec_mvp_<UTC stamp>.db` in
`backups/`, 7-day clean-up — as Python (there is no listing endpoint). Plus two commands for the update script and a manual
rollback, because the Go image has no Python: `backend backup <path|->` (VACUUM INTO + `quick_check`) and
`backend restore <path|->` (refuses a file that isn't this app's database or has another Alembic version).

**The switch.**
- `scripts/nas-update.sh` today runs Python inside the container to back up: adapt brightville's update script
  (`7d6810a`, with the PR 89 fix for a backend that restarts mid-backup) and its `test-nas-update.sh`, so it backs up
  and rolls back with either backend and can switch both ways.
- Compose healthcheck: one line that works for both images; `GOMEMLIMIT=64MiB`.
- The browser tests can start either backend (`E2E_BACKEND=go|python`); CI runs them against **both** until the
  cleanup (my call: the Python run is the only automated check that the way back still works).
- `README_DOCKER.md`: "Trying the Go backend" with the checklist, the way back, and the healthcheck line.

## Tasks

1. Skeleton: module, config, database open/create/version check, seed, start-up order, health (`GET /`), backup and
   restore commands, `generate-keys`, Dockerfile, CI job.
2. Logins and users/roles: hub client, CSRF, renewal, removed people, users and roles routes, family theme.
   → `migration-reviewer`.
3. Tasks: tasks, instances, export/import (`/tasks/export`, `/tasks/import`), scheduler service, daily reset, review/approval, points policy, streaks.
4. Photos: upload, rate limit, serving, memtrim. → `migration-reviewer`.
5. Rewards, transactions, gamification, analytics.
6. System, notifications, push (incl. the Settings page change), live events, the two scheduled jobs, app backups.
7. Proof against Python (`migration-verifier`): test parity, contract check with data swap, API types, memory incl.
   uploads and 30 s after.
8. The switch files above. → `migration-reviewer` on the whole branch before the PR.

Each implementation task goes to a `go-porter` with its own brief. One PR at the end (as brightville).

## Deliberate differences (expected; the proof against Python adds to this list)

- Start refused on an unknown schema version or a broken `default_timezone`.
- Settings come from the environment only: no `.env` file in the working directory is read (the image has none;
  compose passes the variables), and the names are case-sensitive.
- No generated push keys; without keys, or with a key Go can't read, push is off (and shown so).
- Strict JSON types (no `"5"` for 5, no `1` for true) — after checking the frontend never sends such values.
- Odd bodies give 422 where Python gave 500/400; 422 texts differ (status and `detail` codes the same).
- Stored photos are produced by libvips, not Pillow.
- The daily reminder push goes out at 07:00 local, not with the reset (Andreas). The app's day is the family's day,
  not the UTC day: the day's tasks are created at local midnight, which Python's job never managed (see Scheduler).
  Back on Python, the stored reset date can be a day ahead of Python's UTC date for an hour or two after midnight;
  Python then only waits for its own date to catch up.
- Analytics (week, heatmap, summary, a heatmap cell's tasks) count by the family's day, not the UTC day. A cell's date
  is read as a day, so `2026-1-5` finds that day's tasks (Python matched the text and found none). On a tie the top
  performer is the first nickname alphabetically.
- Mails (daily reminder, approval requests, test mail; Resend) exist in Go only: Python has no mails, and answers 404 on
  `/notifications/mail/*`, which the Settings page shows as "not set up".
- A push subscription is deleted only when the push service answers 404 or 410; Python deleted it after any push
  error, also a passing one.
- Uploads: a request body that stalls is cut off after 2 minutes with 408; only the first `file` part of a form is
  used; `/uploads/` paths that are a folder or contain NUL give 404 (Python 500); served files carry no ETag.
- Photo formats: HEIC is accepted (Python refused it); BMP, TIFF and other rare Pillow formats are refused.
- A hub colour `""` is stored as NULL (hub client v0.2.0).
- Logins: a person the hub no longer lets in, hidden by a refresh during a request, gets 403 `no_access` for that
  request; Admin routes need both the row (Admin role) and the hub (parent), so a freshly promoted parent may wait up to
  a minute for the next refresh.
- Deleting a person (after "Removed in the family hub") works: Go deletes their transactions, task instances,
  notifications and push subscriptions in one transaction, and other people's transactions that pointed at the
  person's task instances keep their points but lose the link. Python meant the same but failed with 500 for anyone
  who had ever earned points.
- The penalty push after `POST /users/{id}/penalize` is sent in the background, after the answer.
- The daily reset, completing a task and redeeming a reward (with its notifications) each run in one transaction
  (Python committed in steps), so a failure
  leaves nothing half done.
- A split redemption that names one person twice is refused (400 "User N is listed more than once"); Python checked
  each part alone against the balance, so the person could end below zero. The page names everyone once.
- An e-mail address typed with a punycode domain (`xn--…`) is stored as typed; Python stored its Unicode form. Both
  reach the same mailbox.
- Found by the proof against Python (Task 7), all accepted:
  - Photos are turned the right way up by their EXIF orientation; Python stored them unturned.
  - Push messages wait 24 h (TTL 86400) for a phone that is offline; Python's TTL 0 dropped them.
  - Event JSON keeps Go's key order and does not escape non-ASCII letters; the values are the same.
  - 204 answers carry no `Content-Type`; there is no `Vary: Origin`, and a CORS preflight lists Go's methods.
  - Whole numbers in decimal fields are written `1`, not `1.0`; JavaScript reads the same value.
  - Trailing-slash redirects are the same 307 with the same `Location`, but with a short HTML body.
  - `HEAD /` and `HEAD /events` answer 200 (Python 405).
  - `/docs` and `/openapi.json` are Huma's; `/redoc` does not exist.
  - A query parameter given twice: Go takes the first value, Python the last.
  - `/uploads/..` and `/uploads/.` redirect (307) instead of 400 `Invalid filename`.
  - E-mail edge cases differ: a domain label of 64 letters is accepted, a non-ASCII local part is refused.
  - A database with tables but no `alembic_version` (and no `users`) is refused; Python migrated it.
  - A JSON body over 1 MiB gets 413; Python had no limit. The page never sends one that large.
- Memory: the targets (≤ 20 MiB at rest, ≤ 40 MiB 30 s after uploads) are measured as the process's own
  (anonymous) memory: 9.7 and 15.6–20.2 MiB. `docker stats` also counts the binary and the libvips/libheif
  libraries mapped from files and shows about 45 MiB at rest and 53–57 MiB after (Python: 121 and 199 MiB).

## Left to the builder

Package layout inside `backend-go/`, how sqlc queries are split, naming, the porters' briefs.

## Andreas's alone

Approving this design and the plan, merging, making `backend-go` public, everything on the NAS.
