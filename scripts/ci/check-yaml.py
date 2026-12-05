#!/usr/bin/env python3
"""Parse YAML files and reject duplicate mapping keys.

PyYAML keeps the last duplicate key silently, which can hide a broken job
definition. This loader fails on duplicates instead. The script is used for
local parity; actionlint performs the deeper workflow validation in CI.
"""

from __future__ import annotations

import argparse
import sys
from pathlib import Path
from typing import Any

try:
    import yaml
except ImportError:  # pragma: no cover - the message is the point
    print("PyYAML is required: python -m pip install pyyaml", file=sys.stderr)
    sys.exit(2)


class UniqueKeyLoader(yaml.SafeLoader):
    """SafeLoader that rejects duplicate keys in the same mapping."""

    def construct_mapping(self, node: yaml.MappingNode, deep: bool = False) -> dict[Any, Any]:
        """Build a mapping and fail when a key appears twice."""
        seen: set[Any] = set()
        for key_node, _ in node.value:
            key = self.construct_object(key_node, deep=deep)
            if key in seen:
                raise yaml.YAMLError(f"duplicate key {key!r} at line {key_node.start_mark.line + 1}")
            seen.add(key)
        return super().construct_mapping(node, deep=deep)


def main() -> int:
    """Parse every argument and return a process exit code."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("paths", nargs="+", help="YAML files to parse")
    args = parser.parse_args()

    failed = False
    for raw in args.paths:
        path = Path(raw)
        try:
            with path.open(encoding="utf-8") as handle:
                document = yaml.load(handle, Loader=UniqueKeyLoader)
        except (OSError, yaml.YAMLError) as exc:
            print(f"{path}: {exc}", file=sys.stderr)
            failed = True
            continue
        if document is None:
            print(f"{path}: empty document", file=sys.stderr)
            failed = True
            continue
        print(f"{path}: ok")

    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
