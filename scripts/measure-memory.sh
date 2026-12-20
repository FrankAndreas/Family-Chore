#!/usr/bin/env bash
# The memory both backends use, measured the same way: each in its runtime image, on fresh data, at rest, and after a family's
# photo uploads: ten pictures of about 9.5 MB (invented noise over a gradient, 4000x3000; the limit is 10 MiB), five JPEG and
# five HEIC for Go, JPEG only for Python (it refuses HEIC), then Go once more with ten JPEG, and once with ten uploads three at a
# time. From /proc/<pid>/status of the container's one process; swap counts, so a process pushed out to swap doesn't look small.
#   scripts/measure-memory.sh
# PYTHON: the Python with Pillow that makes the pictures (default venv/bin/python); PYTHON_IMAGE, GO_IMAGE: images of backend/
# and backend-go/ to use instead of building them. The Go backend runs with GOMEMLIMIT=64MiB, as compose sets it.
# The HEIC pictures are made in a throwaway Debian container (libheif-examples with x265 from apt: needs the network once);
# the family hub is a stand-in on this machine. The containers are in a network of their own that leads nowhere but here; they,
# it, the images built here and the pictures are removed at the end.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
python="$(realpath -s "${PYTHON:-$root/venv/bin/python}")"
name="chore-memory-$$"
tmp="$(mktemp -d)"
built=() fakes_pid=""
cleanup() {
    docker rm -f "$name" >/dev/null 2>&1 || true
    docker network rm "$name" >/dev/null 2>&1 || true
    if [ ${#built[@]} -gt 0 ]; then docker rmi "${built[@]}" >/dev/null 2>&1 || true; fi
    if [ -n "$fakes_pid" ]; then kill "$fakes_pid" 2>/dev/null || true; fi
    rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ -z "${PYTHON_IMAGE:-}" ]; then
    PYTHON_IMAGE="family-chore-backend:$name"
    built+=("$PYTHON_IMAGE")
    docker build -q -t "$PYTHON_IMAGE" -f "$root/backend/Dockerfile" "$root" >/dev/null
fi
if [ -z "${GO_IMAGE:-}" ]; then
    GO_IMAGE="family-chore-backend-go:$name"
    built+=("$GO_IMAGE")
    docker build -q -t "$GO_IMAGE" "$root/backend-go" >/dev/null
fi
docker network create --internal "$name" >/dev/null
gateway="$(docker network inspect -f '{{(index .IPAM.Config 0).Gateway}}' "$name")"
"$python" "$root/scripts/contract_session.py" fakes --bind "$gateway:8135" >"$tmp/fakes.log" 2>&1 &
fakes_pid=$!

# Invented VAPID keys, as compose passes them (Python would write keys of its own next to its code, which the image's user
# owns and the host user here does not)
keys="$(cd "$tmp" && PYTHONPATH="$root" "$python" -m backend.generate_keys)"
vapid_private="${keys#VAPID_PRIVATE_KEY=}"; vapid_private="${vapid_private%%$'\n'*}"
vapid_public="${keys##*VAPID_PUBLIC_KEY=}"

mkdir "$tmp/photos"
"$python" - "$tmp/photos" <<'PY'
import os
import sys
from PIL import Image

# Noise over a gradient: about as large a file and as much work as a camera's photo. The best quality under 9.8 MB
for i in range(10):
    noise = Image.effect_noise((4000, 3000), 60 + i)
    picture = Image.merge("RGB", (noise, Image.linear_gradient("L").resize((4000, 3000)), noise.transpose(Image.Transpose.ROTATE_180)))
    for quality in range(96, 60, -1):
        picture.save(f"{sys.argv[1]}/{i}.jpg", quality=quality)
        if os.path.getsize(f"{sys.argv[1]}/{i}.jpg") < 9_800_000:
            break
PY
# HEIC from the first five: x265 quality 70 gives about 9.5 MB
docker run --rm --name "$name-heic" -v "$tmp/photos:/photos" debian:trixie-slim sh -c '
    apt-get update -qq >/dev/null 2>&1
    apt-get install -y -qq --no-install-recommends libheif-examples libheif-plugin-x265 >/dev/null 2>&1
    for i in 0 1 2 3 4; do heif-enc -q 70 /photos/$i.jpg -o /photos/$i.heic >/dev/null 2>&1; done
    chmod a+r /photos/*.heic'
for f in "$tmp"/photos/*; do
    [ "$(stat -c %s "$f")" -lt 10485760 ] || { echo "$f is over the 10 MiB limit" >&2; exit 1; }
done
echo "pictures: $(cd "$tmp/photos" && stat -c '%n %s' *.jpg *.heic | tr '\n' ' ')"

memory() {  # <when>
    awk -v when="$1" '
        /^VmHWM:/ { peak = $2 } /^VmRSS:/ { rss = $2 } /^RssAnon:/ { anon = $2 } /^VmSwap:/ { swap = $2 }
        END { printf "  %-14s %6.1f MiB in all, %6.1f MiB its own (not mapped files), %6.1f MiB at most so far\n",
              when, (rss + swap) / 1024, (anon + swap) / 1024, peak / 1024 }' "/proc/$pid/status"
}

measure() {  # <title> <image> <files> <parallel> <option>...
    local title="$1" image="$2" files="$3" parallel="$4" address began
    shift 4
    mkdir "$tmp/data" "$tmp/uploads" "$tmp/backups"
    docker run -d --name "$name" --network "$name" --user "$(id -u):$(id -g)" \
        -v "$tmp/data:/app/data" -v "$tmp/uploads:/app/uploads" -v "$tmp/backups:/app/backups" \
        -e DATABASE_URL=sqlite:///./data/chorespec.db -e HUB_URL="http://$gateway:8135" -e HUB_APP_KEY=chores -e TZ=Europe/Zurich \
        -e "VAPID_PRIVATE_KEY=$vapid_private" -e "VAPID_PUBLIC_KEY=$vapid_public" "$@" "$image" >/dev/null
    address="$(docker inspect -f "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}" "$name"):8000"
    pid="$(docker inspect -f '{{.State.Pid}}' "$name")"
    for _ in $(seq 60); do
        if curl -fsS -o /dev/null --noproxy '*' "http://$address/" 2>/dev/null; then break; fi
        sleep 0.5
    done
    echo "$title"
    sleep 10
    memory "at rest"
    began=$(date +%s%N)
    "$python" "$root/scripts/contract_session.py" load --target "$address" --photos "$tmp/photos" --files "$files" --parallel "$parallel" | sed 's/^/    /'
    echo "  10 uploads in $(( ($(date +%s%N) - began) / 1000000 )) ms"
    memory "right after"
    sleep 30
    memory "30 s later"
    docker rm -f "$name" >/dev/null
    rm -rf "$tmp/data" "$tmp/uploads" "$tmp/backups"
}

jpeg="0.jpg,1.jpg,2.jpg,3.jpg,4.jpg,5.jpg,6.jpg,7.jpg,8.jpg,9.jpg"
mixed="0.jpg,0.heic,1.jpg,1.heic,2.jpg,2.heic,3.jpg,3.heic,4.jpg,4.heic"
measure "Python, 10 JPEG one after the other" "$PYTHON_IMAGE" "$jpeg" 1
measure "Go, GOMEMLIMIT=64MiB, 5 JPEG and 5 HEIC one after the other" "$GO_IMAGE" "$mixed" 1 -e GOMEMLIMIT=64MiB
measure "Go, GOMEMLIMIT=64MiB, 10 JPEG one after the other" "$GO_IMAGE" "$jpeg" 1 -e GOMEMLIMIT=64MiB
measure "Go, GOMEMLIMIT=64MiB, 5 JPEG and 5 HEIC, three at a time" "$GO_IMAGE" "$mixed" 3 -e GOMEMLIMIT=64MiB
measure "Python, 10 JPEG, three at a time" "$PYTHON_IMAGE" "$jpeg" 3
