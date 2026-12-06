#!/usr/bin/env bash
# Create and push the annotated release tag.
#
# Usage: scripts/ci/tag-release.sh v1.0.7
#
# The script is the only supported way to start a release:
#
#   1. it validates the version format;
#   2. it refuses a tag that already exists locally or on the remote;
#   3. it runs scripts/ci/preflight.sh, which must pass first;
#   4. it creates an annotated tag on HEAD and pushes that single ref once,
#      without --force.
#
# A release tag is immutable. Never delete it, never move it to another commit
# and never push it with --force: the release workflow checks that the tag
# resolves to the commit that triggered the run, and a published release is
# tied to its commit.txt. A broken release is fixed by the next patch version.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

remote="${REMOTE:-origin}"

fail() {
  echo "tag-release: $*" >&2
  exit 1
}

tag="${1:-}"
if [ -z "$tag" ]; then
  echo "usage: $0 vMAJOR.MINOR.PATCH" >&2
  exit 2
fi
if ! [[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  fail "invalid tag $tag: expected vMAJOR.MINOR.PATCH, for example v1.0.7"
fi

if git rev-parse --verify --quiet "refs/tags/$tag" >/dev/null; then
  fail "tag $tag already exists locally; a release tag is never reused"
fi
if [ -n "$(git ls-remote --tags "$remote" "refs/tags/$tag")" ]; then
  fail "tag $tag already exists on $remote; a release tag is never reused"
fi
echo "tag $tag is free locally and on $remote"

echo ""
echo "running the release preflight..."
bash scripts/ci/preflight.sh

echo ""
echo "creating the annotated tag $tag on HEAD"
git tag -a "$tag" -m "MailLens ${tag#v}" HEAD

if ! git push "$remote" "refs/tags/$tag"; then
  echo "tag-release: the push failed; the local tag $tag is kept." >&2
  echo "tag-release: inspect the remote, then remove it with: git tag -d $tag" >&2
  exit 1
fi

echo ""
echo "tag $tag pushed; the Release workflow starts from this tag."
echo "the tag is immutable from now on: publish the next patch version instead of moving it."
