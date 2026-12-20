#!/usr/bin/env bash
# The contract check of the Go backend: starts the Python backend and the Go backend (its runtime image) on fresh data
# and a stand-in for the family hub, runs the same API session against both and compares every answer by value
# (scripts/contract_session.py says how and what). Then it swaps the data: each backend goes on with the database, pictures
# and backups the other one wrote ("swapped"), and once more back again ("swapped2"). Last come the odd databases
# ("startup"): what each backend does with an empty file, one without alembic_version, a stray table, another version
# and a broken time zone.
#   scripts/contract-check.sh
# PYTHON: the Python with the backend's packages (default venv/bin/python); GO_IMAGE: an image of backend-go to use
# instead of building one; KEEP: a folder to keep the logs and the results (JSON) in; PARTS: which parts to run (default
# "session swapped swapped2 startup"; the swaps need the session before them).
#
# Invented data only; nothing goes to another server: the hub and the push service are stand-ins on this machine. The Go
# backend's container is in a network of its own that leads nowhere but to this machine. Everything is in a temporary
# folder, removed at the end with the container, the network and the image built here; the repository's folders
# (backend/uploads, any .db file) are never touched: the Python backend runs on a copy of backend/ inside that folder.
# Ports 8130 and 8131 must be free.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
python="$(realpath -s "${PYTHON:-$root/venv/bin/python}")"
py_port=8130 hub_port=8131
container="chore-contract-$$"
built=""

for port in $py_port $hub_port; do
    if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
        echo "port $port is taken" >&2
        exit 1
    fi
