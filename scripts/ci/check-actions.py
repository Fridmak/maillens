#!/usr/bin/env python3
"""Verify that every third-party action is pinned to a full commit SHA.

The check is intentionally text based: it does not need a YAML parser and it
looks at the same lines a reviewer sees. A local reusable workflow (a value
starting with "./") is allowed without a SHA.
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

USES_RE = re.compile(r"^\s*(?:-\s*)?uses:\s*([^\s#]+)(?:\s*#\s*(.*))?$")
PINNED_RE = re.compile(r"^[^@]+@[0-9a-f]{40}$")


def workflow_files(paths: list[str]) -> list[Path]:
    """Return every workflow file below the given files or directories."""
    files: list[Path] = []
    for raw in paths:
        path = Path(raw)
        if path.is_dir():
            files.extend(sorted(path.rglob("*.yml")))
            files.extend(sorted(path.rglob("*.yaml")))
        elif path.is_file():
            files.append(path)
    return files


def check_file(path: Path) -> list[str]:
    """Return one problem description per unpinned or undocumented action."""
    problems: list[str] = []
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        match = USES_RE.match(line)
        if not match:
            continue
        value, comment = match.group(1), (match.group(2) or "").strip()
        if value.startswith("./"):
            continue
        if not PINNED_RE.match(value):
            problems.append(f"{path}:{number}: action is not pinned to a 40 character SHA: {value}")
            continue
        if not comment.startswith("v"):
            problems.append(f"{path}:{number}: add a version comment next to the SHA, for example '# v1.2.3'")
    return problems


def main() -> int:
    """Run the pin check and return a process exit code."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("paths", nargs="+", help="workflow files or directories to scan")
    args = parser.parse_args()

    files = workflow_files(args.paths)
    if not files:
        print("no workflow files found", file=sys.stderr)
        return 1

    problems: list[str] = []
    for path in files:
        problems.extend(check_file(path))
    if problems:
        for problem in problems:
            print(problem, file=sys.stderr)
        return 1

    print(f"checked {len(files)} workflow file(s): all actions are pinned")
    return 0


if __name__ == "__main__":
    sys.exit(main())
