#!/usr/bin/env bash
# Build deterministic Linux and Windows binaries with version metadata.
#
# VERSION, COMMIT and BUILD_DATE can be overridden; by default they come from
# git so two builds of the same commit produce the same bytes.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

out="${OUT_DIR:-dist}"
version="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
commit="${COMMIT:-$(git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)}"
build_date="${BUILD_DATE:-$(git show -s --format=%cI HEAD 2>/dev/null || date -u +%Y-%m-%dT%H:%M:%SZ)}"

mkdir -p "$out"
rm -f "$out"/maillens_* "$out/SHA256SUMS"

ldflags=(
  "-buildid="
  "-X" "main.version=$version"
  "-X" "main.commit=$commit"
  "-X" "main.buildDate=$build_date"
)

targets=(
  "linux amd64"
  "linux arm64"
  "windows amd64"
  "windows arm64"
)

for target in "${targets[@]}"; do
  read -r goos goarch <<<"$target"
  name="maillens_${goos}_${goarch}"
  if [ "$goos" = "windows" ]; then
    name="${name}.exe"
  fi
  echo "building $name"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -buildvcs=false -ldflags "${ldflags[*]}" \
    -o "$out/$name" ./cmd/maillens
done

(
  cd "$out"
  sha256sum maillens_* > SHA256SUMS
)

echo "version: $version"
echo "commit:  $commit"
echo "date:    $build_date"
cat "$out/SHA256SUMS"
