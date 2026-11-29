#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$PROJECT_ROOT"
mode=${1:-all}
shift "$(( $# > 0 ? 1 : 0 ))"
if [[ $mode == unit ]]; then
    exec go test -race "$@" ./...
fi
[[ $mode == all || $mode == integration || $mode == benchmark ]] || { printf 'Choose all, unit, integration or benchmark.\n' >&2; exit 2; }
if [[ $mode == benchmark && ${GITHUB_ACTIONS:-} != true ]]; then
    printf 'Run the manual Chart benchmarks workflow on GitHub Actions; heavy benchmarks are disabled locally.\n' >&2
    exit 2
fi
project="price-api-test-$$"
compose=(docker compose --project-name "$project" --file deploy/compose.test.yml)
if [[ $mode == benchmark ]]; then
    compose+=(--file deploy/compose.benchmark.yml)
fi
cleanup() { "${compose[@]}" down --volumes --remove-orphans; }
trap cleanup EXIT
"${compose[@]}" up --detach --wait --wait-timeout 120
pg_address=$("${compose[@]}" port postgres 5432)
redis_address=$("${compose[@]}" port redis 6379)
nats_address=$("${compose[@]}" port nats 4222)
export TEST_PRICE_POSTGRES_URL="postgres://price:price@$pg_address/price?sslmode=disable"
export TEST_PRICE_REDIS_URL="redis://$redis_address/0"
export TEST_PRICE_JOBS_URL="redis://$redis_address/1"
export TEST_PRICE_NATS_URL="nats://$nats_address"
if [[ $mode == benchmark ]]; then
    # Race instrumentation is for correctness checks, not performance measurements.
    go test -p 1 -tags=integration -run '^$' -bench '^BenchmarkChartHistory$' -benchmem -count=1 -timeout=30m "$@" ./internal/modules/pricing/charts/httpapi/history
else
    go test -race -tags=integration -count=1 -timeout=90s "$@" ./...
fi
