#!/usr/bin/env bash
# Checks that every Python backend test has a Go counterpart: for each `def test_foo_bar` in tests/**/test_*.py (a
# fixture that merely starts with test_ is not a test) a Go `func TestFooBar` somewhere in backend-go (letter case
# aside, for Go's initialisms), for each `Scenario:` in tests/features/*.feature a Go test named after it ("AC 3.1 & 3.2
# - Create task" -> TestAC31And32CreateTask), or a line in backend-go/parity-exceptions.txt, which is one of
#   tests/<file>.py::<test> = <TestName>   the Go test has this other name (it must exist)
#   tests/<file>.py::<test>  <reason>      there is none, and why
# and the same for a scenario: tests/features/<file>.feature::<scenario title>.
# Parametrised tests count once (one def), so pytest collects more. A line that is no longer needed fails too.
#   scripts/test-parity.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
exceptions="$root/backend-go/parity-exceptions.txt"

# test_foo_bar -> TestFooBar
go_name() {
    local name="${1#test_}" out="Test" part parts
    IFS=_ read -ra parts <<<"$name"
    for part in "${parts[@]}"; do
        out+="${part^}"
    done
    printf '%s\n' "$out"
}

# A test that is skipped or not built proves nothing: each Go test that calls Skip must be named in the exceptions
# file by a line `skip <TestName> <reason>`, and that line must still be needed
skipping="$(grep -rn --include='*_test.go' -E '\.Skip(f|Now)?\(' "$root/backend-go" | cut -d: -f1,2 | while IFS=: read -r file line; do
    awk -v n="$line" 'NR <= n && /^func Test[A-Za-z0-9_]+\(/ { name = $2; sub(/\(.*/, "", name) } NR == n { print name }' "$file"
done | sort -u)"
if grep -rnE --include='*_test.go' '^//go:build|^// \+build' "$root/backend-go"; then
    echo "a Go test is built only sometimes (see above)" >&2
    exit 1
fi
if find "$root/backend-go" -name '*_test.go' | sed 's/_test\.go$//' \
    | grep -E '/[._][^/]*$|/testdata/|_(linux|windows|darwin|freebsd|amd64|arm64|arm|386)$'; then
    echo "a Go test file is never built, or only on some systems (see above)" >&2
    exit 1
fi
go_tests="$(grep -rhoE '^func Test[A-Za-z0-9_]+\(t \*testing\.T\)' "$root/backend-go" --include='*_test.go' \
    | sed -E 's/^func (Test[A-Za-z0-9_]+).*/\1/' | sort -u)"

problems=0
problem() {
    echo "$1"
    problems=$((problems + 1))
}

declare -A other_name=() without=() skip_reason=()
while read -r id rest; do
    case "$id" in '' | '#'*) continue ;; esac
    if [ "$id" = skip ]; then
        name="${rest%% *}"
        if [ -z "$name" ] || [ "$name" = "$rest" ]; then
            problem "skip line without a reason: $rest"
        elif ! grep -qxF "$name" <<<"$skipping"; then
            problem "stale skip line: $name (that test does not skip)"
        else
            skip_reason[$name]="${rest#* }"
        fi
        continue
    fi
    if [ -n "${other_name[$id]:-}${without[$id]:-}" ]; then
        problem "listed twice: $id"
    elif ! grep -qE "^[[:space:]]*(async )?def ${id##*::}\\(" "$root/${id%%::*}" 2>/dev/null; then
        problem "stale line: $id (no such Python test)"
    elif [[ "$rest" == "= "* ]]; then
        other_name[$id]="${rest#= }"
    elif [ -n "$rest" ]; then
        without[$id]="$rest"
    else
        problem "no reason: $id"
    fi
done <"$exceptions"

for name in $skipping; do
    [ -n "${skip_reason[$name]:-}" ] || problem "skipped Go test without a skip line in parity-exceptions.txt: $name"
done

checked=0
# The Python tests: every `def test_...` (also in a class) that is not a fixture, per file
python_tests() {  # <file>
    awk '/^[ \t]*@pytest\.fixture/ { fixture = 1; next }
         /^[ \t]*@/ { next }
         match($0, /^[ \t]*(async )?def test_[A-Za-z0-9_]+/) {
             if (!fixture) { sub(/^[ \t]*(async )?def /, "", $0); sub(/[^A-Za-z0-9_].*/, "", $0); print }
             fixture = 0; next }
         { fixture = 0 }' "$1" | sort -u
}
while IFS= read -r file; do
    while read -r test; do
        checked=$((checked + 1))
        id="${file#"$root"/}::$test"
        name="$(go_name "$test")"
        if grep -qixF "$name" <<<"$go_tests"; then
            if [ -n "${other_name[$id]:-}${without[$id]:-}" ]; then
                problem "needless line: $id (there is a Go $name)"
            fi
        elif [ -n "${other_name[$id]:-}" ]; then
            grep -qxF "${other_name[$id]}" <<<"$go_tests" || problem "missing: $id (no Go ${other_name[$id]})"
        elif [ -z "${without[$id]:-}" ]; then
            problem "missing: $id (no Go $name, and no line in parity-exceptions.txt)"
        fi
    done < <(python_tests "$file")
done < <(find "$root/tests" -name 'test_*.py' | sort)

# The BDD scenarios: "AC 3.1 & 3.2 - Create task" -> TestAC31And32CreateTask (every word capitalised, "&" is "And",
# anything else that isn't a letter or digit is dropped)
scenario_name() {
    local title="${1//&/ and }" out="Test" word
    title="${title//[^A-Za-z0-9 _]/}"
    title="${title//_/ }"
    for word in $title; do out+="${word^}"; done
    printf '%s\n' "$out"
}
scenarios=0
while IFS= read -r file; do
    while IFS= read -r title; do
        checked=$((checked + 1))
        scenarios=$((scenarios + 1))
        name="$(scenario_name "$title")"
        grep -qixF "$name" <<<"$go_tests" || problem "missing: ${file#"$root"/}::$title (no Go $name)"
    done < <(sed -nE 's/^[[:space:]]*Scenario( Outline)?:[[:space:]]*//p' "$file" | sed -E 's/[[:space:]]+$//')
done < <(find "$root/tests/features" -name '*.feature' | sort)

if [ "$checked" -eq 0 ]; then
    echo "no Python tests found in $root/tests" >&2
    exit 1
fi
if [ "$problems" -gt 0 ]; then
    echo "$problems problem(s); $checked Python tests checked" >&2
    exit 1
fi
echo "parity ok: $checked Python tests ($scenarios of them BDD scenarios; ${#other_name[@]} under another name, ${#without[@]} without a Go test, ${#skip_reason[@]} skipping Go tests explained)"
