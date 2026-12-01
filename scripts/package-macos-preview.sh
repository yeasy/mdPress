#!/usr/bin/env bash
# Package an existing macOS preview bundle and its first-open guide.
set -euo pipefail

if [[ $# -ne 2 ]]; then
  printf 'Usage: %s path/to/mdPress.app path/to/preview.zip\n' "$0" >&2
  exit 2
fi
if [[ $(uname -s) != Darwin ]]; then
  printf 'Package the mdPress desktop preview on macOS.\n' >&2
  exit 1
fi

root="$(cd "$(dirname "$0")/.." && pwd -P)"
app="$1"
archive="$2"
[[ "$app" = /* ]] || app="$PWD/$app"
[[ "$archive" = /* ]] || archive="$PWD/$archive"
checksum="$archive.sha256"
guide="$root/desktop/macos/first-open.html"
if [[ "$app" != *.app || ! -x "$app/Contents/MacOS/MDPress" || ! -x "$app/Contents/Helpers/mdpress" ]]; then
  printf 'Choose an mdPress.app built by scripts/build-macos-app.sh.\n' >&2
  exit 2
fi
if [[ "$archive" != *.zip ]]; then
  printf 'The destination path must end in .zip.\n' >&2
  exit 2
fi
if [[ -e "$archive" || -L "$archive" || -e "$checksum" || -L "$checksum" ]]; then
  printf 'An archive or checksum already exists at %s. Choose a different path.\n' "$archive" >&2
  exit 1
fi
if [[ ! -s "$guide" ]]; then
  printf 'The first-open guide is missing at %s.\n' "$guide" >&2
  exit 1
fi

app="$(cd "$app" && pwd -P)"
parent="$(dirname "$archive")"
existing_parent="$parent"
while [[ ! -d "$existing_parent" ]]; do
  existing_parent="$(dirname "$existing_parent")"
done
existing_parent="$(cd "$existing_parent" && pwd -P)"
if [[ "$existing_parent" = "$app" || "$existing_parent" = "$app/"* ]]; then
  printf 'Choose a destination outside mdPress.app.\n' >&2
  exit 2
fi

codesign --verify --deep --strict "$app"
name="$(basename "$archive")"
mkdir -p "$parent"
stage="$(mktemp -d "$parent/.mdpress-preview.XXXXXX")"
cleanup() {
  # If publication stopped after linking the checksum, remove only our link.
  if [[ "$stage/$name.sha256" -ef "$checksum" && ! "$stage/$name" -ef "$archive" ]]; then
    rm "$checksum"
  fi
  rm -rf "$stage"
}
trap cleanup EXIT

preview='mdPress Preview'
guide_name='打开 mdPress.html'
mkdir "$stage/$preview" "$stage/verified"
ditto "$app" "$stage/$preview/mdPress.app"
cp "$guide" "$stage/$preview/$guide_name"
ditto -c -k --sequesterRsrc --keepParent "$stage/$preview" "$stage/$name"

# Check the bundle and instructions as they will appear after extraction.
ditto -x -k "$stage/$name" "$stage/verified"
codesign --verify --deep --strict "$stage/verified/$preview/mdPress.app"
cmp -s "$guide" "$stage/verified/$preview/$guide_name"
(
  cd "$stage"
  shasum -a 256 -- "$name" > "$name.sha256"
)

# Stage beside the destination so the links publish complete files and fail
# on collisions. Publish the ZIP last, when its checksum is ready.
ln "$stage/$name.sha256" "$parent"
ln "$stage/$name" "$parent"
printf 'Built %s\nSHA-256: %s\n' "$archive" "$checksum"
