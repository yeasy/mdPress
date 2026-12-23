#!/usr/bin/env bash
# code-key.sh - print a checksum of every file that can change what mdpress does.
#
# It stands for the state of the working tree, committed or not. Prose and the
# Mac app's Swift sources are left out: tests that read those open them
# themselves, which Go notices.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
sum=(shasum -a 256)
command -v shasum >/dev/null 2>&1 || sum=(sha256sum)
{
  go version
  git ls-files -z -co --exclude-standard -- . \
    ':!docs' ':!.github' ':!*.md' ':!desktop/macos/*.swift' ':!tests/macos' |
    while IFS= read -r -d '' file; do
      if [[ -f "$file" ]]; then printf '%s\0' "$file"; fi
    done | xargs -0 "${sum[@]}"
  # Markdown that the commands read as a book.
  git ls-files -z -co --exclude-standard -- 'tests/*.md' 'examples/*.md' 'internal/*.md' |
    while IFS= read -r -d '' file; do
      if [[ -f "$file" ]]; then printf '%s\0' "$file"; fi
    done | xargs -0 "${sum[@]}"
} | "${sum[@]}" | cut -d' ' -f1
