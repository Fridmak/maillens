#!/usr/bin/env bash
# Run vet and the full test suite with coverage.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"
go vet ./...
go test ./... -count=1 -cover
