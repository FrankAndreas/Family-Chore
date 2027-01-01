# Deploying ChoreSpec on Synology NAS (or any Docker system)

This guide explains how to deploy the Family Chore App using Docker images hosted on GitHub Container Registry (GHCR).

## Prerequisites
- A Synology NAS with "Container Manager" (Docker) installed.
- SSH access to your NAS (needed to generate keys).
- The family hub (FrankAndreas/family-hub) running on the NAS: logging in goes through it.
- If the GitHub repository is **Private**, you need a GitHub Personal Access Token (PAT) with `read:packages` scope.

## Installation

The app runs as two containers, backend and frontend; the data lives in one SQLite file, `data/chorespec.db`.

1. **Create a user for the app** (recommended). In DSM, **Control Panel → User & Group → Create** a user
   such as `chorespec`, with a random password and no application permissions. On the shared folder
   that holds the app folder (e.g. `docker`), give it **Read only** (or no access): the nightly update
   runs as root, so the app's user must not be able to change `compose.yaml` or `nas-update.sh`. It
   still writes its own folders, because it owns them. The backend container runs as this user, so
   the app's files belong to a real, unprivileged account. Look up its IDs over SSH:
   ```bash
   id chorespec    # e.g. uid=1031(chorespec) gid=100(users)
   ```
   Skip this step to run as the image's built-in user instead (999:999).
2. **Prepare the folder.** Create the app folder (e.g. `/volume1/docker/chorespec`), upload
   `docker-compose.yml` into it **renamed to `compose.yaml`** (if port 8080 is taken, put another
   one in `.env` as `PORT`). Then create the data folders, owned by the app's user:
   ```bash
   cd /volume1/docker/chorespec
   sudo mkdir -p data uploads backups
   sudo chown -R 1031:100 data uploads backups    # the IDs from step 1, or 999:999
   ```
3. **Create `.env`** with the user's IDs, the family hub and the keys, so push notifications survive updates:
   ```bash
   printf 'PUID=1031\nPGID=100\nHUB_URL=http://<NAS_IP>:8086\nHUB_PUBLIC_URL=https://home.local.<domain>\n' | sudo tee .env    # IDs from step 1
   sudo docker run --rm ghcr.io/frankandreas/family-chore-backend:latest generate-keys | sudo tee -a .env
   sudo chmod 600 .env
   ```
   Optionally add `VAPID_CLAIMS_EMAIL=mailto:you@example.com` (see `.env.example`).
