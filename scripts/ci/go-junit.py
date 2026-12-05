#!/usr/bin/env python3
"""Convert a `go test -json` stream into JUnit XML and a summary JSON.

The raw stream is still uploaded as an artifact. The JUnit file is for humans
and CI dashboards, while the summary is the machine-readable input of the
quality gate. Non-JSON stderr lines are preserved in <system-err>; they are not
treated as failures because `go` may print download progress there.
"""

from __future__ import annotations

import argparse
import json
import re
import sys
import xml.etree.ElementTree as ET
from pathlib import Path
from typing import Any

INVALID_XML = re.compile(r"[\x00-\x08\x0b\x0c\x0e-\x1f]")


def clean(value: str) -> str:
    """Remove characters that are not allowed in XML 1.0."""
    return INVALID_XML.sub("", value)


def parse_stream(path: Path) -> tuple[list[dict[str, Any]], list[str]]:
    """Return test events and any lines that were not JSON objects."""
    events: list[dict[str, Any]] = []
    noise: list[str] = []
    with path.open(encoding="utf-8", errors="replace") as handle:
        for line in handle:
            line = line.rstrip("\n")
            if not line.strip():
                continue
            try:
                event = json.loads(line)
            except json.JSONDecodeError:
                noise.append(line)
                continue
            if isinstance(event, dict):
                events.append(event)
            else:
                noise.append(line)
    return events, noise


def collect(events: list[dict[str, Any]]) -> dict[str, Any]:
    """Fold events into one record per package and test, keeping order."""
    tests: dict[tuple[str, str], dict[str, Any]] = {}
    packages: list[str] = []
    package_status: dict[str, str] = {}
    package_output: dict[str, list[str]] = {}

    for event in events:
        package = event.get("Package") or ""
        test = event.get("Test") or ""
        action = event.get("Action") or ""
        elapsed = event.get("Elapsed")

        if package and package not in packages:
            packages.append(package)

        if not test:
            if action in {"pass", "fail", "skip"}:
                package_status[package] = action
            if action == "output":
                package_output.setdefault(package, []).append(str(event.get("Output") or ""))
            continue

        key = (package, test)
        record = tests.get(key)
        if record is None:
            record = {
                "package": package,
                "test": test,
                "status": "run",
                "elapsed": 0.0,
                "output": [],
            }
            tests[key] = record
        if isinstance(elapsed, (int, float)):
            record["elapsed"] = max(record["elapsed"], float(elapsed))
        if action in {"run", "pass", "fail", "skip"}:
            record["status"] = action
        if action == "output":
            record["output"].append(str(event.get("Output") or ""))

    return {
        "tests": tests,
        "packages": packages,
        "package_status": package_status,
        "package_output": package_output,
    }


def build_report(collected: dict[str, Any]) -> tuple[ET.ElementTree, dict[str, Any]]:
    """Build the JUnit tree and the summary dictionary."""
    tests: dict[tuple[str, str], dict[str, Any]] = collected["tests"]
    package_status: dict[str, str] = collected["package_status"]
    package_output: dict[str, list[str]] = collected["package_output"]

    by_package: dict[str, list[dict[str, Any]]] = {}
    for record in tests.values():
        by_package.setdefault(record["package"], []).append(record)

    suites: list[dict[str, Any]] = []
    total_tests = total_failures = total_skipped = 0
    total_time = 0.0

    for package in collected["packages"]:
        records = by_package.get(package, [])
        cases: list[dict[str, Any]] = []
        for record in records:
            status = record["status"]
            if status == "run":
                status = "fail"
                record["output"].append("test did not finish\n")
            cases.append(record)

        failed_cases = [case for case in cases if case["status"] == "fail"]
        if package_status.get(package) == "fail" and not failed_cases:
            cases.append(
                {
                    "package": package,
                    "test": "package",
                    "status": "fail",
                    "elapsed": 0.0,
                    "output": ["package failed before or after its tests, see the raw log\n"],
                }
            )
            failed_cases = [cases[-1]]

        skipped = sum(1 for case in cases if case["status"] == "skip")
        failures = len(failed_cases)
        passed = len(cases) - failures - skipped
        elapsed = sum(float(case["elapsed"]) for case in cases)

        suites.append(
            {
                "name": package,
                "tests": len(cases),
                "failures": failures,
                "skipped": skipped,
                "passed": passed,
                "time": elapsed,
                "cases": cases,
                "output": "".join(package_output.get(package, [])),
            }
        )
        total_tests += len(cases)
        total_failures += failures
        total_skipped += skipped
        total_time += elapsed

    root = ET.Element(
        "testsuites",
        {
            "name": "go test",
            "tests": str(total_tests),
            "failures": str(total_failures),
            "skipped": str(total_skipped),
            "time": f"{total_time:.3f}",
        },
    )
    for suite in suites:
        suite_element = ET.SubElement(
            root,
            "testsuite",
            {
                "name": suite["name"],
                "tests": str(suite["tests"]),
                "failures": str(suite["failures"]),
                "skipped": str(suite["skipped"]),
                "time": f"{suite['time']:.3f}",
            },
        )
        if suite["output"]:
            ET.SubElement(suite_element, "system-out").text = clean(suite["output"])
        for case in suite["cases"]:
            case_element = ET.SubElement(
                suite_element,
                "testcase",
                {
                    "classname": case["package"],
                    "name": case["test"],
                    "time": f"{float(case['elapsed']):.3f}",
                },
            )
            output = clean("".join(case["output"]))
            if case["status"] == "fail":
                failure = ET.SubElement(
                    case_element,
                    "failure",
                    {"message": "test failed"},
                )
                failure.text = output
            elif case["status"] == "skip":
                ET.SubElement(case_element, "skipped")
            if output and case["status"] != "fail":
                ET.SubElement(case_element, "system-out").text = output

    summary = {
        "tests": total_tests,
        "failures": total_failures,
        "skipped": total_skipped,
        "passed": total_tests - total_failures - total_skipped,
        "time": round(total_time, 3),
        "packages": [
            {
                "name": suite["name"],
                "tests": suite["tests"],
                "failures": suite["failures"],
                "skipped": suite["skipped"],
                "passed": suite["passed"],
                "time": round(suite["time"], 3),
            }
            for suite in suites
        ],
    }
    return ET.ElementTree(root), summary


def main() -> int:
    """Convert the input file and return a process exit code."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", required=True, help="go test -json output")
    parser.add_argument("--junit", required=True, help="JUnit XML output path")
    parser.add_argument("--summary", required=True, help="summary JSON output path")
    args = parser.parse_args()

    input_path = Path(args.input)
    if not input_path.is_file():
        print(f"input not found: {input_path}", file=sys.stderr)
        return 1

    events, noise = parse_stream(input_path)
    collected = collect(events)
    tree, summary = build_report(collected)

    junit_path = Path(args.junit)
    junit_path.parent.mkdir(parents=True, exist_ok=True)
    tree.write(junit_path, encoding="utf-8", xml_declaration=True)
    if noise:
        # Keep unexpected stderr next to the JUnit file for debugging.
        noise_path = junit_path.with_name("go-test-stderr.txt")
        noise_path.write_text("\n".join(noise) + "\n", encoding="utf-8")

    summary_path = Path(args.summary)
    summary_path.parent.mkdir(parents=True, exist_ok=True)
    summary_path.write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")

    print(
        f"{summary['tests']} tests, {summary['failures']} failures, "
        f"{summary['skipped']} skipped, {summary['passed']} passed"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
