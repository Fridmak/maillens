#!/usr/bin/env bash
# Local preflight before a release tag is created.
#
# Usage: scripts/ci/preflight.sh
#
# The script answers one question: can this exact commit be released? It runs
# the same gates as CI, plus the release-specific checks that only make sense
# locally: the commit is the tip of main, develop is not ahead of it, the build
# is reproducible, and a push run of the CI workflow already succeeded for it.
#
# Run it from any directory inside the repository. It never changes tracked
# files: `go mod tidy` runs with -diff and the two verification builds go to
# ignored directories.
#
# Requires: git, gh (authenticated), go, actionlint, staticcheck, gosec,
# govulncheck, gitleaks. Missing tools fail the run with an install command.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

main_branch="${MAIN_BRANCH:-main}"
remote="${REMOTE:-origin}"

fail() {
  echo "" >&2
  echo "preflight: $*" >&2
  exit 1
}

step() {
  printf '\n== %s ==\n' "$*"
}

need() {
  command -v "$1" >/dev/null 2>&1 || fail "$1 is not installed: $2"
}

# version_at_least A B succeeds when version A is not older than version B.
version_at_least() {
  local -a left right
  local index
  IFS=. read -r -a left <<<"$1"
  IFS=. read -r -a right <<<"$2"
  for index in 0 1 2; do
    if (( ${left[index]:-0} > ${right[index]:-0} )); then return 0; fi
    if (( ${left[index]:-0} < ${right[index]:-0} )); then return 1; fi
  done
  return 0
}

step "Tools"
need git "https://git-scm.com/downloads"
need go "https://go.dev/dl/"
need gh "https://cli.github.com"
need actionlint "go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12"
need staticcheck "go install honnef.co/go/tools/cmd/staticcheck@v0.8.2"
need gosec "go install github.com/securego/gosec/v2/cmd/gosec@v2.30.0"
need govulncheck "go install golang.org/x/vuln/cmd/govulncheck@v1.10.0"
need gitleaks "go install github.com/zricethezav/gitleaks/v8@v8.30.1"
gh auth status >/dev/null 2>&1 || fail "gh is not authenticated: run gh auth login"
echo "all required tools are available"

step "Go toolchain"
required_go="$(sed -n 's/^go \([0-9][0-9.]*\)$/\1/p' go.mod | head -n 1)"
[ -n "$required_go" ] || fail "cannot read the go directive from go.mod"
# `go version` reports the toolchain the build would actually use: with the
# default GOTOOLCHAIN=auto Go switches to the version from go.mod and downloads
# it when needed, so the preflight checks the same release as CI instead of the
# binary that happens to be first in PATH.
installed_go="$(go version | sed -n 's/^go version go\([0-9][0-9.]*\).*/\1/p')"
[[ "$installed_go" =~ ^[0-9]+\.[0-9]+(\.[0-9]+)?$ ]] || fail "cannot parse the local Go version: $(go version)"
version_at_least "$installed_go" "$required_go" ||
  fail "go.mod requires Go $required_go, the effective toolchain is $installed_go"
echo "go.mod requires Go $required_go, the effective toolchain is $installed_go"

step "Working tree"
tracked_changes="$(git status --porcelain --untracked-files=no)"
if [ -n "$tracked_changes" ]; then
  printf '%s\n' "$tracked_changes" >&2
  fail "the working tree has uncommitted changes; a release is built from a commit, not from an editor"
fi
untracked="$(git status --porcelain --untracked-files=normal | sed -n 's/^?? //p')"
if [ -n "$untracked" ]; then
  echo "note: untracked files are not part of the release:"
  printf '  %s\n' "$untracked"
fi
echo "tracked files are clean"

step "Sync with $remote"
git fetch --quiet "$remote" --prune --tags || fail "cannot fetch from $remote"
head_sha="$(git rev-parse HEAD)"
main_sha="$(git rev-parse "$remote/$main_branch")"
[ "$head_sha" = "$main_sha" ] ||
  fail "HEAD is $head_sha but $remote/$main_branch is $main_sha; release from the tip of $main_branch"
echo "HEAD equals $remote/$main_branch ($head_sha)"

if git rev-parse --verify --quiet "$remote/develop" >/dev/null; then
  develop_ahead="$(git rev-list --count "$remote/$main_branch..$remote/develop")"
  [ "$develop_ahead" -eq 0 ] ||
    fail "$remote/develop has $develop_ahead commit(s) not on $main_branch; merge develop into $main_branch first"
  echo "$remote/develop has no commits missing from $main_branch"
fi

step "gofmt"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  printf '%s\n' "$unformatted" >&2
  fail "gofmt found unformatted files"
fi
echo "gofmt is clean"

step "go vet"
go vet ./...
echo "go vet passed"

step "go mod tidy"
# -diff never rewrites go.mod or go.sum; it prints what tidy would change.
if ! tidy_diff="$(go mod tidy -diff 2>&1)"; then
  printf '%s\n' "$tidy_diff" >&2
  fail "go.mod or go.sum is not tidy: run go mod tidy"
fi
echo "go.mod and go.sum are tidy"

step "actionlint"
actionlint -color
echo "workflows are valid"

step "staticcheck"
staticcheck ./...
echo "staticcheck passed"

step "gosec"
# The same filter as the Windows CI job: high severity with at least medium
# confidence. This is what catches the Win32-only code that a Linux run cannot
# see, and G115 is HIGH severity with MEDIUM confidence.
gosec -tests=false -severity high -confidence medium ./...
echo "gosec passed"

step "govulncheck"
govulncheck ./...
echo "govulncheck passed"

step "gitleaks"
gitleaks git --no-banner --redact --config .gitleaks.toml --exit-code 1 .
echo "gitleaks found no secrets"

step "Reproducible build"
# Both builds use dist/, which is ignored by git, and are removed afterwards.
mkdir -p dist
first="dist/preflight-first"
second="dist/preflight-second"
cleanup() { rm -rf "$first" "$second"; }
trap cleanup EXIT
OUT_DIR="$first" bash scripts/ci/build.sh >/dev/null
OUT_DIR="$second" bash scripts/ci/build.sh >/dev/null
( cd "$first" && sha256sum -c SHA256SUMS >/dev/null ) || fail "the first build does not match its own SHA256SUMS"
( cd "$second" && sha256sum -c SHA256SUMS >/dev/null ) || fail "the second build does not match its own SHA256SUMS"
if ! diff -u "$first/SHA256SUMS" "$second/SHA256SUMS"; then
  fail "two builds of $head_sha produced different bytes"
fi
echo "two builds produced identical SHA256SUMS:"
sed 's/^/  /' "$first/SHA256SUMS"

step "CI for $head_sha"
ci_success="$(gh run list --workflow ci.yml --commit "$head_sha" --limit 50 \
  --json event,conclusion --jq '[.[] | select(.event == "push" and .conclusion == "success")] | length')"
if [ "$ci_success" -eq 0 ]; then
  echo "observed runs of ci.yml for $head_sha:" >&2
  gh run list --workflow ci.yml --commit "$head_sha" --limit 50 \
    --json event,status,conclusion,url \
    --jq '.[] | "  \(.event) \(.status) \(.conclusion // "-") \(.url)"' >&2
  fail "no successful push run of ci.yml for $head_sha; push it and wait for CI"
fi
echo "push run of ci.yml for $head_sha is green"

printf '\npreflight passed: %s is ready for a release tag\n' "$head_sha"
