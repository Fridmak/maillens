#!/usr/bin/env bash
# Build the MailLens binary into dist/maillens.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"
mkdir -p dist
go build -o dist/maillens ./cmd/maillens
echo "Built $root/dist/maillens"
