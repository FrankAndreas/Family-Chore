# The Chore App's Backend in Go — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. In this repo each implementation task goes to the `go-porter` helper with a brief file and a report file (go-migration skill).

**Goal:** A Go backend in `backend-go/` that is a drop-in for the Python one (same API, database file, environment, folders, frontend), published as `ghcr.io/frankandreas/family-chore-backend-go`.

**Architecture:** Huma on net/http, sqlc over mattn/go-sqlite3 with one connection, slog; one Go package per API area under `backend-go/internal/`, a `cmd/backend` binary with the subcommands `serve` (default), `backup`, `restore`, `generate-keys`. Python stays untouched and is the reference.

**Tech Stack:** Go 1.27 (`golang:1.27.5-trixie`), Huma v2, sqlc, mattn/go-sqlite3, `github.com/frankandreas/family-hub/go@v0.2.0` (`hub`, `hub/fakehub`, `pictures` with libvips), `github.com/SherClockHolmes/webpush-go`, `time/tzdata`.

**Spec:** `docs/superpowers/specs/2026-12-19-go-backend-design.md`

## Global Constraints

- Drop-in: same paths, bodies, status codes and `detail` texts/codes as Python; same env vars (`DATABASE_URL`, `CORS_ORIGINS`, `HUB_URL`, `HUB_PUBLIC_URL`, `HUB_APP_KEY`, `VAPID_PRIVATE_KEY`, `VAPID_PUBLIC_KEY`, `VAPID_CLAIMS_EMAIL`, `TESTING`); same folders `data/`, `uploads/`, `backups/` relative to the working directory `/app`; port 8000.
- Database: accept exactly Alembic head `c3d4e5f6a7b8`; refuse other versions at start; fresh database = Python's schema byte-for-byte (`dump-schema.sh`) stamped with that head. Stored values byte-identical to Python's (times `YYYY-MM-DD HH:MM:SS.ffffff`, booleans 0/1).
- One SQLite connection; nothing slow (HTTP, pictures, file reads, push) inside a transaction. Writes finish when the client hangs up (detached context).
- Python tests ported 1:1: `test_foo_bar` → `TestFooBar`, same assertions; BDD scenarios (`tests/features/*.feature`) → one Go test per scenario named after it.
- Photos: JPEG, PNG, WebP, GIF, HEIC only; 10 MB limit.
- Push off (public key `""`) when keys are missing or unreadable; the start never fails over push.
- Invented test data only. Nothing installed on the laptop: all Go through `scripts/go-dev.sh` (`GO_DIR=backend-go`). `df -h /home` before image builds; stop under 3 GB; never `docker prune`; never touch containers you didn't start.
- Python backend frozen: no edits under `backend/` or `tests/` (except Task 8's e2e switch, which touches `e2e/` only).
- Stage by path, never `git add -A`/`-a`. Commit messages end with
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` and
  `Claude-Session: https://claude.ai/code/session_01NaVs8nzhNJ7e8GkLRptRp1`.
- Test command for every Go task: `GO_DIR=backend-go scripts/go-dev.sh sh -c 'test -z "$(gofmt -l .)" && go vet ./... && go test -race ./...'` → exit 0.

## Review Focus

1. A database the Python backend wrote, opened by Go and written to, then opened by Python again (and the other way round) — the contract check with data swap in Task 7 must cover every table the API writes.
2. A child uploading an iPhone HEIC photo over a slow phone connection while a parent opens the review queue — the upload must not hold the one SQLite connection while libvips works (Task 4 test with a concurrent request).
3. The 00:00, 02:00 and 07:00 jobs on a day with a DST change in Europe/Berlin (last Sunday of March/October) each run exactly once — Task 6 test for the next-run computation across both DST days.
4. A `/events` stream whose browser vanished without closing — broadcasts to the others must not block (Task 6 test with a subscriber that never reads).
5. A NAS `.env` whose `VAPID_PRIVATE_KEY` is a PEM file path from Python's old generated keys — Go starts, push off, Settings shows it (Task 6 test).

---

### Task 1: Skeleton, database, commands, CI

**Python reference:** `backend/main.py` (start-up order, `/`, CORS, `_db_path_from_url`), `backend/config.py`, `backend/database.py`, `backend/models.py`, `backend/migrations/` (head `c3d4e5f6a7b8`), `backend/seed_data.py`, `backend/init_db.py`, `backend/backup.py`, `backend/generate_keys.py`.
**Tests to port:** `tests/unit/test_config.py`, `tests/unit/test_seed_data.py`, `tests/unit/test_generate_keys.py`.

**Files:**
- Create: `scripts/go-dev.sh` (copy family-hub's; default `GO_DIR=backend-go`; dev image from `backend-go/dev.Dockerfile`, family-hub `go/dev.Dockerfile` with libvips-dev).
- Create: `backend-go/go.mod` (`module github.com/frankandreas/family-chore/backend-go`), `sqlc.yaml`, `Dockerfile` (as family-hub `backend/Dockerfile` with libvips runtime; user 999:999 like the Python image; `WORKDIR /app`; `ENV MALLOC_ARENA_MAX=2`), `dev.Dockerfile`.
- Create: `backend-go/cmd/backend/main.go` (subcommands), `internal/config`, `internal/db` (open, schema check/create/stamp, sqlc queries), `internal/startup` (seed roles, daily-reset-if-needed hook, timezone setting), `internal/backup` (app backups + the `backup`/`restore` commands), `internal/keys` (generate-keys), `internal/api` (Huma setup, CORS, `GET /`), `internal/apitest` (test server with fakehub and a temp database).
- Create: `scripts/dump-schema.sh` (from family-hub `git show 1d411b4:scripts/dump-schema.sh`, adapted).
- Modify: `.github/workflows/docker-publish.yml` — job `test-backend-go` (gofmt, vet, `go test -race`, `sqlc diff`) in the dev image; build-and-push also builds `${LOWERCASE_REPO}-backend-go` from `backend-go/Dockerfile`.

**Interfaces (produced, used by every later task):**
- `config.Settings` with the env vars above; `config.Load() (Settings, error)` refuses a non-`sqlite:///` URL with Python's message.
- `db.Open(path string) (*db.DB, error)`: one connection, WAL, `foreign_keys=ON`, version check/create; `db.DB.Tx(ctx, func(*db.Queries) error) error`.
- `api.New(deps api.Deps) http.Handler`; `api.Deps{DB, Settings, Hub *hub.Client, Clock clock.Clock, Events *events.Broker, Push push.Sender}` (Events/Push are interfaces filled in Task 6; nil-safe until then).
- `apitest.New(t) *apitest.Server` with `.As(person)`, `.Do(method, path, body)`, `.Fake *fakehub.Fake`.
- `clock.Clock` (`Now() time.Time`), so tests fix the date.

- [ ] **Step 1:** Port the three test files; add `TestSchemaMatchesPython` (fresh Go database's `dump-schema.sh` output equals one made by Python's start-up — generate the Python one in the test's fixture file `internal/db/testdata/python-schema.sql` once with `./venv/bin/python` on an empty temp database, commit it), `TestRefusesOtherAlembicVersion` (older `3994ea1ef68c` and unknown `ffffffffffff` → start error naming the version), `TestStampsTablesWithoutVersion`, `TestBackupRestoreRoundTrip`, `TestRestoreRefusesForeignFile` (non-SQLite file, SQLite without `alembic_version`, other version).
- [ ] **Step 2:** Run the test command → FAIL (nothing implemented).
- [ ] **Step 3:** Implement the files above.
- [ ] **Step 4:** Test command → PASS. `docker build -f backend-go/Dockerfile backend-go` succeeds (after `df -h /home`).
- [ ] **Step 5:** Commit `feat(go): skeleton, database, backup and key commands`.

### Task 2: Logins, users, roles

**Python reference:** `backend/dependencies.py`, `backend/hub.py`, `backend/hub_people.py`, `backend/routers/users.py`, `backend/routers/roles.py`, `backend/services/users.py`, the users/roles parts of `backend/crud.py`, `backend/schemas.py`.
**Tests to port:** `tests/unit/test_hub_login.py` (43), `tests/test_family_claim.py`, `tests/unit/test_router_users.py`, `tests/unit/test_users_edit_delete.py`, `tests/unit/test_crud_user.py`, `tests/unit/test_themes.py`, `tests/unit/test_family_theme.py` (the theme endpoints live in system; port them here with `GET/PUT /settings/theme/family`), `tests/step_defs/test_user_management.py` + `tests/features/user_management.feature`.

**Files:** `internal/auth` (session from cookie/Access token via hub client, CSRF `403 csrf`, `X-Hub-Renew` at most daily, `RequireUser`, `RequireAdmin`, `RequireSelfOrAdmin`), `internal/people` (hub people sync, link at first login, removed people), `internal/users`, `internal/roles`, `internal/themes`.
**Interfaces (produced):** `auth.User(ctx) *db.User`, Huma middlewares `auth.Middleware`, `auth.AdminOnly`; `users.Register(api huma.API, deps)` (each area exposes `Register`).

- [ ] Port tests → run → FAIL → implement → PASS → commit `feat(go): logins, users and roles`.
- [ ] Then a `migration-reviewer` run on this task (logins and people data); fix its Critical/Important findings with a failing test first.

### Task 3: Tasks and the daily schedule

**Python reference:** `backend/routers/tasks.py` (without upload), `backend/routers/system.py` (`/tasks/export`, `/tasks/import`, `/daily-reset/`, language settings), `backend/services/tasks.py`, `scheduler.py`, `points_policy.py`, `streak_tracker.py`, task parts of `crud.py`.
**Tests to port:** `test_crud.py`, `test_router_tasks.py`, `test_crud_tasks.py`, `test_crud_scheduler.py`, `test_task_review.py`, `test_import_tasks.py`, `test_points_policy.py`, `test_streak_tracker.py`, `test_router_system.py`, `test_crud_system.py`, step defs + features `task_creation`, `recurring_tasks`, `role_multipliers`.

**Files:** `internal/tasks`, `internal/schedule` (generate instances, `ResetIfNeeded(ctx, q, now) (int, error)` used by start-up and the midnight job), `internal/points`, `internal/streaks`, `internal/system`.
**Interfaces:** consumes `auth`, `apitest`; produces `schedule.ResetIfNeeded`, `tasks.Complete(...)` hooks that later call `events.Broker.Publish` and `push.Sender` (nil-safe until Task 6).

- [ ] Port → FAIL → implement → PASS → commit `feat(go): tasks, review and daily schedule`.

### Task 4: Photos

**Python reference:** `backend/routers/tasks.py` (`upload-photo`, thumbnailing, 10 MB, refusals), `backend/main.py` (`GET /uploads/{filename}`), `backend/rate_limiter.py` (`20/minute` per client IP, off when `TESTING=True`).
**Tests to port:** the upload/photo parts of `test_router_tasks.py` and `test_task_review.py`, plus new: `TestUploadAcceptsHEIC`, `TestUploadRefusesBMP` (same status/`detail` as Python's "Cannot process image…" refusal), `TestUploadOverTenMB` (413 + Python's text), `TestUploadRateLimit` (21st in a minute → 429), `TestUploadDoesNotHoldDatabase` (Review Focus 2: a slow upload body; a concurrent `GET /tasks/review-queue` answers meanwhile), `TestUploadsServedOnlyWithLogin`, `TestUploadsPathTraversal`.

**Files:** `internal/photos` (pictures `Options{Formats: JPEG, PNG, WebP, GIF, HEIC}`, file naming as Python, `uploads/`), `internal/memtrim` (copy brightville's), `internal/ratelimit`.

- [ ] Port/write → FAIL → implement → PASS → commit `feat(go): photo uploads`.
- [ ] Then a `migration-reviewer` run (files and uploads).

### Task 5: Rewards, transactions, gamification, analytics

**Python reference:** `backend/routers/rewards.py`, `transactions.py`, `analytics.py`, `backend/services/rewards.py`, `transaction_service.py`, `gamification.py`, the matching `crud.py` parts. Analytics' `func.date(...)` groupings must give Python's dates (SQLite `date()` on the stored text).
**Tests to port:** `test_crud_rewards.py`, `test_router_rewards.py`, `test_transactions.py`, `test_crud_transactions.py`, `test_router_transactions.py`, `test_transaction_service.py`, `test_gamification.py`, `test_analytics.py`, step defs + features `goal_tracking`, `split_redemption`.

**Files:** `internal/rewards`, `internal/transactions`, `internal/gamification`, `internal/analytics`.

- [ ] Port → FAIL → implement → PASS → commit `feat(go): rewards, transactions and analytics`.

### Task 6: Notifications, push, live events, scheduled jobs, Settings page

**Python reference:** `backend/routers/notifications.py`, `backend/services/notifications.py`, `backend/notifications_service.py`, `backend/events.py`, `backend/main.py` (`/events`, the two jobs, `/backups/run`), `frontend/src/pages/SettingsPage.tsx`, `frontend/src/context/NotificationContext.tsx` (push subscribe).
**Tests to port:** `tests/test_notifications.py`; new: `TestVapidKeyEmptyWithoutKeys`, `TestVapidKeyEmptyForPEMPath` (Review Focus 5), `TestPushDeletesGoneSubscription` (410), `TestEventsConnectedThenPing` (fake clock), `TestSlowSubscriberDoesNotBlock` (Review Focus 4), `TestNextRunAcrossDST` (Review Focus 3: 2027-03-28 and 2027-10-31, Europe/Berlin, 00:00, 02:00 and 07:00 each once), `TestMidnightJobCreatesTasksWithoutPush`, `TestReminderAt0700PushesStillPending` (a task completed before 07:00 gets no reminder), `TestBackupsRunAdminOnly`; frontend: `SettingsPage` test — with `public_key: ""` the push button is disabled and the "not set up" line shows (en + de strings).

**Files:** `internal/notifications`, `internal/push` (webpush-go, `Sender` interface, key parsing: base64url raw only), `internal/events` (`Broker`, non-blocking fan-out with a buffer per subscriber, drop + close on full), `internal/jobs` (next-run loop in the `default_timezone`), wire Task 3's hooks; `frontend/src/pages/SettingsPage.tsx`, `frontend/src/locales/en.json`, `de.json`, a test beside the page.

- [ ] Port/write → FAIL → implement → PASS (Go test command, plus `cd frontend && npm test && npx tsc -b && npm run lint`) → commit `feat(go): notifications, push, live events and nightly jobs`.

### Task 7: Proof against Python (`migration-verifier`)

- [ ] Bring the tools: `test-parity.sh`, `contract-check.sh`, `contract_session.py`, `measure-memory.sh` from family-hub `git show 1d411b4:scripts/<f>`; `compare-api-types.sh`, `api-types.sh` from family-inventory `9f96093`. Adapt names, port 8000, paths.
- [ ] Run: test parity (every Python test has its Go twin), contract check with data swap both ways (Review Focus 1), API types against `frontend/src/types.ts`/`api.ts`, memory at rest and 30 s after 10 photo uploads (HEIC and JPEG) — targets ≤ 20 MiB at rest, ≤ 40 MiB after.
- [ ] Every difference is fixed or added to the spec's "Deliberate differences" (with Andreas's approval only if it changes what the page sends or what is stored). Commit `test(go): proof against Python`.

### Task 8: The switch files

**Files:**
- Replace `scripts/nas-update.sh` with brightville's (`git -C ~/work/brightville show 7d6810a:scripts/nas-update.sh`) adapted: app names `chorespec-*`, `DATABASE_URL` path `data/chorespec.db`, backup via the running backend (`backend backup -`) for Go and the existing Python snippet for Python, health URL `http://localhost:8000/`; add `scripts/test-nas-update.sh` from the same commit, adapted.
- `docker-compose.yml`: healthcheck that works for both images (family-hub `README_DOCKER.md`, "Coming from the Python backend", step 1, port 8000), `GOMEMLIMIT=64MiB`.
- `e2e/playwright.config.ts`: `E2E_BACKEND=go|python` (Go: run the `backend-go` binary built by `go-dev.sh` / CI); `.github/workflows/docker-publish.yml`: the browser tests run twice (Python and Go) until the cleanup.
- `README_DOCKER.md`: "Trying the Go backend" — the cautious NAS steps from the go-migration skill (deploy-nas.sh path and manual path), the checklist (login at home and from outside, complete a task with an iPhone photo, review, redeem a reward, push, memory with `sudo docker stats --no-stream chorespec-backend`, next morning's `logs/update.log`), the way back.
- [ ] `bash scripts/test-nas-update.sh` → PASS; e2e with `E2E_BACKEND=go` and `=python` → PASS. Commit `feat(go): switch files for the NAS`.

### Finish

- [ ] `migration-reviewer` on the whole branch; fix Critical/Important with a failing test first.
- [ ] Push `feat/go-backend`, open PR `feat: Go backend (drop-in for the Python one)`, watch CI.
- [ ] Andreas's: merge, make `family-chore-backend-go` public, the NAS switch; later the cleanup (Go becomes `backend/`, Python deleted, Go's own migrations, then Resend).
