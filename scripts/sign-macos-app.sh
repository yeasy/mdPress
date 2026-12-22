#!/usr/bin/env bash
# Sign an assembled mdPress.app, nested code first, and verify the result.
# MDPRESS_SIGN_IDENTITY names a Developer ID. Without it the signature is ad
# hoc, which is for local testing and releases without notarization.
set -euo pipefail

if [[ $# -ne 1 ]]; then
  printf 'Usage: %s path/to/mdPress.app\n' "$0" >&2
  exit 2
fi
desktop="$(cd "$(dirname "$0")/.." && pwd -P)/desktop/macos"
bundle="$1"
helpers="$bundle/Contents/Helpers"

if [[ -n "${MDPRESS_SIGN_IDENTITY:-}" ]]; then
  signature=(--sign "$MDPRESS_SIGN_IDENTITY" --options runtime --timestamp)
else
  signature=(--sign - --timestamp=none)
fi
codesign --force "${signature[@]}" "$helpers/mdpress"
codesign --force "${signature[@]}" "$helpers/mdpress-webkit"
codesign --force "${signature[@]}" --entitlements "$desktop/ReadingShare.entitlements" "$helpers/ReadingShare.app"
codesign --force "${signature[@]}" "$bundle"
codesign --verify --deep --strict "$bundle"
