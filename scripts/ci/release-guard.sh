#!/usr/bin/env bash
# Refuse to touch a release that belongs to another commit.
#
# Usage: scripts/ci/release-guard.sh TAG COMMIT
#
# A moved tag is the failure mode this guard exists for: the release workflow
# checks that the tag resolves to the commit that triggered the run, but a tag
# can be moved again between that check and the upload. Every release carries a
# commit.txt asset, so the commit of an existing release is known and a tag that
# now points somewhere else is rejected instead of overwriting the published
# assets.
#
# A draft release is safe to update because it was never published; a published
# release is only accepted when its commit.txt matches COMMIT exactly. A
# published release without commit.txt predates this scheme and is rejected:
# the guard fails closed rather than guessing.
#
# Requires: gh with a token that can read and write releases (GH_TOKEN).
set -euo pipefail

tag="${1:-}"
commit="${2:-}"
if [ -z "$tag" ] || [ -z "$commit" ]; then
  echo "usage: $0 TAG COMMIT" >&2
  exit 2
fi

if ! command -v gh >/dev/null 2>&1; then
  echo "gh is required: https://cli.github.com" >&2
  exit 1
fi

repo="${GH_REPO:-}"
if [ -z "$repo" ]; then
  repo="$(gh repo view --json nameWithOwner --jq .nameWithOwner)"
fi

response=""
if ! response="$(gh api "repos/$repo/releases/tags/$tag" 2>&1)"; then
  case "$response" in
    *"HTTP 404"*)
      echo "release $tag does not exist yet"
      exit 0
      ;;
    *)
      echo "cannot read release $tag: $response" >&2
      exit 1
      ;;
  esac
fi

is_draft="$(gh api "repos/$repo/releases/tags/$tag" --jq .draft)"
asset_id="$(gh api "repos/$repo/releases/tags/$tag" --jq '.assets[] | select(.name == "commit.txt") | .id')"

if [ -z "$asset_id" ]; then
  if [ "$is_draft" = "true" ]; then
    echo "draft release $tag has no commit.txt yet: safe to update"
    exit 0
  fi
  echo "release $tag is published but has no commit.txt asset." >&2
  echo "It predates the commit.txt scheme, so the commit it was built from is unknown." >&2
  echo "Refusing to overwrite it. Publish a new patch tag instead." >&2
  exit 1
fi

published_commit="$(gh api "repos/$repo/releases/assets/$asset_id" -H "Accept: application/octet-stream" | tr -d '[:space:]')"
if [ "$published_commit" != "$commit" ]; then
  echo "release $tag was built from $published_commit, this run builds $commit." >&2
  if [ "$is_draft" = "true" ]; then
    echo "The tag moved while a draft release was in progress. Delete the draft and publish a new patch tag." >&2
  else
    echo "The tag was moved after the release was published. Never move or re-push a release tag." >&2
  fi
  exit 1
fi

echo "release $tag belongs to $commit (draft: $is_draft): safe to update"
