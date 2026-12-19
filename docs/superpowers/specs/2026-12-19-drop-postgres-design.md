# SQLite is the only database (drop Postgres) — short design

Approved by Andreas, 2026-12-19.

## Intent

The backend is moving to Go (next design), and every family app that already moved is SQLite-only. The NAS runs
the SQLite variant; nobody runs the Postgres one. Removing Postgres first means the Go backend, its comparison
tools and its backup/restore commands only ever deal with one database.

## Approaches

- **Delete Postgres, keep SQLite as the NAS runs it (picked).**
- Keep Postgres as an "unsupported" option: rejected, nobody uses it and Go won't support it.
- Drop it as part of the Go move: rejected, the Go-vs-Python comparison would include a database that is going away.

## Changes

- `docker-compose.sqlite.yml` becomes the only `docker-compose.yml`; the Postgres compose file is deleted.
- CI smoke test (`.github/workflows/docker-publish.yml`) runs against SQLite; no `POSTGRES_*` credentials.
- Backend: `psycopg` out of `requirements.txt`; `database.py` without the SQLite-only conditionals; startup refuses a
  `DATABASE_URL` that isn't `sqlite:///…` with a clear message. `DATABASE_URL` and its format stay, so the NAS
  `compose.yaml` and `.env` need no change. The Postgres note in `services/rewards.py` goes.
- `scripts/nas-update.sh`: the `pg_dump` branch goes.
- `.env.example` without `POSTGRES_*`; `README_DOCKER.md` describes SQLite only.
- History stays as it is: `LEARNINGS.md`, `docs/reviews`, `docs/reports`, older specs.

## Not changing

Schema, Alembic migrations, API, frontend, anything on the NAS.

## Delivery

Branch `refactor/drop-postgres` off `main`; PR `refactor!: SQLite is the only database`.
