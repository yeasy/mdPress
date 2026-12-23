#!/usr/bin/env bash
# check-macos.sh - run the Mac app's workflow checks, reusing what did not change.
#
# The app is compiled once, file by file, and only changed files and those that
# depend on them are compiled again. A check that passed is not run again until
# the app, the engine, or the check itself changes.
#
#   scripts/check-macos.sh                          # every check in the preview workflow
#   scripts/check-macos.sh ReaderTurn ReaderLink    # only these, while working on them
#   scripts/check-macos.sh --force [check...]       # run again whatever passed
#   JOBS=2 scripts/check-macos.sh                   # fewer at once (default 3)
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "$root"
export cache="$root/.cache/macos" root force=""
if [[ "${1:-}" == --force ]]; then force=1; shift; fi
checks=("$@")
if [[ ${#checks[@]} == 0 ]]; then
  # The preview workflow holds the list.
  read -r -a checks < <(sed -n 's/^ *for check in \(.*\); do$/\1/p' .github/workflows/macos-preview.yml)
fi
[[ ${#checks[@]} -gt 0 ]] || { echo "No checks found in macos-preview.yml" >&2; exit 1; }

mkdir -p "$cache/objects" "$cache/bin" "$cache/passed" "$cache/logs"
if ! mkdir "$cache/lock" 2>/dev/null; then
  holder="$(cat "$cache/lock/pid" 2>/dev/null || true)"
  if [[ -n "$holder" ]] && kill -0 "$holder" 2>/dev/null; then
    echo "Another check-macos.sh (process $holder) is running in this folder." >&2
    exit 1
  fi
fi
echo $$ >"$cache/lock/pid"
trap 'rm -f "$cache/lock/pid"; rmdir "$cache/lock"' EXIT

start=$SECONDS
python3 - "$cache/objects" desktop/macos/*.swift >"$cache/files.json" <<'PY'
import json, pathlib, sys
objects = pathlib.Path(sys.argv[1])
files = {"": {"swift-dependencies": str(objects / "module.swiftdeps")}}
for source in sys.argv[2:]:
    base = objects / pathlib.Path(source).stem
    files[source] = {"object": f"{base}.o", "swift-dependencies": f"{base}.swiftdeps", "dependencies": f"{base}.d"}
json.dump(files, sys.stdout)
PY
# Without the commit in it, the engine is the same file as long as its code is.
go build -trimpath -buildvcs=false -o "$cache/mdpress" . &
engine=$!
swiftc -parse-as-library -D MDPRESS_WORKFLOW_TESTS -enable-testing -module-name MDPressCore \
  -incremental -enable-batch-mode -j "$(sysctl -n hw.ncpu)" -output-file-map "$cache/files.json" \
  -emit-module -emit-module-path "$cache/MDPressCore.swiftmodule" -emit-library -static \
  desktop/macos/*.swift -o "$cache/libMDPressCore.a" >"$cache/logs/build.log" 2>&1 ||
  { grep -A4 'error:' "$cache/logs/build.log" || cat "$cache/logs/build.log"; exit 1; } >&2
wait "$engine"
printf 'ok    app and engine compiled (%ds)\n' $((SECONDS - start))

# What every check depends on: the sources and files of the app, and the engine.
common="$({
  git ls-files -z -co --exclude-standard desktop/macos internal/mermaid/assets |
    while IFS= read -r -d '' file; do [[ ! -f "$file" ]] || printf '%s\0' "$file"; done | sort -z | xargs -0 shasum -a 256
  shasum -a 256 <"$cache/mdpress"
  shasum -a 256 <scripts/check-macos.sh
  swiftc --version 2>&1
  sw_vers -buildVersion
} | shasum -a 256 | cut -d' ' -f1)"
export common

run_check() {
  local check="$1" start=$SECONDS source="tests/macos/$1Workflows.swift" log="$cache/logs/$1.log" key
  key="$common $(shasum -a 256 <"$source")"
  if [[ -z "$force" && -f "$cache/passed/$check" && "$(cat "$cache/passed/$check")" == "$key" ]]; then
    printf 'ok    %s (reused)\n' "$check"
    return
  fi
  if swiftc -parse-as-library -I "$cache" -L "$cache" -lMDPressCore \
    -Xfrontend -testable-import-module -Xfrontend MDPressCore \
    "$source" -o "$cache/bin/$check" >"$log" 2>&1 && "$cache/bin/$check" "$cache/mdpress" >"$log" 2>&1; then
    printf '%s' "$key" >"$cache/passed/$check"
    printf 'ok    %s (%ds)\n' "$check" $((SECONDS - start))
  else
    rm -f "$cache/passed/$check"
    printf 'FAIL  %s\n%s\n' "$check" "$(tail -n 30 "$log")"
    return 1
  fi
}
export -f run_check
printf '%s\0' "${checks[@]}" | xargs -0 -n 1 -P "${JOBS:-3}" bash -c 'run_check "$1"' _
echo "All ${#checks[@]} Mac checks passed."
