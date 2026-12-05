#!/usr/bin/env bash
# Run MailLens. Extra arguments are passed to the binary.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"
if [[ ! -x dist/maillens ]]; then
    ./scripts/linux/build.sh
fi
exec ./dist/maillens --config config.json "$@"
