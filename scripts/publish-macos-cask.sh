#!/usr/bin/env bash
set -euo pipefail

tap="repos/yeasy/homebrew-tap"
cask="Casks/mdpress-desktop.rb"
formula="Formula/mdpress.rb"
version="${GITHUB_REF_NAME#v}"

[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
# The checksum of a published ZIP, once checksums.txt agrees with it.
digest() {
  local archive="mdPress-macOS-$version$1.zip" sum
  sum="$(sha256sum "published/$archive" | cut -d' ' -f1)"
  grep -Fxq "$sum  $archive" published/checksums.txt || {
    printf 'checksums.txt does not match %s.\n' "$archive" >&2
    return 1
  }
  printf '%s' "$sum"
}
universal="$(digest "")"
arm64="$(digest -arm64)"
x86_64="$(digest -x86_64)"
sed -e "s/@VERSION@/$version/g" -e "s/@SHA256@/$universal/g" \
  -e "s/@SHA256_ARM64@/$arm64/g" -e "s/@SHA256_X86_64@/$x86_64/g" \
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
