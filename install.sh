#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
environment=${1:-test}
if [[ $environment == --help || $environment == -h ]]; then
    printf 'Usage: ./install.sh test | sandbox IMAGE | production IMAGE\n'
    exec "$PROJECT_ROOT/scripts/install/host.sh" --help
fi
if [[ $environment == --* ]]; then
    exec "$PROJECT_ROOT/scripts/install/host.sh" "$@"
fi
shift "$(( $# > 0 ? 1 : 0 ))"
case "$environment" in
    test) exec "$PROJECT_ROOT/scripts/install/test.sh" "$@" ;;
    sandbox|production) exec "$PROJECT_ROOT/scripts/install/bootstrap.sh" "$environment" "$@" ;;
    *) printf 'Choose test, sandbox or production.\n' >&2; exit 2 ;;
esac
