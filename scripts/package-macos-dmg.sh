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
# A busy Mac can hold the volume hdiutil has just filled ("Resource busy").
for attempt in 1 2 3; do
  hdiutil create -ov -volname mdPress -srcfolder "$folder" -fs HFS+ -format UDZO "$image" >&2 && exit 0
  echo "hdiutil could not create $image (attempt $attempt of 3)." >&2
  sleep $((attempt * 5))
done
exit 1
