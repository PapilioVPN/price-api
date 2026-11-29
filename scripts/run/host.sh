#!/usr/bin/env bash
set -Eeuo pipefail
directory=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
[[ -f "$directory/current" ]] || { printf 'No installed release.\n' >&2; exit 2; }
entry=$(< "$directory/current")
[[ "$entry" =~ ^v[0-9]+\.[0-9]+\.[0-9]+\.[a-zA-Z0-9]+$ ]] || { printf 'Invalid release marker.\n' >&2; exit 2; }
slot="$directory/releases/$entry"
{ read -r PRICE_IMAGE; read -r PRICE_POSTGRES_IMAGE; read -r PRICE_REDIS_IMAGE; } < "$slot/images"
export PRICE_IMAGE PRICE_POSTGRES_IMAGE PRICE_REDIS_IMAGE
unset PRICE_POSTGRES_PASSWORD PRICE_CONFIG_GID
project=papiliovpn-price-api
if [[ "$directory" != /opt/papiliovpn-price-api ]]; then
    hash=$(printf '%s' "$directory" | sha256sum)
    project+=-${hash:0:12}
fi
compose=(docker --host unix:///var/run/docker.sock compose --project-name "$project"
    --project-directory "$directory" --env-file "$directory/.env" --file "$slot/compose.yml")
if [[ -f "$directory/compose.override.yml" ]]; then
    compose+=(--file "$directory/compose.override.yml")
fi
case "${1:-up}" in
    up) "${compose[@]}" up --detach --no-build --pull never --wait --wait-timeout 180 ;;
    stop) "${compose[@]}" down ;;
    logs) "${compose[@]}" logs --follow --tail 100 ;;
    status) "${compose[@]}" ps ;;
    migrate) "${compose[@]}" run --rm --pull never migrate ;;
    seed)
        if [[ -n $("${compose[@]}" ps --status running --quiet api) ]]; then
            printf 'Stop Price API before seeding.\n' >&2
            exit 2
        fi
        "${compose[@]}" run --rm --pull never migrate
        "${compose[@]}" run --rm --pull never --entrypoint /usr/local/bin/price-api-seed migrate
        ;;
    *) printf 'Choose up, stop, logs, status, migrate or seed.\n' >&2; exit 2 ;;
esac
