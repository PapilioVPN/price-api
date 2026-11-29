#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$PROJECT_ROOT"
instance=$1
shift
directory="$PROJECT_ROOT/.local/$instance"
[[ -f $directory/release.yml ]] || { printf 'Run ./install.sh %s IMAGE first.\n' "$instance" >&2; exit 2; }
compose=(docker compose --file "$directory/compose.yml" --file "$directory/release.yml")
action=${1:-up}
case "$action" in
    up) "${compose[@]}" up --detach --no-build --wait --wait-timeout 180 ;;
    stop) "${compose[@]}" down --remove-orphans ;;
    logs) "${compose[@]}" logs --follow --tail 100 ;;
    status) "${compose[@]}" ps ;;
    migrate) "${compose[@]}" run --rm migrate ;;
    seed)
        if [[ -n $("${compose[@]}" ps --status running --quiet api) ]]; then
            printf 'Stop the API before seeding, then start it to load the new schedules and configuration.\n' >&2
            exit 2
        fi
        "${compose[@]}" run --rm migrate
        "${compose[@]}" run --rm --entrypoint /usr/local/bin/price-api-seed migrate
        ;;
    *) printf 'Choose up, stop, logs, status, migrate or seed.\n' >&2; exit 2 ;;
esac
