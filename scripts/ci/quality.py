#!/usr/bin/env python3
"""Enforce the CI quality thresholds and write a GitHub step summary.

The gate fails closed: a missing or malformed artifact is a failure, not a
pass. Only artifacts produced by the current run are considered, and the
upstream test, Linux security and Windows security job results must all be
successful. The Windows job is a separate report because gosec on Linux cannot
see files behind the `windows` build tag.
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path
from typing import Any

HIGH_SEVERITIES = {"critical", "high"}


def load_json(path: Path) -> Any:
    """Load a JSON document or raise a readable error."""
    with path.open(encoding="utf-8") as handle:
        return json.load(handle)


def coverage_percent(path: Path) -> tuple[float, int, int]:
    """Return coverage, covered statements and total statements.

    Command packages are excluded: cmd/maillens is wiring, flag parsing and
    Win32 glue that unit tests cannot exercise meaningfully. It is covered by
    the build, the Windows smoke test and manual runs, and counting its zero
    statements would only push library coverage below an unrelated threshold.
    """
    covered = 0
    total = 0
    with path.open(encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if not line or line.startswith("mode:"):
                continue
            if line.startswith("github.com/Fridmak/maillens/cmd/"):
                continue
            fields = line.rsplit(" ", 2)
            if len(fields) != 3:
                raise ValueError(f"unexpected coverage line: {line}")
            statements = int(fields[1])
            count = int(fields[2])
            total += statements
            if count > 0:
                covered += statements
    if total == 0:
        raise ValueError("coverage profile has no statements")
    return covered * 100.0 / total, covered, total


def severity_from_tags(tags: Any) -> str:
    """Extract a severity name from a SARIF rule tag list."""
    if not isinstance(tags, list):
        return ""
    for tag in tags:
        if isinstance(tag, str) and tag.lower() in {"critical", "high", "medium", "low"}:
            return tag.lower()
    return ""


def gosec_counts(path: Path) -> tuple[int, int, list[str]]:
    """Return high/critical count, total count and rule names from SARIF."""
    document = load_json(path)
    runs = document.get("runs")
    if not isinstance(runs, list) or not runs:
        raise ValueError("gosec SARIF has no runs")

    high = 0
    total = 0
    rules: list[str] = []
    for run in runs:
        if not isinstance(run, dict):
            continue
        driver = (run.get("tool") or {}).get("driver") or {}
        rule_severity: dict[int, str] = {}
        rule_severity_by_id: dict[str, str] = {}
        for index, rule in enumerate(driver.get("rules") or []):
            if not isinstance(rule, dict):
                continue
            severity = severity_from_tags((rule.get("properties") or {}).get("tags"))
            rule_severity[index] = severity
            rule_id = rule.get("id")
            if isinstance(rule_id, str):
                rule_severity_by_id[rule_id] = severity

        for result in run.get("results") or []:
            if not isinstance(result, dict):
                continue
            total += 1
            rule_id = result.get("ruleId") or ""
            severity = rule_severity_by_id.get(rule_id, "")
            if not severity:
                severity = rule_severity.get(result.get("ruleIndex"), "")
            if not severity:
                properties = result.get("properties") or {}
                severity = str(properties.get("severity") or "").lower()
            if not severity:
                # SARIF level "error" is gosec HIGH or MEDIUM. Without rule
                # metadata fail closed and count it as high.
                severity = "high" if result.get("level") == "error" else ""
            if severity in HIGH_SEVERITIES:
                high += 1
                rules.append(f"{rule_id} ({severity})")
    return high, total, rules


def govulncheck_findings(path: Path) -> tuple[int, list[str]]:
    """Count distinct OSV identifiers in the govulncheck JSON stream."""
    text = path.read_text(encoding="utf-8")
    decoder = json.JSONDecoder()
    index = 0
    findings: dict[str, None] = {}
    while index < len(text):
        while index < len(text) and text[index].isspace():
            index += 1
        if index >= len(text):
            break
        value, index = decoder.raw_decode(text, index)
        if not isinstance(value, dict) or "finding" not in value:
            continue
        finding = value["finding"]
        if not isinstance(finding, dict):
            continue
        osv = finding.get("osv") or finding.get("OSV") or json.dumps(finding, sort_keys=True)
        findings[str(osv)] = None
    return len(findings), sorted(findings)


def gitleaks_findings(path: Path) -> tuple[int, list[str]]:
    """Return the number of findings and their rule IDs from SARIF."""
    document = load_json(path)
    runs = document.get("runs")
    if not isinstance(runs, list) or not runs:
        raise ValueError("gitleaks SARIF has no runs")
    total = 0
    rules: list[str] = []
    for run in runs:
        if not isinstance(run, dict):
            continue
        for result in run.get("results") or []:
            if not isinstance(result, dict):
                continue
            total += 1
            rule = result.get("ruleId") or "secret"
            rules.append(str(rule))
    return total, rules


class Gate:
    """Collect check results and render the final summary."""

    def __init__(self) -> None:
        """Create an empty gate."""
        self.rows: list[tuple[str, bool, str]] = []

    def add(self, name: str, passed: bool, detail: str) -> None:
        """Record one check."""
        self.rows.append((name, passed, detail))

    def failed(self) -> bool:
        """Return True when at least one check failed."""
        return any(not passed for _, passed, _ in self.rows)

    def summary(self) -> str:
        """Render the markdown report."""
        lines = ["## Quality gate", "", "| Check | Result | Detail |", "|---|---|---|"]
        for name, passed, detail in self.rows:
            result = "pass" if passed else "FAIL"
            detail = detail.replace("|", "\\|").replace("\n", " ")
            lines.append(f"| {name} | {result} | {detail} |")
        lines.append("")
        lines.append("**Result: passed**" if not self.failed() else "**Result: FAILED**")
        return "\n".join(lines) + "\n"


def read_exit_code(path: Path) -> int:
    """Read the recorded govulncheck exit code."""
    return int(path.read_text(encoding="utf-8").strip())


def main() -> int:
    """Run the gate and return a process exit code."""
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--test-summary", required=True)
    parser.add_argument("--coverage", required=True)
    parser.add_argument("--gosec", required=True)
    parser.add_argument("--gosec-windows", required=True)
    parser.add_argument("--govulncheck", required=True)
    parser.add_argument("--govulncheck-exit", required=True)
    parser.add_argument("--gitleaks", required=True)
    parser.add_argument("--min-coverage", type=float, default=80.0)
    parser.add_argument("--test-job-result", default="")
    parser.add_argument("--security-job-result", default="")
    parser.add_argument("--windows-job-result", default="")
    parser.add_argument("--summary", default="")
    args = parser.parse_args()

    gate = Gate()

    test_detail = f"test job result: {args.test_job_result or 'missing'}"
    gate.add("Test job", args.test_job_result == "success", test_detail)
    security_detail = f"security job result: {args.security_job_result or 'missing'}"
    gate.add("Security job", args.security_job_result == "success", security_detail)
    windows_detail = f"security-windows job result: {args.windows_job_result or 'missing'}"
    gate.add("Security job (Windows)", args.windows_job_result == "success", windows_detail)

    try:
        summary = load_json(Path(args.test_summary))
        tests = int(summary.get("tests", 0))
        failures = int(summary.get("failures", 0))
        skipped = int(summary.get("skipped", 0))
        passed = tests > 0 and failures == 0
        detail = f"{tests} tests, {failures} failures, {skipped} skipped"
        if tests == 0:
            detail += " (no tests is a failure)"
        gate.add("Tests", passed, detail)
    except (OSError, ValueError, TypeError, json.JSONDecodeError) as exc:
        gate.add("Tests", False, f"cannot read summary: {exc}")

    try:
        percent, covered, total = coverage_percent(Path(args.coverage))
        gate.add(
            "Coverage",
            percent >= args.min_coverage,
            f"{percent:.1f}% ({covered}/{total} statements), minimum {args.min_coverage:.1f}%",
        )
    except (OSError, ValueError) as exc:
        gate.add("Coverage", False, f"cannot read profile: {exc}")

    try:
        high, total, rules = gosec_counts(Path(args.gosec))
        detail = f"{high} high/critical of {total} findings"
        if rules:
            detail += ": " + ", ".join(rules[:5])
        gate.add("gosec", high == 0, detail)
    except (OSError, ValueError, TypeError, json.JSONDecodeError) as exc:
        gate.add("gosec", False, f"cannot read SARIF: {exc}")

    try:
        high, total, rules = gosec_counts(Path(args.gosec_windows))
        detail = f"{high} high/critical of {total} findings"
        if rules:
            detail += ": " + ", ".join(rules[:5])
        gate.add("gosec (Windows build tags)", high == 0, detail)
    except (OSError, ValueError, TypeError, json.JSONDecodeError) as exc:
        gate.add("gosec (Windows build tags)", False, f"cannot read SARIF: {exc}")

    try:
        exit_code = read_exit_code(Path(args.govulncheck_exit))
        count, osv = govulncheck_findings(Path(args.govulncheck))
        if exit_code not in {0, 3}:
            gate.add("govulncheck", False, f"tool exit code {exit_code}")
        elif exit_code == 3 and count == 0:
            gate.add("govulncheck", False, "exit code 3 but no OSV entries parsed")
        elif exit_code == 0 and count > 0:
            gate.add("govulncheck", False, f"exit code 0 but {count} OSV entries found")
        else:
            detail = f"{count} vulnerabilities"
            if osv:
                detail += ": " + ", ".join(osv[:5])
            gate.add("govulncheck", count == 0, detail)
    except (OSError, ValueError, TypeError, json.JSONDecodeError) as exc:
        gate.add("govulncheck", False, f"cannot read report: {exc}")

    try:
        count, rules = gitleaks_findings(Path(args.gitleaks))
        detail = f"{count} leaks"
        if rules:
            detail += ": " + ", ".join(sorted(set(rules))[:5])
        gate.add("Secret scan", count == 0, detail)
    except (OSError, ValueError, TypeError, json.JSONDecodeError) as exc:
        gate.add("Secret scan", False, f"cannot read SARIF: {exc}")

    report = gate.summary()
    print(report)
    if args.summary:
        summary_path = Path(args.summary)
        summary_path.parent.mkdir(parents=True, exist_ok=True)
        summary_path.write_text(report, encoding="utf-8")
    return 1 if gate.failed() else 0


if __name__ == "__main__":
    sys.exit(main())
