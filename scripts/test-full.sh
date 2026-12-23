#!/usr/bin/env bash
# test-full.sh - every Go test, browser tests included, as fast as this machine allows.
#
# Go remembers a package's result until its code, or a file or environment
# variable its tests read, changes, so only what a change can affect runs
# again. The two packages with the most browser tests are divided into parts
# that run at the same time, and each part is remembered by itself.
#
#   scripts/test-full.sh            # reuse results
#   scripts/test-full.sh -count=1   # run everything again
#   JOBS=2 scripts/test-full.sh     # fewer at once (default 4)
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
jobs="${JOBS:-4}"
parts=3
logs="$(mktemp -d "${TMPDIR:-/tmp}/mdpress-tests.XXXXXX")"
trap 'rm -rf "$logs"' EXIT

module="$(go list -m)"
divided=(cmd internal/output)
number=0
add() { # name, then the arguments of go test
  number=$((number + 1))
  local job="$logs/$(printf %02d "$number")"
  printf '%s' "$1" >"$job.name"
  shift
  printf '%s\0' "$@" >"$job.args"
}
for package in "${divided[@]}"; do
  go test -list . "./$package" | grep -E '^(Test|Example|Fuzz)' >"$logs/list"
  [[ -s "$logs/list" ]] || { echo "No tests found in $package" >&2; exit 1; }
  for ((part = 0; part < parts; part++)); do
    names="$(awk -v n="$parts" -v i="$part" 'NR % n == i' "$logs/list" | paste -sd'|' -)"
    add "$package $((part + 1))/$parts" "$@" -run "^($names)\$" "./$package"
  done
done
# ./tests starts the command and the install script as programs of their own,
# which Go does not see. The key tells it when they change.
MDPRESS_CODE_KEY="$(scripts/code-key.sh)"
export MDPRESS_CODE_KEY
add tests "$@" ./tests/...
others=()
while IFS= read -r package; do
  case "$package" in
    "$module/cmd" | "$module/internal/output" | "$module/tests" | "$module/tests/"*) ;;
    *) others+=("$package") ;;
  esac
done < <(go list ./...)
add "other packages" "$@" -p 2 "${others[@]}"

run_job() {
  local job="$1" start=$SECONDS status=0
  xargs -0 go test -timeout 15m <"$job.args" >"$job.log" 2>&1 || status=$?
  if [[ $status == 0 ]]; then
    local note=""
    ! grep -q '^ok' "$job.log" || grep '^ok' "$job.log" | grep -vq '(cached)' || note=", reused"
    printf 'ok    %s (%ds%s)\n' "$(cat "$job.name")" $((SECONDS - start)) "$note"
  else
    printf 'FAIL  %s\n' "$(cat "$job.name")"
    grep -vE '^ok|no test files' "$job.log" | tail -n 80
    return 1
  fi
}
export -f run_job
printf '%s\0' "$logs"/*.args | sed 's/\.args//g' | xargs -0 -n 1 -P "$jobs" bash -c 'run_job "$1"' _
echo "All Go tests passed."
