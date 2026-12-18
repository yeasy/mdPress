#!/usr/bin/env bash
# publish-cli-cask.sh CASK-FILE -- push the GoReleaser-generated CLI cask to
# yeasy/homebrew-tap as Casks/mdpress-cli.rb.
#
# GoReleaser used to push the cask itself, which put the tap PAT in the
# environment of the job that builds the release and runs its before-hooks.
# GoReleaser now only writes the file (skip_upload in .goreleaser.yml); the
# Release workflow's homebrew-tap job, which runs nothing else, pushes it.
#
# Env: GH_TOKEN (contents: write on yeasy/homebrew-tap), GITHUB_REF_NAME,
# GITHUB_REPOSITORY.
set -euo pipefail

src="${1:?usage: $0 <generated cask file>}"
tap="repos/yeasy/homebrew-tap"
path="Casks/mdpress-cli.rb"

grep -Fq "version \"${GITHUB_REF_NAME#v}\"" "$src" || {
  echo "::error::$src is not the cask for ${GITHUB_REF_NAME}" >&2
  exit 1
}

# A rerun or a backport must leave the latest release in the tap.
latest="$(gh release view --repo "$GITHUB_REPOSITORY" --json tagName --jq .tagName)"
[[ "$latest" == "$GITHUB_REF_NAME" ]] || { echo "$GITHUB_REF_NAME is not the latest release ($latest); tap unchanged"; exit 0; }

current="$(gh api "$tap/contents/$path?ref=main" --jq .sha 2>/dev/null || true)"
if [[ -n "$current" && "$current" == "$(git hash-object "$src")" ]]; then
  echo "$path is already up to date"
  exit 0
fi

args=(--method PUT "$tap/contents/$path"
  -f "message=Brew cask update for mdpress-cli version $GITHUB_REF_NAME"
  -f "content=$(base64 < "$src" | tr -d '\n')"
  -f "branch=main")
[[ -z "$current" ]] || args+=(-f "sha=$current")
gh api "${args[@]}" --silent
echo "Pushed $path for $GITHUB_REF_NAME"
