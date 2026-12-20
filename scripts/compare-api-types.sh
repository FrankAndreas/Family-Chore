#!/usr/bin/env bash
# Holds the Go backend's API description against the Python backend's (the reference) and the frontend's types
# (frontend/src/types.ts): what the page sends and reads (scripts/compare_api_types.py says how). The frontend has no
# generated types here, so there is no openapi.json to hold it against; the Python backend's own OpenAPI is the reference.
#   scripts/compare-api-types.sh
# PYTHON: the Python with the backend's packages (default venv/bin/python).
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
python="$(realpath -s "${PYTHON:-$root/venv/bin/python}")"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# Importing the app creates no database (TESTING: the tables are made at start-up, which doesn't happen here); run from an
# empty folder with a copy of backend/, so that no .env is read and no folder of the repository is written to
mkdir "$tmp/py"
(cd "$root" && git ls-files -z backend | xargs -0 cp --parents -t "$tmp/py")
(cd "$tmp/py" && env -i PATH="$PATH" TESTING=True DATABASE_URL="sqlite:///$tmp/x.db" "$python" -c \
    "import json; from backend.main import app; print(json.dumps(app.openapi()))" >"$tmp/python.json")
GO_DIR=backend-go "$root/scripts/go-dev.sh" go run ./cmd/backend openapi >"$tmp/go.json"
"$python" -I "$root/scripts/compare_api_types.py" "$tmp/python.json" "$tmp/go.json" "$root/frontend/src/types.ts"
