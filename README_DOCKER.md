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
   `docker-compose.yml` into it **renamed to `compose.yaml`**, and change the port in it if 8080
   is taken. Then create the data folders, owned by the app's user:
   ```bash
   cd /volume1/docker/chorespec
   sudo mkdir -p data uploads backups
   sudo chown -R 1031:100 data uploads backups    # the IDs from step 1, or 999:999
   ```
3. **Create `.env`** with the user's IDs, the family hub and the keys, so push notifications survive updates:
   ```bash
   printf 'PUID=1031\nPGID=100\nHUB_URL=http://<NAS_IP>:8086\nHUB_PUBLIC_URL=https://home.local.<domain>\n' | sudo tee .env    # IDs from step 1
   sudo docker run --rm ghcr.io/frankandreas/family-chore-backend:latest python -m backend.generate_keys | sudo tee -a .env
   sudo chmod 600 .env
   ```
   Optionally add `VAPID_CLAIMS_EMAIL=mailto:you@example.com` and the SMTP settings (see `.env.example`).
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
`http://<YOUR_NAS_IP>:8080` (or the port you set in `compose.yaml`).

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

`scripts/nas-update.sh` checks for new app images and installs them. Run nightly by DSM's Task Scheduler, it:

1. pulls the backend and frontend images; if nothing is new, it only checks that the backend is healthy
   and stops,
2. backs up the database to `db-backups/` with SQLite's online-backup API
   (keeps at least the newest 5 and everything from the last 7 days; the backend runs migrations on start),
3. keeps the running images tagged as `:previous` for [rolling back](#rolling-back-an-update),
4. restarts the app and waits until the backend is healthy, logging to `logs/update.log`.

It finds the compose file by its usual names (`compose.yaml`, `docker-compose.yml`, ...) and never changes
it, `.env` or the database container. It also removes dangling
(untagged) Docker images to save space, including those of other projects on the NAS.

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

### Rolling back an update
If a new version misbehaves, go back to the previous one. First **disable the scheduled task**,
otherwise the next night installs the same version again. Then, in the app folder:

```bash
cd /volume1/docker/chorespec
# 1. Point latest at the previous images (frontend only if it was updated; see logs/update.log)
sudo docker tag ghcr.io/frankandreas/family-chore-backend:previous ghcr.io/frankandreas/family-chore-backend:latest
sudo docker tag ghcr.io/frankandreas/family-chore-frontend:previous ghcr.io/frankandreas/family-chore-frontend:latest

# 2. Restore the database from the backup taken right before the update
#    (the new version may have migrated it). Changes made since the update are lost.
sudo docker stop chorespec-backend
#    The backup is unpacked next to the database and replaces it only if it is whole: after an
#    error from gunzip the database is as it was; take an older backup then. Files that a killed
#    container left beside the database go too: SQLite would apply them to the restored one.
sudo sh -c 'cp -p data/chorespec.db data/restored.db &&
    gunzip -c db-backups/chorespec-YYYYMMDD-HHMMSS.sqlite.gz > data/restored.db &&
    rm -f data/chorespec.db-journal data/chorespec.db-wal data/chorespec.db-shm &&
    mv data/restored.db data/chorespec.db'

# 3. Start the previous version
sudo docker-compose up -d backend frontend
```

Re-enable the task once a fixed version is published.

### Deploying from your computer
To install the latest version right away, or to roll out a new version of `nas-update.sh`, run from a
checkout of this repository:

```bash
cp .deploy.env.example .deploy.env   # once; then set NAS_HOST and NAS_DIR in it
scripts/deploy-nas.sh
```

It shows how the NAS's `nas-update.sh` differs from the repository's, uploads it after you confirm, and
runs the update. Add `--force` to restart the app even without a new version, e.g. after editing the
compose file on the NAS. The compose file and `.env` belong to your deployment and are never copied.

- **SSH** must be enabled on the NAS (**Control Panel → Terminal & SNMP → Enable SSH**). Connect once by
  hand (`ssh user@<NAS_IP>`) to verify and accept the NAS's host key; the script never accepts unknown keys.
- **Password:** without further setup, ssh and sudo ask for it. To avoid typing it, set `NAS_PASS_CMD` in
  `.deploy.env` to a command that prints it, e.g. `NAS_PASS_CMD=pass show nas` for the
  [pass](https://www.passwordstore.org/) password manager. The password is piped straight to ssh and
  `sudo` and never stored, shown or logged.
- `.deploy.env` is gitignored, so your NAS address stays out of the repository.

## Troubleshooting

| Symptom (in `sudo docker-compose logs`) | Cause | Fix |
|---|---|---|
| `chorespec-backend`: *DATABASE_URL must be a SQLite URL* | The compose file comes from a Postgres setup; the app only supports SQLite since December 2026 | Use `DATABASE_URL=sqlite:///./data/chorespec.db` as in `docker-compose.yml` |
| The app keeps sending you to the family hub | The app isn't opened at `https://chores.local.<domain>`, or the hub's `COOKIE_DOMAIN` is missing | Open the app at its `local.<domain>` address; check the hub's `COOKIE_DOMAIN=local.<domain>` |
| "No access" after logging in at the hub | The chores tile in the hub has no app key `chores`, or the person isn't ticked | Fix it in the hub's **Einstellungen → Apps** |
| Email from Task Scheduler: *up to date, but the backend is stopped* | The app was stopped (by hand, or in Container Manager) | Start it with `sudo docker-compose up -d` in the app folder, or disable the task while it should stay off |
| Email from Task Scheduler: *up to date, but the backend is not healthy* | The backend keeps crashing without an update, e.g. after a change to `.env` (wrong `PUID`/`PGID`) | Check `logs/update.log`, fix the cause, then `sudo docker-compose up -d` and `sudo docker restart chorespec-frontend` |
| Email from Task Scheduler: *backend not healthy* | A new version fails to start | Check `logs/update.log` (it ends with the backend's log), then [roll back](#rolling-back-an-update) |
