#!/usr/bin/env bash
# Make a copy of the universal mdPress.app that runs on one kind of Mac only
# and takes half the space.
set -euo pipefail

if [[ $# -ne 3 || ( "$2" != arm64 && "$2" != x86_64 ) ]]; then
  printf 'Usage: %s path/to/universal/mdPress.app arm64|x86_64 path/to/thin/mdPress.app\n' "$0" >&2
  exit 2
fi
app="$1" arch="$2" thin="$3"
if [[ "$thin" != *.app || -e "$thin" || -L "$thin" ]]; then
  printf 'Choose a new path ending in .app, not %s.\n' "$thin" >&2
  exit 2
fi

mkdir -p "$(dirname "$thin")"
stage="$(mktemp -d "$(dirname "$thin")/.mdpress-thin.XXXXXX")"
trap 'rm -rf "$stage"' EXIT
bundle="$stage/mdPress.app"
ditto "$app" "$bundle"
# Every Mach-O file, so a helper added later is thinned as well.
while IFS= read -r -d '' file; do
  architectures="$(lipo -archs "$file" 2>/dev/null)" || continue
  [[ "$architectures" != "$arch" ]] || continue
  mode="$(stat -f %Lp "$file")"
  lipo "$file" -thin "$arch" -output "$stage/slice"
  chmod "$mode" "$stage/slice"
  mv "$stage/slice" "$file"
done < <(find "$bundle" -type f -perm +111 -print0)
"$(dirname "$0")/sign-macos-app.sh" "$bundle"
mv "$bundle" "$thin"
printf 'Built %s for %s\n' "$thin" "$arch"
