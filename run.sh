#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
environment=${1:-test}
if [[ $environment == --help || $environment == -h ]]; then
    printf 'Usage:\n  ./run.sh test [all|unit|integration|benchmark] [go test arguments...]\n  ./run.sh sandbox|production [up|stop|logs|status|migrate|seed]\n'
    exit 0
fi
shift "$(( $# > 0 ? 1 : 0 ))"
case "$environment" in
    test) exec "$PROJECT_ROOT/scripts/run/test.sh" "$@" ;;
    sandbox|production) exec "$PROJECT_ROOT/scripts/run/service.sh" "$environment" "$@" ;;
    *) printf 'Choose test, sandbox or production.\n' >&2; exit 2 ;;
esac
