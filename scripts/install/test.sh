#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$PROJECT_ROOT"
command -v go >/dev/null
docker compose version >/dev/null
go mod download
docker compose --file deploy/compose.test.yml pull
printf 'Ready. Run ./run.sh test all\n'
