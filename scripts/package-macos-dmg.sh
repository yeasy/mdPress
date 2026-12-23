#!/usr/bin/env bash
# package-macos-dmg.sh APP IMAGE -- pack mdPress.app into a disk image that
# opens as a window with the app beside a link to Applications.
set -euo pipefail

app="${1:?usage: $0 <mdPress.app> <image.dmg>}"
image="${2:?usage: $0 <mdPress.app> <image.dmg>}"
[[ ! -e "$image" ]] || { echo "$image already exists." >&2; exit 1; }

folder="$(mktemp -d)"
trap 'rm -rf "${folder:?}"' EXIT
ditto "$app" "$folder/mdPress.app"
ln -s /Applications "$folder/Applications"
hdiutil create -quiet -volname mdPress -srcfolder "$folder" -fs HFS+ -format UDZO "$image"
