#!/usr/bin/env bash
# require-green-ci.sh SHA -- succeed only when every required CI check on SHA
# concluded "success".
#
# v0.26.1 was tagged on a commit whose CI was red and released anyway, because
# nothing in the release compared the tag with its CI result; the release then
# re-ran the tests itself and failed halfway. The checks now run locally before
# the tag is pushed (see CONTRIBUTING.md), and the last job of the Release
# workflow runs this script: it waits for the checks still running on the
# released commit, then fails unless all of them passed.
#
# The required check names come from main's branch protection and rulesets,
# which the workflow token can read; .github/required-checks.json is the
# fallback when neither yields any (and is kept equal to branch protection).
#
# Env: GITHUB_REPOSITORY, GH_TOKEN (read access to checks and statuses);
# CI_WAIT_SECONDS (default 3600) bounds the wait for pending checks.
set -euo pipefail

sha="${1:?usage: $0 <commit-sha>}"
repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}"
wait_seconds="${CI_WAIT_SECONDS:-3600}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fallback="$root/.github/required-checks.json"

required="$(
  {
    gh api "repos/$repo/branches/main" \
      --jq '.protection.required_status_checks.contexts // [] | .[]' 2>/dev/null || true
    gh api "repos/$repo/rules/branches/main" \
      --jq '.[] | select(.type == "required_status_checks") | .parameters.required_status_checks[].context' 2>/dev/null || true
  } | sed '/^$/d' | sort -u
)"
if [ -n "$required" ]; then
  echo "Required checks (from main's branch protection/rulesets):"
else
  required="$(jq -r '.[]' "$fallback" | sort -u)"
  echo "Branch protection is not readable; required checks from ${fallback#"$root"/}:"
fi
sed 's/^/  - /' <<<"$required"

deadline=$(( $(date +%s) + wait_seconds ))
while :; do
  # filter=latest keeps only the newest run of each check, so a re-run job
  # replaces its failed attempt.
  # A failed API call reads as "nothing reported yet": it can only delay the
  # release until the deadline, never let it through.
  runs="$(gh api --paginate "repos/$repo/commits/$sha/check-runs?filter=latest&per_page=100" \
    --jq '.check_runs[] | [.name, .status, (.conclusion // "")] | @tsv')" || runs=""
  statuses="$(gh api --paginate "repos/$repo/commits/$sha/statuses?per_page=100" \
    --jq '.[] | [.context, .state] | @tsv')" || statuses=""

  pending=() failed=()
  while IFS= read -r name; do
    run="$(awk -F'\t' -v n="$name" '$1 == n { print $2 "\t" $3; exit }' <<<"$runs")"
    if [ -n "$run" ]; then
      status="${run%%$'\t'*}" conclusion="${run#*$'\t'}"
      if [ "$status" != completed ]; then
        pending+=("$name ($status)")
      elif [ "$conclusion" != success ]; then
        failed+=("$name ($conclusion)")
      fi
      continue
    fi
    # Statuses are newest first; the first one for a context is current.
    state="$(awk -F'\t' -v n="$name" '$1 == n { print $2; exit }' <<<"$statuses")"
    case "$state" in
      success) ;;
      "" | pending) pending+=("$name (${state:-not started})") ;;
      *) failed+=("$name ($state)") ;;
    esac
  done <<<"$required"

  if [ "${#failed[@]}" -gt 0 ]; then
    echo "::error::Required CI checks did not pass on $sha: ${failed[*]}. Check whether the fault is real: a job that got no runner only needs a re-run. For a real fault, fix main and release the next patch version; never move a tag."
    exit 1
  fi
  if [ "${#pending[@]}" -eq 0 ]; then
    echo "All required CI checks passed on $sha."
    exit 0
  fi
  if [ "$(date +%s)" -ge "$deadline" ]; then
    echo "::error::Timed out waiting for required CI checks on $sha: ${pending[*]}. CI runs only for commits on main (or a manual CI dispatch); tag a commit that has a CI run."
    exit 1
  fi
  echo "Waiting for: ${pending[*]}"
  sleep 30
done
