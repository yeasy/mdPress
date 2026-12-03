#!/usr/bin/env bash
set -euo pipefail

tap="repos/yeasy/homebrew-tap"
cask="Casks/mdpress-desktop.rb"
formula="Formula/mdpress.rb"
version="${GITHUB_REF_NAME#v}"
archive="mdPress-macOS-$version.zip"

[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
digest="$(sha256sum "published/$archive" | cut -d' ' -f1)"
grep -Fx "$digest  $archive" published/checksums.txt
sed -e "s/@VERSION@/$version/g" -e "s/@SHA256@/$digest/g" \
  "packaging/homebrew/mdpress-desktop.rb.in" > "$RUNNER_TEMP/mdpress-desktop.rb"

parent="$(gh api "$tap/git/ref/heads/main" --jq .object.sha)"
state="$(gh api "$tap/git/trees/$parent?recursive=1")"
jq -e '.truncated == false' <<< "$state" > /dev/null

# A rerun or a backport must leave the latest stable release in the tap.
latest="$(gh release view --repo "$GITHUB_REPOSITORY" --json tagName --jq .tagName)"
[[ "$latest" == "$GITHUB_REF_NAME" ]] || exit 0
base_tree="$(jq -r .sha <<< "$state")"
previous_cask="$(jq -r --arg path "$cask" '.tree[] | select(.path == $path).sha' <<< "$state")"
previous_formula="$(jq -r --arg path "$formula" '.tree[] | select(.path == $path).sha' <<< "$state")"
if [[ "$previous_cask" == "$(git hash-object "$RUNNER_TEMP/mdpress-desktop.rb")" && -z "$previous_formula" ]]; then
  exit 0
fi

# Replace the Cask and retire the build-from-source Formula in one tap commit.
tree="$(jq -n --arg base "$base_tree" --arg cask "$cask" --arg formula "$formula" \
  --arg old_formula "$previous_formula" --rawfile content "$RUNNER_TEMP/mdpress-desktop.rb" '
    {base_tree: $base, tree: (
      [{path: $cask, mode: "100644", type: "blob", content: $content}]
      + if $old_formula == "" then [] else [{path: $formula, mode: "100644", type: "blob", sha: null}] end
    )}
  ' | gh api --method POST "$tap/git/trees" --input - --jq .sha)"
commit="$(jq -n --arg tree "$tree" --arg parent "$parent" --arg message "Update mdPress desktop app to $version" \
  '{tree: $tree, parents: [$parent], message: $message}' |
  gh api --method POST "$tap/git/commits" --input - --jq .sha)"
gh api --method PATCH "$tap/git/refs/heads/main" -f "sha=$commit" --silent
