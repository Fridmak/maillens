#!/usr/bin/env bash
# Fast checks shared by CI and local development.
#
# Usage: scripts/ci/check.sh [--with-tests] [--with-actionlint]
#
# The script fails on the first broken check. PyYAML is optional: when it is
# missing, the YAML parse is skipped with a warning because actionlint still
# validates workflow syntax in CI.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

with_tests=0
with_actionlint=0
for arg in "$@"; do
  case "$arg" in
    --with-tests) with_tests=1 ;;
    --with-actionlint) with_actionlint=1 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

if [ -n "${PYTHON:-}" ]; then
  python_bin="$PYTHON"
elif command -v python3 >/dev/null 2>&1 && python3 -c 'import sys' >/dev/null 2>&1; then
  python_bin=python3
elif command -v python >/dev/null 2>&1 && python -c 'import sys' >/dev/null 2>&1; then
  python_bin=python
else
  echo "python is required for the pin and YAML checks" >&2
  exit 1
fi

echo "== gofmt =="
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "the following files are not gofmt formatted:" >&2
  echo "$unformatted" >&2
  exit 1
fi

echo "== go vet =="
go vet ./...

echo "== js syntax =="
if command -v node >/dev/null 2>&1; then
  node --check internal/web/assets/run.js
  node --check internal/web/assets/digest.js
  node --check internal/web/assets/sw.js
else
  echo "WARNING: node is not installed, skipping the JS syntax check" >&2
fi

echo "== go mod tidy =="
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cp go.mod go.sum "$tmp"/
go mod tidy
if ! cmp -s "$tmp/go.mod" go.mod || ! cmp -s "$tmp/go.sum" go.sum; then
  echo "go.mod or go.sum is not tidy:" >&2
  diff -u "$tmp/go.mod" go.mod || true
  diff -u "$tmp/go.sum" go.sum || true
  cp "$tmp/go.mod" go.mod
  cp "$tmp/go.sum" go.sum
  exit 1
fi

echo "== action pins =="
"$python_bin" scripts/ci/check-actions.py .github/workflows

echo "== yaml =="
if "$python_bin" -c 'import yaml' >/dev/null 2>&1; then
  "$python_bin" scripts/ci/check-yaml.py .github/workflows/*.yml .github/dependabot.yml
else
  echo "WARNING: PyYAML is not installed, skipping the YAML parse" >&2
fi

if [ "$with_actionlint" -eq 1 ]; then
  echo "== actionlint =="
  if ! command -v actionlint >/dev/null 2>&1; then
    echo "actionlint is not installed: go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12" >&2
    exit 1
  fi
  actionlint -color
fi

if [ "$with_tests" -eq 1 ]; then
  echo "== go test =="
  go test ./... -count=1 -cover
fi

echo "fast checks passed"
