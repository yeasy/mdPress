#!/usr/bin/env python3
"""Typecheck each macOS check in the preview workflow that lists its sources by hand.

A check that names its Swift files breaks when one of them starts using code
from a file it does not name. This finds that in a minute instead of after the
preview build. Run it on a Mac from the repository root:

    python3 scripts/check-macos-test-sources.py
"""

import os
import re
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
WORKFLOW = ROOT / ".github/workflows/macos-preview.yml"


def checks():
    text = WORKFLOW.read_text().replace("\\\n", " ")
    for line in text.splitlines():
        line = line.strip()
        # Checks that build every source, or link against the app built that way,
        # need no list of their own.
        if not line.startswith("swiftc ") or '/desktop/macos/"*.swift' in line or "MDPressCore" in line:
            continue
        files = []
        for match in re.finditer(r'"\$GITHUB_WORKSPACE/([^"]+)"(\{[^}]+\}\.swift)?', line):
            folder, names = match.group(1), match.group(2)
            if names:
                files += [ROOT / f"{folder}{name}.swift" for name in names[1:-len("}.swift")].split(",")]
            else:
                files.append(ROOT / folder)
        output = re.search(r'-o "\$RUNNER_TEMP/([^"]+)"', line)
        yield (output.group(1) if output else line[:60]), files


def typecheck(files):
    if not all(file.exists() for file in files):
        return None
    return subprocess.run(
        ["swiftc", "-parse-as-library", "-typecheck", *map(str, files)],
        capture_output=True, text=True,
    )


def main():
    failed = 0
    listed = list(checks())
    with ThreadPoolExecutor(max(2, (os.cpu_count() or 4) // 2)) as pool:
        results = list(pool.map(lambda check: typecheck(check[1]), listed))
    for (name, files), result in zip(listed, results):
        missing = [str(file.relative_to(ROOT)) for file in files if not file.exists()]
        if missing:
            print(f"::error::{name} names files that do not exist: {', '.join(missing)}")
            failed += 1
            continue
        if result.returncode == 0:
            print(f"ok    {name}")
            continue
        failed += 1
        errors = sorted(set(re.findall(r"error: (.*)", result.stderr)))
        print(f"::error::{name} does not typecheck with the sources it lists: {'; '.join(errors[:5])}")
    if failed:
        print(f"{failed} check(s) need a source added to their list in {WORKFLOW.relative_to(ROOT)}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
