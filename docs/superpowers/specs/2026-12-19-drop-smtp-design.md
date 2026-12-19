# No more SMTP — short design

Approved by Andreas, 2026-12-19.

## Intent

SMTP was never set up on the NAS, so every "email" only went to the log. Mails in the family apps go through Resend
(the hub, family-job-tracking). Order agreed: remove SMTP now (Python), port the backend to Go without mail, then add
Resend to the Go backend as a new feature (the hub can share a person's e-mail address with apps; check how
family-job-tracking uses it then).

## Approaches

- **Remove SMTP now, Resend after the Go switch (picked):** deletes code only; the Go port has one part less.
- Resend in Python first: rejected, written twice within weeks, and the Go comparison would have to match brand-new code.
- Resend during the Go port: rejected, the port must be a drop-in for parity checks.

## Changes

- `notifications_service.py`: `send_email_sync`, `send_email_background`, `smtplib` and the SMTP constants go.
- Call sites: midnight job (`main.py`), photo approval (`routers/tasks.py`), manual daily reset (`routers/system.py`)
  stop sending mail. The manual reset's reply loses "Queued N emails" (the frontend doesn't show it); it sent only
  mail, so it now notifies nobody — as in practice today.
- **Push no longer needs an e-mail address** (Andreas's decision): `get_users_with_pending_daily_tasks` and
  `get_notifiable_admins` pick active people with notifications on, with or without an address.
- Settings `SMTP_*`, `DEFAULT_FROM_EMAIL` out of `config.py`, `docker-compose.yml`, `.env.example`,
  `README_DOCKER.md`, `docs/guides/design-conventions.md`, `docs/master-spec.md`.

## Not changing

The e-mail field (Settings page, API, database column) stays, for Resend later. Schema, migrations, push delivery.