done
stop() {  # a process started here, until it has ended
    [ -n "$1" ] || return 0
    kill "$1" 2>/dev/null || true
    wait "$1" 2>/dev/null || true
}
tmp="" python_pid="" fakes_pid=""
cleanup() {
    docker rm -f "$container" >/dev/null 2>&1 || true
    stop "$python_pid"; stop "$fakes_pid"
    docker network rm "$container" >/dev/null 2>&1 || true
    if [ -n "$built" ]; then docker rmi "$built" >/dev/null 2>&1 || true; fi
    if [ -n "$tmp" ]; then
        if [ -n "${KEEP:-}" ]; then mkdir -p "$KEEP" && cp "$tmp"/*.log "$tmp"/state/*.json "$KEEP" 2>/dev/null || true; fi
        rm -rf "$tmp"
    fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ -z "${GO_IMAGE:-}" ]; then
    built="family-chore-backend-go:$container"
    docker build -q -t "$built" "$root/backend-go" >/dev/null
fi
image="${GO_IMAGE:-$built}"
docker network create --internal "$container" >/dev/null
gateway="$(docker network inspect -f '{{(index .IPAM.Config 0).Gateway}}' "$container")"
tmp="$(mktemp -d)"
state="$tmp/state"
mkdir -p "$state"
hub="$gateway:$hub_port"

# A data folder: data/, uploads/, backups/, and a copy of backend/ (the Python backend keeps uploads and backups beside
# the folder it is in, so the copy puts them here)
new_dataset() {
    local ds="$tmp/$1"
    mkdir -p "$ds"/{data,uploads,backups}
    (cd "$root" && git ls-files -z backend | xargs -0 cp --parents -t "$ds")
}
new_dataset ds-python
new_dataset ds-go

answers() { curl -fsS -o /dev/null --noproxy '*' "$@" 2>/dev/null; }
wait_for() {
    local _
    for _ in $(seq 1 120); do
        if answers "$@"; then return 0; fi
        sleep 0.5
    done
    echo "no answer: $*" >&2
    tail -n 30 "$tmp"/*.log >&2 || true
    docker logs --tail 30 "$container" >&2 || true
    return 1
}

"$python" "$root/scripts/contract_session.py" prepare --state "$state"
# A small HEIC (a tiny file of the Go tests, invented) for the upload steps
cp "$root/backend-go/internal/photos/testdata/heic.heic" "$state/photos/small.heic"
# Invented VAPID keys, one pair for both
keys="$(cd "$tmp" && PYTHONPATH="$root" "$python" -m backend.generate_keys)"
vapid_private="${keys#VAPID_PRIVATE_KEY=}"; vapid_private="${vapid_private%%$'\n'*}"
vapid_public="${keys##*VAPID_PUBLIC_KEY=}"
"$python" "$root/scripts/contract_session.py" fakes --bind "$gateway:$hub_port" >"$tmp/fakes.log" 2>&1 &
fakes_pid=$!
wait_for "http://$gateway:$hub_port/api/session"

settings=(TZ=Europe/Zurich DATABASE_URL=sqlite:///./data/chorespec.db "HUB_URL=http://$hub" HUB_APP_KEY=chores
    "VAPID_PRIVATE_KEY=$vapid_private" "VAPID_PUBLIC_KEY=$vapid_public" VAPID_CLAIMS_EMAIL=mailto:contract@example.org)

# start_python <data folder> [setting]...  (the log is appended to python.log)
start_python() {
    local ds="$1"
    shift
    (cd "$ds" && exec env -i PATH="$PATH" PYTHONDONTWRITEBYTECODE=1 "${settings[@]}" "$@" \
        "$python" -m uvicorn backend.main:app --host 127.0.0.1 --port "$py_port" >>"$tmp/python.log" 2>&1) &
    python_pid=$!
}
# start_go <data folder> [setting]...
start_go() {
    local ds="$1" setting options=()
    shift
    for setting in "${settings[@]}" "$@"; do options+=(-e "$setting"); done
    docker run -d --name "$container" --network "$container" --user "$(id -u):$(id -g)" \
        -v "$ds/data:/app/data" -v "$ds/uploads:/app/uploads" -v "$ds/backups:/app/backups" \
        "${options[@]}" -e GOMEMLIMIT=64MiB "$image" >/dev/null
    go_address="$(docker inspect -f "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}" "$container")"
}
start_backends() {  # <Python's data folder> <Go's>
    start_python "$1"
    start_go "$2"
    wait_for "http://127.0.0.1:$py_port/"
    wait_for "http://$go_address:8000/"
}
stop_backends() {
    stop "$python_pid"
    python_pid=""
    docker stop "$container" >/dev/null
    docker logs "$container" >>"$tmp/go.log" 2>&1
    docker rm "$container" >/dev/null
}

parts=" ${PARTS:-session swapped swapped2 startup} "
status=0
session() {  # <mode> <Python's data folder> <Go's>; differences are kept for the end, anything else ends the check
    local code=0
    "$python" "$root/scripts/contract_session.py" "$1" --state "$state" --hub "$hub" \
        --python "127.0.0.1:$py_port:$2" --go "$go_address:8000:$3" --out "$state/$1.json" || code=$?
    case "$code" in
        0) ;;
        3) status=1 ;;
        *) tail -n 30 "$tmp"/*.log >&2; docker logs --tail 30 "$container" >&2; exit 1 ;;
    esac
}

if [[ "$parts" == *" session "* ]]; then
    echo "== The same session against both (Python on ds-python, Go on ds-go)"
    start_backends "$tmp/ds-python" "$tmp/ds-go"
    session session "$tmp/ds-python" "$tmp/ds-go"
    stop_backends
fi

if [[ "$parts" == *" swapped "* ]]; then
    echo "== Swapped: each goes on with the other's data (Python on ds-go, Go on ds-python)"
    start_backends "$tmp/ds-go" "$tmp/ds-python"
    session swapped "$tmp/ds-go" "$tmp/ds-python"
    stop_backends
fi

if [[ "$parts" == *" swapped2 "* ]]; then
    echo "== Swapped back: each is home again (Python on ds-python, Go on ds-go)"
    start_backends "$tmp/ds-python" "$tmp/ds-go"
    session swapped2 "$tmp/ds-python" "$tmp/ds-go"
    stop_backends
fi

echo "== Coverage: the routes and the refusals met"
"$python" "$root/scripts/contract_session.py" coverage --state "$state" --source "$root/backend"

if [[ "$parts" != *" startup "* ]]; then
    if [ "$status" = 0 ]; then echo "contract ok"; else echo "contract check failed (differences above)" >&2; fi
    exit "$status"
fi
echo "== Odd databases: what each backend does at the start"
# try <backend> <data folder>: started or refused, and the last words of the log
try_start() {
    local backend="$1" ds="$2" code=0
    shift 2
    : >"$tmp/try.log"
    if [ "$backend" = python ]; then
        start_python "$ds" "$@"
        for _ in $(seq 1 24); do
            if answers "http://127.0.0.1:$py_port/"; then break; fi
            kill -0 "$python_pid" 2>/dev/null || break
            sleep 0.5
        done
        if answers "http://127.0.0.1:$py_port/"; then echo "started"; else echo "refused: $(grep -v '^$' "$tmp/python.log" | tail -n 1 | cut -c1-200)"; fi
        stop "$python_pid"; python_pid=""
    else
        start_go "$ds" "$@"
        for _ in $(seq 1 24); do
            if answers "http://$go_address:8000/"; then break; fi
            [ "$(docker inspect -f '{{.State.Running}}' "$container")" = true ] || break
            sleep 0.5
        done
        if answers "http://$go_address:8000/"; then echo "started"; else echo "refused: $(docker logs --tail 3 "$container" 2>&1 | tail -n 1 | cut -c1-200)"; fi
        docker rm -f "$container" >/dev/null
    fi
}
odd() {  # <title> <python code run on the copy of the database: conn is the connection> [empty]
    local title="$1" code="$2" d
    for d in python go; do
        rm -rf "$tmp/odd-$d"
        mkdir -p "$tmp/odd-$d"/{data,uploads,backups}
        (cd "$root" && git ls-files -z backend | xargs -0 cp --parents -t "$tmp/odd-$d")
        if [ -z "${3:-}" ] && [ -f "$tmp/ds-python/data/chorespec.db" ]; then cp "$tmp/ds-python/data/chorespec.db" "$tmp/odd-$d/data/chorespec.db"; fi
        "$python" -I -c "import sqlite3, sys; db = sys.argv[1]; conn = sqlite3.connect(db); $code; conn.commit()" "$tmp/odd-$d/data/chorespec.db"
    done
    printf '%-45s Python: %s\n' "$title" "$(try_start python "$tmp/odd-python")"
    printf '%-45s Go:     %s\n' "" "$(try_start go "$tmp/odd-go")"
    # What each left in the database
    for d in python go; do
        "$python" -I -c "import sqlite3, sys; conn = sqlite3.connect(sys.argv[1]); print('   ', sys.argv[2], 'afterwards: tables', sorted(r[0] for r in conn.execute(\"select name from sqlite_master where type='table'\")), 'version', (lambda r: r[0][0] if r else None)(conn.execute('select version_num from alembic_version').fetchall() if 'alembic_version' in [r[0] for r in conn.execute(\"select name from sqlite_master where type='table'\")] else []))" \
            "$tmp/odd-$d/data/chorespec.db" "$d" 2>&1 | cut -c1-260
    done
}
odd "an empty file" "pass" empty
odd "no alembic_version table" "conn.execute('drop table alembic_version')"
odd "a stray table only" "[conn.execute('drop table if exists ' + r[0]) for r in conn.execute(\"select name from sqlite_master where type='table'\").fetchall() if not r[0].startswith('sqlite_')]; conn.execute('create table stray (x int)')"
odd "an older version (b2c3d4e5f6a7)" "conn.execute(\"update alembic_version set version_num='b2c3d4e5f6a7'\")"
odd "an unknown version" "conn.execute(\"update alembic_version set version_num='ffffffffffff'\")"
odd "a broken default_timezone" "conn.execute(\"update system_settings set value='Mars/Base' where key='default_timezone'\")"
odd "no default_timezone" "conn.execute(\"delete from system_settings where key='default_timezone'\")"

echo "== The logs"
echo "The Go backend's warnings and errors (each once):"
grep -E ' (WARN|ERROR) |level=(WARN|ERROR)' "$tmp/go.log" | sed -E 's/^[0-9/ T:.+-]+//; s/^time=[^ ]+ //' | sort | uniq -c | sed 's/^/  /' | cut -c1-220 || true
echo "Python's errors (each once):"
grep -E 'ERROR|Traceback' "$tmp/python.log" | sed -E 's/^[0-9: ,-]+//' | sort | uniq -c | sed 's/^/  /' | cut -c1-220 || true

if [ "$status" = 0 ]; then echo "contract ok"; else echo "contract check failed (differences above)" >&2; fi
exit "$status"
