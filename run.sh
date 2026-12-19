#!/usr/bin/env bash
set -euo pipefail

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
(cd "$root" && go build -trimpath -o bin/pik ./cmd/pik)
exec "$root/bin/pik" "$@"
