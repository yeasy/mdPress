#!/usr/bin/env bash
# Build a local macOS app containing the mdPress publishing engine.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd -P)"
if [[ $# -gt 1 ]]; then
  printf 'Usage: %s [path/to/mdPress.app]\n' "$0" >&2
  exit 2
fi
if [[ $(uname -s) != Darwin ]]; then
  printf 'Build mdPress.app on macOS with Go and the Xcode command line tools.\n' >&2
  exit 1
fi

app="${1:-"$root/_output/desktop/mdPress.app"}"
[[ "$app" = /* ]] || app="$PWD/$app"
if [[ "$app" != *.app ]]; then
  printf 'The output path must end in .app.\n' >&2
  exit 2
fi
if [[ -e "$app" || -L "$app" ]]; then
  printf 'An item already exists at %s. Choose a different output path.\n' "$app" >&2
  exit 1
fi

desktop="$root/desktop/macos"
version="$(sed -n 's/^const defaultVersion = "\(.*\)"$/\1/p' "$root/cmd/root.go")"
short_version="${version%%-*}"
[[ "$short_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || {
  printf 'Could not read a macOS-compatible version from cmd/root.go.\n' >&2
  exit 1
}

parent="$(dirname "$app")"
mkdir -p "$parent"
stage="$(mktemp -d "$parent/.mdpress-app.XXXXXX")"
trap 'rm -rf "$stage"' EXIT
bundle="$stage/mdPress.app"
contents="$bundle/Contents"
mkdir -p "$contents/"{MacOS,Helpers,Resources/Licenses}
share_bundle="$contents/Helpers/ReadingShare.app"
share_executable="$share_bundle/Contents/MacOS/mdpress-share-server"
mkdir -p "$(dirname "$share_executable")"
cp "$desktop/ReadingShare-Info.plist" "$share_bundle/Contents/Info.plist"
install -m 755 "$desktop/mdpress-desktop" "$contents/Resources/mdpress-desktop"
cp "$desktop/Info.plist" "$contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$short_version" "$contents/Info.plist"
# The build number must rise with every release: macOS and Homebrew compare it
# to decide which copy of the app is newer.
plutil -replace CFBundleVersion -string "$short_version" "$contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$short_version" "$share_bundle/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$short_version" "$share_bundle/Contents/Info.plist"
minimum_macos="$(plutil -extract LSMinimumSystemVersion raw "$contents/Info.plist")"
cp "$root"/LICENSE* "$root"/internal/pdf/fonts/OFL-*.txt "$contents/Resources/Licenses/"
mkdir "$contents/Resources/LivePreview"
cp "$desktop/live-preview/"{index.html,editor.css,editor.bundle.js} "$contents/Resources/LivePreview/"
cp "$desktop/live-preview/THIRD-PARTY-NOTICES.txt" "$contents/Resources/Licenses/LivePreview.txt"
# Live Preview draws Mermaid diagrams with the same release the CLI embeds.
cp "$root/internal/mermaid/assets/mermaid.min.js" "$contents/Resources/LivePreview/"
cp "$root/internal/mermaid/assets/LICENSE" "$contents/Resources/Licenses/Mermaid.txt"

# Reuse the project mark for the Finder and Dock icon.
mkdir "$stage/AppIcon.iconset"
for size in 16 32 128 256 512; do
  sips -s format png -z "$size" "$size" "$root/docs/assets/logo.png" \
    --out "$stage/AppIcon.iconset/icon_${size}x${size}.png" >/dev/null
  double=$((2 * size))
  sips -s format png -z "$double" "$double" "$root/docs/assets/logo.png" \
    --out "$stage/AppIcon.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil --convert icns --output "$contents/Resources/AppIcon.icns" "$stage/AppIcon.iconset"

# Go's amd64 and Swift's x86_64 are the same Intel architecture.
arches=(arm64 amd64)
if [[ "${MDPRESS_NATIVE_BUILD:-}" == 1 ]]; then
  arches=("$(go env GOARCH)")
fi
# Build each architecture at the same time: the slices share nothing until lipo.
build_arch() (
  set -euo pipefail
  go_arch="$1"
  swift_arch="$go_arch"
  [[ "$go_arch" != amd64 ]] || swift_arch=x86_64
  cd "$root"
  CGO_ENABLED=0 GOOS=darwin GOARCH="$go_arch" \
    go build -trimpath -ldflags='-s -w' -o "$stage/engine-$go_arch" .
  CGO_ENABLED=0 GOOS=darwin GOARCH="$go_arch" \
    go build -trimpath -ldflags='-s -w' -o "$stage/share-$go_arch" ./cmd/mdpress-share-server
  xcrun --sdk "${SDKROOT:-macosx}" swiftc -parse-as-library -O \
    -target "$swift_arch-apple-macosx$minimum_macos" "$desktop/"*.swift \
    -o "$stage/launcher-$go_arch"
  # Draws Mermaid diagrams and prints PDFs for the engine with WebKit, so
  # builds need no Chrome.
  xcrun --sdk "${SDKROOT:-macosx}" swiftc -parse-as-library -O \
    -target "$swift_arch-apple-macosx$minimum_macos" "$desktop/webkit-helper/"*.swift \
    -o "$stage/webkit-$go_arch"
)
builds=()
for go_arch in "${arches[@]}"; do
  build_arch "$go_arch" >"$stage/build-$go_arch.log" 2>&1 &
  builds+=("$!")
done
failed=()
for index in "${!arches[@]}"; do
  wait "${builds[$index]}" || failed+=("${arches[$index]}")
  cat "$stage/build-${arches[$index]}.log"
done
if [[ ${#failed[@]} -gt 0 ]]; then
  printf 'The %s build failed. Its output is above.\n' "${failed[*]}" >&2
  exit 1
fi
if [[ ${#arches[@]} == 1 ]]; then
  mv "$stage/engine-${arches[0]}" "$contents/Helpers/mdpress"
  mv "$stage/share-${arches[0]}" "$share_executable"
  mv "$stage/launcher-${arches[0]}" "$contents/MacOS/MDPress"
  mv "$stage/webkit-${arches[0]}" "$contents/Helpers/mdpress-webkit"
else
  xcrun lipo -create "$stage"/engine-{arm64,amd64} -output "$contents/Helpers/mdpress"
  xcrun lipo -create "$stage"/share-{arm64,amd64} -output "$share_executable"
  xcrun lipo -create "$stage"/launcher-{arm64,amd64} -output "$contents/MacOS/MDPress"
  xcrun lipo -create "$stage"/webkit-{arm64,amd64} -output "$contents/Helpers/mdpress-webkit"
fi

# Sign nested code first. Ad-hoc signing is for local testing only.
if [[ -n "${MDPRESS_SIGN_IDENTITY:-}" ]]; then
  signature=(--sign "$MDPRESS_SIGN_IDENTITY" --options runtime --timestamp)
else
  signature=(--sign - --timestamp=none)
fi
codesign --force "${signature[@]}" "$contents/Helpers/mdpress"
codesign --force "${signature[@]}" "$contents/Helpers/mdpress-webkit"
codesign --force "${signature[@]}" --entitlements "$desktop/ReadingShare.entitlements" "$share_bundle"
codesign --force "${signature[@]}" "$bundle"
codesign --verify --deep --strict "$bundle"

mv "$bundle" "$app"
printf 'Built %s\n' "$app"
if [[ -z "${MDPRESS_SIGN_IDENTITY:-}" ]]; then
  printf 'Signed locally on this Mac. Use Developer ID signing and notarization when distributing a prebuilt app.\n'
fi
