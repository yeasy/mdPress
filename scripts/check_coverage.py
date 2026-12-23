"""Compare Ubuntu Go coverage with the exact base revision in CI."""

import re
import subprocess
import sys
from collections import Counter
from fractions import Fraction
from pathlib import Path

PROJECT_TOLERANCE = Fraction(1, 100)
PATCH_TARGET = Fraction(70, 100)
PATCH_TOLERANCE = Fraction(5, 100)


def changed_lines(diff):
    """Read the new side of zero-context hunks, ignoring deletion-only hunks."""
    changes = set()
    path = None
    for line in diff.splitlines():
        if line.startswith("diff --git "):
            path = None
        elif line.startswith("+++ b/"):
            path = line[6:].rstrip("\t")
        elif line.startswith("@@ "):
            hunk = re.match(r"@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@", line)
            if not hunk:
                raise ValueError(f"Invalid diff hunk: {line}")
            start, count = int(hunk[1]), int(hunk[2] or 1)
            if count and path is None:
                raise ValueError("Missing new file name in diff")
            changes.update((path, n) for n in range(start, start + count))
    return changes


def coverage(profile, changes=()):
    """Use Go's statement weights for totals and count each changed line once."""
    rows = iter(profile.splitlines())
    if next(rows, None) != "mode: atomic":
        raise ValueError("Expected an atomic Go coverage profile")
    covered = total = 0
    patch = {}
    for row in rows:
        block = re.fullmatch(r"github.com/yeasy/mdpress/(.+):(\d+)\.\d+,(\d+)\.(\d+) (\d+) (\d+)", row)
        if not block:
            raise ValueError(f"Invalid coverage record: {row}")
        path, start, end, col, weight, hits = block.groups()
        hit = int(hits) > 0
        total += int(weight)
        if hit:
            covered += int(weight)
        if changes and int(weight):
            # Go's ending position is exclusive. A line can span several blocks.
            for n in range(int(start), int(end) + (int(col) > 1)):
                key = (path, n)
                if key in changes:
                    patch[key] = patch.get(key, False) or hit
    if total == 0:
        raise ValueError("No Go statements in profile")
    return Fraction(covered, total), patch


def require_same_blocks(measured, expected):
    """A failing test can write a full profile. A crashed package may leave a partial one."""
    def blocks(profile):
        coverage(profile)  # Validate the mode, records and nonzero statement count.
        return Counter(row.rsplit(" ", 1)[0] for row in profile.splitlines()[1:])

    if blocks(measured) != blocks(expected):
        raise ValueError("Base coverage is incomplete or has different instrumented blocks")


def measure_base(directory, destination):
    """Measure the exact base without requiring its old assertions to pass."""
    destination = destination.resolve()
    flags = ["go", "test", "-race", "-timeout", "20m", "-covermode=atomic"]
    result = subprocess.run([*flags, f"-coverprofile={destination}", "./..."], cwd=directory)
    if result.returncode == 0:
        return
    if result.returncode != 1:
        result.check_returncode()

    # Build the same packages without running tests to inventory every block.
    # Never use the zero-test hit counts for the coverage comparison.
    inventory = destination.with_suffix(".inventory")
    subprocess.run([*flags, "-run", "^$", f"-coverprofile={inventory}", "./..."],
                   cwd=directory, check=True)
    require_same_blocks(destination.read_text(), inventory.read_text())
    print("::warning::Base tests failed. Verified all coverage blocks and retained the measured hit counts.")


def report(current, base=None, diff=""):
    project, patch = coverage(current, changed_lines(diff))
    lines = ["### Go coverage", "", f"- Project: {float(project):.2%}"]
    failed = False
    if base is not None:
        previous, _ = coverage(base)
        lines.append(f"- Base: {float(previous):.2%} (maximum drop: 1 percentage point)")
        if previous - project > PROJECT_TOLERANCE:
            lines.append("- **Failed**: project coverage dropped too far.")
            failed = True
        if patch:
            hits = sum(patch.values())
            rate = Fraction(hits, len(patch))
            lines.append(f"- Changed lines: {hits}/{len(patch)} ({float(rate):.2%}, target 70%, tolerance 5 points)")
            if rate < PATCH_TARGET - PATCH_TOLERANCE:
                lines.append("- **Failed**: changed-line coverage is below the minimum.")
                failed = True
        else:
            lines.append("- No changed lines in instrumented Go blocks.")
    return "\n".join(lines), failed


if __name__ == "__main__":
    if len(sys.argv) == 4 and sys.argv[1] == "--measure-base":
        measure_base(Path(sys.argv[2]), Path(sys.argv[3]))
        sys.exit(0)

    current = Path("coverage.txt").read_text()
    if len(sys.argv) == 3:
        diff = subprocess.check_output([
            "git", "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff",
            "--unified=0", sys.argv[1], "HEAD", "--", "*.go",
        ], text=True)
        summary, failed = report(current, Path(sys.argv[2]).read_text(), diff)
    elif len(sys.argv) == 1:
        summary, failed = report(current)
    else:
        sys.exit("usage: check_coverage.py [BASE_SHA BASE_PROFILE | --measure-base DIRECTORY BASE_PROFILE]")
    print(summary)
    sys.exit(int(failed))
