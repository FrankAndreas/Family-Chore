# SQLite Is the Only Database — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove every trace of Postgres from code, compose, CI, scripts and deploy docs, leaving SQLite exactly as the NAS runs it.

**Architecture:** The backend refuses a non-SQLite `DATABASE_URL` at settings load; the SQLite compose file becomes the only `docker-compose.yml` and the CI smoke test uses it; `nas-update.sh` and `README_DOCKER.md` lose their Postgres paths.

**Tech Stack:** Python 3 / FastAPI / SQLAlchemy / pydantic-settings, Docker Compose, GitHub Actions, bash.

**Spec:** `docs/superpowers/specs/2026-12-19-drop-postgres-design.md`

## Global Constraints

- `DATABASE_URL` keeps its name and `sqlite:///…` format; the NAS `compose.yaml` and `.env` must work unchanged.
- No schema, migration, API or frontend change.
- History stays: don't edit `LEARNINGS.md`, `docs/reviews`, `docs/reports`, `docs/archive`, older specs.
- Python only from `./venv` (system Python is PEP 668 managed). Tests: `PYTHONPATH=. TESTING=True ./venv/bin/pytest tests/ -q --no-cov`.
- Stage by path (`git add <files>`), never `git add -A`. Commit messages end with
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. The NAS URL `sqlite:///./data/chorespec.db` (relative) and an absolute `sqlite:////app/data/x.db` must load — Task 1 tests both.
2. A leftover `postgresql://…` in someone's `.env` must stop startup with a message naming `DATABASE_URL` and SQLite, not fail later inside SQLAlchemy — Task 1 test.
3. The CI smoke test must start with bind-mounted `./data ./uploads ./backups` owned by the user the backend runs as, or SQLite can't create the file — Task 2 runs the backend as the runner's uid.
4. `nas-update.sh` with a non-SQLite URL keeps its "no database to back up" path (the backend won't start anyway) — Task 3 keeps the `*)` case.
5. The README's rollback section must still restore SQLite correctly after the Postgres lines go — Task 3 checks the remaining commands are untouched.

---

### Task 1: Backend accepts only SQLite

**Files:**
- Modify: `backend/config.py` (validator on `DATABASE_URL`)
- Modify: `backend/database.py` (drop the `startswith("sqlite")` conditionals; always `check_same_thread=False` and the `foreign_keys=ON` pragma)
- Modify: `backend/main.py:96-103` (`_db_path_from_url`: keep; its non-SQLite fallback can no longer happen, leave behaviour as is)
- Modify: `backend/services/rewards.py:78-81` (drop the "When migrating to Postgres…" sentences; keep the SQLite note)
- Modify: `backend/requirements.txt` (remove `psycopg[binary]>=3.3.10`)
- Test: `tests/unit/test_config.py` (new)

**Interfaces:**
- Produces: `Settings(DATABASE_URL=...)` raises `pydantic.ValidationError` for any value not starting with `sqlite:///`; message contains `DATABASE_URL` and `SQLite`.

- [ ] **Step 1: Write the failing tests** in `tests/unit/test_config.py`:

```python
import pytest
from pydantic import ValidationError
from backend.config import Settings

@pytest.mark.parametrize("url", ["sqlite:///./data/chorespec.db", "sqlite:////app/data/chorespec.db", "sqlite:///:memory:"])
def test_sqlite_urls_are_accepted(url):
    assert Settings(DATABASE_URL=url).DATABASE_URL == url

@pytest.mark.parametrize("url", ["postgresql://u:p@db:5432/chorespec", "postgres://x", "mysql://x", ""])
def test_other_databases_are_refused(url):
    with pytest.raises(ValidationError, match=r"(?s)DATABASE_URL.*SQLite"):
        Settings(DATABASE_URL=url)
```

- [ ] **Step 2: Run, expect the refusal tests to FAIL** (no validator yet):
  `PYTHONPATH=. TESTING=True ./venv/bin/pytest tests/unit/test_config.py -q --no-cov`

- [ ] **Step 3: Add `@field_validator("DATABASE_URL")` to `Settings`.** Message: `"DATABASE_URL must be a SQLite URL (sqlite:///path/to/file.db); this app no longer supports other databases"`. Then the `database.py`, `rewards.py` and `requirements.txt` edits listed above.

- [ ] **Step 4: Run the whole suite, expect PASS:** `PYTHONPATH=. TESTING=True ./venv/bin/pytest tests/ -q --no-cov`

- [ ] **Step 5: Commit**

```bash
git add backend/config.py backend/database.py backend/services/rewards.py backend/requirements.txt tests/unit/test_config.py
git commit -m "refactor!: the backend accepts only a SQLite database"
```

### Task 2: One compose file, CI smoke test on SQLite

**Files:**
- Delete: `docker-compose.yml` (Postgres), then `git mv docker-compose.sqlite.yml docker-compose.yml`
- Modify: `docker-compose.yml` — header comment drops "instead of Postgres"/"variant"; add `build:` to both services (backend: `context: .`, `dockerfile: backend/Dockerfile`; frontend: `context: ./frontend`, `dockerfile: Dockerfile`) so `docker compose up --build` works in CI. Image names, user, volumes, env, healthcheck unchanged.
- Modify: `.github/workflows/docker-publish.yml` "Build and Smoke Test" — remove the `POSTGRES_*` exports; before `up`: `mkdir -p data uploads backups` and `export PUID=$(id -u) PGID=$(id -g)`.
- Modify: `.env.example` — remove the PostgreSQL block (lines 4–9); anything else that names Postgres.
- Modify: `.deploy.env.example`, `frontend/nginx.conf` — only if their mention is of the Postgres setup (check with `grep -n -i postgres`); a mention of `docker-compose.sqlite.yml` becomes `docker-compose.yml`.

- [ ] **Step 1: Make the changes above.**
- [ ] **Step 2: Verify the compose file parses:** `docker compose -f docker-compose.yml config -q` → exit 0, no output. (Check `df -h /home` first; don't build images locally — CI builds them.)
- [ ] **Step 3: Verify nothing outside history names Postgres or the old file:**
  `grep -rn -i "postgres\|psycopg\|docker-compose.sqlite" --exclude-dir={node_modules,venv,htmlcov,.git,archive,reviews,reports} . | grep -v -e LEARNINGS.md -e docs/superpowers -e README_DOCKER.md -e scripts/nas-update.sh` → no output (README and script are Task 3).
- [ ] **Step 4: Commit**

```bash
git add docker-compose.yml docker-compose.sqlite.yml .github/workflows/docker-publish.yml .env.example  # plus any file changed in the last bullet
git commit -m "refactor!: one compose file, SQLite; CI smoke test runs it"
```

### Task 3: Update script and deploy guide without Postgres

**Files:**
- Modify: `scripts/nas-update.sh` — delete `backup_postgres()` and the `postgres*)` case; the comment above the backup says SQLite only; the "no database" log line drops "or the db container is not running". Keep the `sqlite:///*)` and `*)` cases exactly.
- Modify: `README_DOCKER.md` — delete "Choose a Setup", "Fresh Installation (Postgres)", "Upgrading an Existing Installation" and its "replace the old default database password" part, the Postgres restore lines in "Rolling back an update", the `chorespec-postgres` troubleshooting row. "SQLite Setup" becomes "Installation" (first section after Prerequisites, file name `docker-compose.yml`); "Logging in: the family hub" and "Access the App" move under it. Fix internal links (`#sqlite-setup` etc.). Every SQLite command stays word for word.

- [ ] **Step 1: Make the changes above.**
- [ ] **Step 2: Syntax check:** `bash -n scripts/nas-update.sh` → exit 0.
- [ ] **Step 3: No Postgres left, links resolve:** `grep -n -i "postgres\|pg_dump\|psql\|docker-compose.sqlite" README_DOCKER.md scripts/nas-update.sh` → no output; every `](#anchor)` in README_DOCKER.md matches a heading.
- [ ] **Step 4: Commit**

```bash
git add scripts/nas-update.sh README_DOCKER.md
git commit -m "docs: the deploy guide and update script are SQLite only"
```

### Finish

- [ ] Full suite green; push `refactor/drop-postgres`; open PR `refactor!: SQLite is the only database`; watch CI (the smoke test is the proof of Task 2).