4. **Start** with `sudo docker-compose up -d` (or as a Container Manager project on this folder) and
   log in as described in [Logging in](#logging-in-the-family-hub).

The folders hold everything worth keeping: `data/` (database), `uploads/` (task photos) and
`backups/` (the app's own nightly database copies).

> **Coming from an older SQLite compose file** with only a `./data` volume? Task photos and the
> app's own backups were stored inside the container and are lost on every update. Switch to the
> template above (keeping your `./data` folder and port), add the folders and `.env` from steps 1–3,
> and run `sudo docker-compose up -d`.


### Access the App
Open your browser and navigate to:
`http://<YOUR_NAS_IP>:8080` (or the `PORT` you set in `.env`).

### Logging in: the family hub
The app has no PINs of its own: the family logs in at the family hub (FrankAndreas/family-hub), which
runs on the same NAS, and opens the app at `https://chores.local.<domain>` (see
[HTTPS at Home](#https-at-home-recommended); the hub's login cookie only reaches addresses under
`local.<domain>`). In the hub's **Einstellungen → Apps**, give the chores tile the app key `chores` and
tick everyone who uses it. Names and languages come from the hub; a parent in the hub is **Admin** here,
and a child gets their game role (Contributor, Teenager, Child, ...) from a parent in **User
Management**. "Logout" logs out in the hub, and so in every family app. The **Family Dashboard** at
`/family-dashboard` still works without a login.

Someone the hub no longer gives the app is hidden with their points and history and gets no tasks,
until a parent deletes their data under **Removed in the family hub**.

**Switching an existing installation** to the hub: add `HUB_URL`, `HUB_PUBLIC_URL` and `HUB_APP_KEY` to
the backend's `environment:` in the NAS's compose file (as in the templates; a value only in `.env`
doesn't reach the container), remove `JWT_SECRET_KEY` and `COOKIE_SECURE`, set the values in `.env`,
then update. Before the first login, make sure every person exists in the hub with the same name, as a
parent if they're Admin here and as a child otherwise, and is ticked: each is linked to that hub
person at the first login, and only then, so their points stay theirs.

### The family hub's wall (optional)
The hub's screen on the wall (`/wall`) can show today's chores. Nobody is logged in there, so
the hub shows a key: put the same `WALL_KEY` (made with `openssl rand -hex 32`) into this app's `.env` and the hub's,
add `CHORES_URL=http://<NAS_IP>:8080` (this app's port) to the hub's, and restart both. The key opens only `/api/wall`:
who still has which chore today, with their colour, at home only. Empty: off.

### Mails

The backend can also send the daily reminder and the approval requests by e-mail, through [Resend](https://resend.com).
Mails do not depend on push: a person with an address gets them either way, in their language.

1. At Resend, verify a domain and make an API key.
2. In `.env`, set `RESEND_API_KEY` and `MAIL_FROM` (a sender on that domain, e.g. `Chores <chores@example.com>`); both are
   needed. `APP_PUBLIC_URL` (e.g. `https://chores.local.<domain>`) is optional: without it, mails carry no link.
3. If your `compose.yaml` is older than December 2026, bring it up to date with `scripts/deploy-nas.sh`: it passes the
   three values on and gives the backend 40 s to stop, so a mail still queued is sent (it needs 8 s and waits up to 25 s
   for mails).
4. In the family hub's **Einstellungen → Apps**, the chores tile has a "share e-mail" switch: with it on, the hub's
   address of each person is used here and shown read-only in Settings ("From the family hub"). Without it, everyone
   enters their own address in Settings.
   **Careful:** switching "share e-mail" on replaces the addresses typed in chore. People without a confirmed address
   in the hub lose theirs here (and switching it off again doesn't bring it back); confirm the addresses in the hub first.
5. Mails go only to people with the notifications switch on (Settings → "Enable notifications") and an address.
6. Apply the change with `sudo /volume1/docker/chorespec/nas-update.sh --force` (never
   `docker compose up`).
7. Check in Settings: **Send test mail** sends one to your own address (at most 5 a day). Settings says "Mails are not set up on this
   server" when the key or sender is missing.

---

## HTTPS at Home (recommended)

HTTPS is needed for the family hub's login (its cookie only reaches `*.local.<domain>`), and on plain
`http://<NAS_IP>:<port>` **push notifications don't work on phones**: browsers allow them only on HTTPS pages. Taking task
photos works either way.

The NAS's own reverse proxy fixes this; nothing is opened to the internet. You need a certificate for
a name that points to the NAS's home address, e.g. a wildcard `*.local.<domain>` from Let's Encrypt
(issued with [acme.sh](https://github.com/acmesh-official/acme.sh) and a DNS record `*.local` →
`<NAS_IP>`, "DNS only", at your DNS provider). If another app on the NAS already uses such a
certificate, reuse it and start at step 1.

1. **Reverse proxy.** DSM: **Control Panel → Login Portal → Advanced → Reverse Proxy → Create**:

   | Source | Destination |
   |---|---|
   | HTTPS, `chores.local.<domain>`, port 443, **Enable HSTS** | HTTP, `localhost`, the app's port (8080, or e.g. 8888 if you changed it) |

2. **Certificate.** **Control Panel → Security → Certificate → Settings**: pick the wildcard
   certificate for the new entry.
3. **Open** `https://chores.local.<domain>` on each phone, save it to the home screen again (replacing
   the old shortcut), and allow notifications when asked.

---

## From outside: Cloudflare Tunnel and Access (optional)

Away from home the family logs in with Cloudflare Access (an e-mail code); the app passes that login on to the
family hub, which knows each person by their **confirmed** e-mail address there. A hub cookie arriving through the
tunnel counts for nothing.

1. **Tunnel route.** **Zero Trust → Networks → Connectors → Cloudflare Tunnels** → the NAS's tunnel → **Published
   application routes → Add**: subdomain e.g. `aemtli`, your domain, path empty, service `HTTP`, URL
   `<NAS_IP>:<the app's port>` (8080, or e.g. 8888 if you changed it).
2. **Access application.** **Access controls → Applications → Create new application → Public DNS**: subdomain
   `aemtli`, your domain, path empty, with a policy that allows the family's e-mail addresses. Note its **Application
   Audience (AUD) Tag**.
3. **The hub:** add that AUD tag to `CF_AUDIENCE` in the hub's `.env` (comma-separated, next to the hub's own) and
   restart the hub; give the chores tile the outside address `https://aemtli.<domain>`, so its tile shows outside.
4. Everyone who uses it from outside needs a **confirmed** e-mail address in the hub (the one Cloudflare's code is sent
   to). Unknown addresses see "No access". Push notifications work there too (HTTPS).

"Logout" from outside ends the Cloudflare login (`/cdn-cgi/access/logout`), for every family app at once. The Family
Dashboard is behind the Access login there as well.

Never publish step 1 without step 2: the Access application is what keeps strangers out. Without it the app refuses
everyone (no Cloudflare login), but the page itself and its login screen are open to anyone.

## Updates
New versions are published as `latest` whenever a change is merged to `main` and CI passes.
Set up [Automatic Updates](#automatic-updates) to install them nightly, or update by hand:

```bash
sudo docker-compose pull
sudo docker-compose up -d
```

## Automatic Updates

`scripts/nas-update.sh` (`scripts/test-nas-update.sh` tests it with real containers of the backend and the former
Python one) backs up the database, pulls the images and, if there is a new one, installs it. Run nightly by DSM's Task
Scheduler, it:

1. backs up the database to `db-backups/` (`chorespec-<time>.sqlite.gz`) through the running backend, with SQLite's
   online-backup API, so the copy is consistent while the family uses the app. It keeps at least the newest 5 and
   everything from the last 7 days; a night without changes makes no new copy,
2. pulls the backend and frontend images; if nothing is new, it only checks that the app is healthy (the backend, and
   the frontend that leads to it) and stops,
3. keeps the running images tagged as `:previous`, stops the backend and backs up once more (so a rollback loses
   nothing), then recreates the containers and waits up to 5 minutes until the backend is healthy, logging to
   `logs/update.log`,
4. **rolls back by itself** if it doesn't get healthy: the previous images and the database from just before come back,
   also between the former Python backend and the Go one, and the script still ends with an error, so Task Scheduler's
   mail tells
   you. A run that was cut off (a power cut) is finished or undone by the next one.

The backup and the health check ask the backend itself: with `backend backup -`, or with Python in the former Python
image, so the script works with either. The compose file and `.env` are deployment-owned: it finds the compose file
by its usual names (`compose.yaml`, `docker-compose.yml`, ...) and never changes it or `.env`. It also removes dangling
(untagged) Docker images to save space, including those of other projects on the NAS. Backups and logs are readable by
root only.

### Setup
1. Copy `scripts/nas-update.sh` into the app folder (next to the compose file) and make it executable:
   ```bash
   sudo chmod +x /volume1/docker/chorespec/nas-update.sh
   ```
2. Run it once by hand and check that it ends with "Up to date" or "Update complete":
   ```bash
   sudo /volume1/docker/chorespec/nas-update.sh
   ```
3. In DSM, open **Control Panel → Task Scheduler → Create → Scheduled Task → User-defined script**:
   - **General**: any name (e.g. `ChoreSpec update`), user **root**
   - **Schedule**: daily, at a quiet time (e.g. 03:30)
   - **Task Settings**: tick **Send run details by email** and **only when the script terminates abnormally**,
     and enter the command:
     ```bash
     bash /volume1/docker/chorespec/nas-update.sh
     ```

If the GitHub repository is private, log in to the registry once **as root**, since the task runs as root:
`sudo docker login ghcr.io -u <github-user>` with a token that has `read:packages`.

### Rolling back by hand

Only needed when the script says so: its own rollback failed too, and `db-backups/UNDO-FAILED.txt` exists (until it is
deleted, the script updates nothing). Or when you simply want the previous version back. First **disable the scheduled
task**, otherwise the next night installs the same version again. The failure message names the image ids from before
the update and the database backup. The image from before is always kept as `<the image named in compose.yaml>:previous`,
e.g. `…/family-chore-backend:previous`.

```bash
cd /volume1/docker/chorespec
```

1. If the update changed the backend's image name (or was the switch from or back to Python), first put the `image`
   line of the `backend` part of `compose.yaml` back to what it was before, so compose names the image you are going back to.
2. Give the images from before the names `compose.yaml` uses. Take the ids from the message, or the `:previous` names
   (use the backend name as `compose.yaml` now says it):
   ```bash
   sudo docker tag <backend image id from the message> ghcr.io/frankandreas/family-chore-backend:latest
   sudo docker tag <frontend image id from the message> ghcr.io/frankandreas/family-chore-frontend:latest
   ```
3. Only if the message says the database must come back (the new version may have changed it; what was entered since
   is lost, but the script keeps that as `db-backups/undone-*.gz`): stop the backend, then put the named backup back
   through the backend image's `restore` command (it refuses a file that isn't a ChoreSpec database). It works for
   the former Python backend too, as they share the file. Use the PUID:PGID from `.env`:
   ```bash
   sudo docker-compose stop backend
   sudo gzip -dc db-backups/<the backup from the message> | sudo docker run --rm -i -u <PUID>:<PGID> \
       -v "$PWD/data:/app/data" -e DATABASE_URL=sqlite:///./data/chorespec.db \
       ghcr.io/frankandreas/family-chore-backend:latest restore -
   ```
4. Start, then delete the markers so the script runs again:
   ```bash
   sudo docker-compose up -d backend frontend
   sudo docker-compose restart frontend
   sudo sh -c 'rm -f db-backups/UNDO-FAILED.txt db-backups/UPDATE-*.txt'
   ```
5. Enable the scheduled task again only once the `image` line names the version you want every night.

### Deploying from your computer
To install the latest version right away, or to roll out a new `nas-update.sh` or compose file, run from a
checkout of this repository:

```bash
cp .deploy.env.example .deploy.env   # once; then set NAS_HOST and NAS_DIR in it
scripts/deploy-nas.sh
```

It shows how the NAS's `nas-update.sh` and `compose.yaml` differ from this repository's files, replaces each only after
you confirm, and runs the update. The old compose file stays beside the new one as `compose.yaml.before-<time>`.

**Keep what is special about your installation in the NAS's `.env`** (ports, folders, keys): the script never copies or
shows that file. A change made by hand in `compose.yaml` shows up in the differences as a line with `-` and is gone once
you confirm; answer `N` to keep the file as it is. `--yes` asks nothing and leaves a `compose.yaml` that differs alone;
`--force` restarts the app even without a new version, e.g. after editing `.env`.

- **SSH** must be enabled on the NAS (**Control Panel → Terminal & SNMP → Enable SSH**). Connect once by
  hand (`ssh user@<NAS_IP>`) to verify and accept the NAS's host key; the script never accepts unknown keys.
- **Password:** without further setup, ssh and sudo ask for it. To avoid typing it, set `NAS_PASS_CMD` in
  `.deploy.env` to a command that prints it, e.g. `NAS_PASS_CMD=pass show nas` for the
  [pass](https://www.passwordstore.org/) password manager. The password is piped straight to ssh and
  `sudo` and never stored, shown or logged.
- `.deploy.env` is gitignored, so your NAS address stays out of the repository.

## The backend image is Go

Since December 2026 the backend is Go (`backend/`); until then it was Python (FastAPI). It uses the same database file
(`data/chorespec.db`), the same `data/`, `uploads/` and `backups/` folders, the same environment variables and the same
frontend, and far less memory. `ghcr.io/frankandreas/family-chore-backend:latest` is the Go image now.

### The name in compose.yaml

During the trial the Go image was also published as `…/family-chore-backend-go`. That name gets no updates any more: an
installation that still names it must change the `image` line of the `backend` part of `compose.yaml` and run the script
(never `docker compose up`: it doesn't pull, and starts the image it already has):
```yaml
    image: ghcr.io/frankandreas/family-chore-backend:latest
```
```bash
sudo /volume1/docker/chorespec/nas-update.sh     # "Update complete, backend healthy"
```

The healthcheck can stay the line that fits both backends (below), or become the Go one of `docker-compose.yml`
(`test: [ "CMD", "backend", "healthcheck" ]`).

### Coming from the Python backend

An installation that still runs the Python image: **disable the scheduled task first**, then

1. Make sure the database is at Python's last schema version (Alembic `c3d4e5f6a7b8`): the last Python images bring it
   there at their start. With another version the Go backend refuses to start, and the script puts Python back.
2. Copy the current `scripts/nas-update.sh` into the app folder **before changing anything else** (or use
   `scripts/deploy-nas.sh`, which copies it and runs the update). An older script can't back up or restore a database
   through the Go image, which has no Python.
3. In `compose.yaml`, use this healthcheck test, which fits both backends, add `- GOMEMLIMIT=64MiB` under `environment`
   and `stop_grace_period: 40s` to the backend, then run `sudo /volume1/docker/chorespec/nas-update.sh --force` (still Python):
   ```yaml
         test: [ "CMD-SHELL", "backend healthcheck 2>/dev/null || python3 -c 'import urllib.request; urllib.request.urlopen(\"http://localhost:8000/\")' 2>/dev/null || exit 1" ]
   ```
4. Put `image: ghcr.io/frankandreas/family-chore-backend:latest` in the `backend` part and run the script again. If the
   backend isn't healthy within 5 minutes, the script puts Python and the database back by itself and ends with "rolled
   back to the previous version"; then put the Python image line back (see below) before enabling the task again.
5. Enable the scheduled task again, and check: logging in through the hub at home and from outside, a task with a photo
   from an iPhone (HEIC), a review with points, a reward, push, mails (if set up), memory
   (`sudo docker stats --no-stream chorespec-backend`: about 45 MiB at rest, 50-60 MiB after uploads; Python used about
   121 and 199), and the next morning `logs/update.log` ("Up to date", no "FAILED").

What differs from Python is listed under "Deliberate differences" in
[`docs/superpowers/specs/2026-12-19-go-backend-design.md`](docs/superpowers/specs/2026-12-19-go-backend-design.md). The
ones you may notice:

- **Push needs keys in `.env` as text**: Go makes none itself. If `VAPID_PRIVATE_KEY` is a path to a PEM file (the old
  keys Python generated in its container), the backend starts with push off, and Settings shows that. Make new keys as in
  Installation step 3 and set them in `.env` to get push back.
- **HEIC photos from iPhones work** (Python refused them), and photos are turned upright by their EXIF orientation.
- **The app's day is the family's day** (the time zone in Settings): the day's tasks are made at midnight, streaks
  and weekly tasks follow that date, the analytics count by it, the reminder goes out at 07:00 and the nightly backup in
  `backups/` runs at 02:00. Python counted the UTC day, so its tasks only appeared at 01:00 or 02:00 (in winter or summer)
  or at a restart.
- **Mails through Resend** (see "Mails"); Python had none.
- **Settings come from the environment only**: a `.env` file inside the image is not read (compose passes the variables).

### The way back to Python

The last Python image is kept by its digest (`main` at `4df43ba`, the last commit with Python). Python and Go share the
database file, so nothing is converted, and the photos stay in `uploads/`. Python has no mails and counts the UTC day.
Use the healthcheck test that fits both (above), put this `image` line in the `backend` part, and run
`sudo /volume1/docker/chorespec/nas-update.sh`:
```yaml
    image: ghcr.io/frankandreas/family-chore-backend@sha256:182687d26a453f7553797cd48bee510c7a141ae8124dbce3c7f2779559ec516b
```
The script backs up through the Go backend that is still running (`backend backup -`), and an unhealthy update in
either direction is rolled back by it. Disable the scheduled task while Python runs: the digest never changes, so there
are no updates to wait for.

What happens otherwise:

- **The healthcheck line is still Python's alone** (an older `compose.yaml`): the Go backend is installed and works, but
  Docker counts the container as unhealthy, because there is no Python in it. The script asks the backend itself and goes
  on; every run logs "the healthcheck in compose.yaml doesn't fit it". Swap the line, then run `nas-update.sh --force`.
- **The script is older than the Go backend**: it makes its backup with the container's Python. This one update still
  works if the Python backend is running; every later one ends with "FAILED: database backup failed, not updating" and
  installs nothing. Copy the current script.

## Troubleshooting

| Symptom (in `sudo docker-compose logs`) | Cause | Fix |
|---|---|---|
| `chorespec-backend`: *DATABASE_URL must be a SQLite URL* | The compose file comes from a Postgres setup; the app only supports SQLite since December 2026 | Use `DATABASE_URL=sqlite:///./data/chorespec.db` as in `docker-compose.yml` |
| The app keeps sending you to the family hub | The app isn't opened at `https://chores.local.<domain>`, or the hub's `COOKIE_DOMAIN` is missing | Open the app at its `local.<domain>` address; check the hub's `COOKIE_DOMAIN=local.<domain>` |
| "No access" after logging in at the hub | The chores tile in the hub has no app key `chores`, or the person isn't ticked | Fix it in the hub's **Einstellungen → Apps** |
| Email from Task Scheduler: *up to date, but the backend is stopped* | The app was stopped (by hand, or in Container Manager) | Start it with `sudo docker-compose up -d` in the app folder, or disable the task while it should stay off |
| Email from Task Scheduler: *up to date, but the backend is not healthy* | The backend keeps crashing without an update, e.g. after a change to `.env` (wrong `PUID`/`PGID`) | Check `logs/update.log`, fix the cause, then `sudo docker-compose up -d` and `sudo docker restart chorespec-frontend` |
| Email from Task Scheduler: *backend not healthy* | A new version fails to start | Check `logs/update.log` (it ends with the backend's log), then [roll back](#rolling-back-by-hand) |
