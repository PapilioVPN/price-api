#!/usr/bin/env bash
set -Eeuo pipefail
installer=$(realpath -- "${1:?versioned installer required}")
archive=$(realpath -- "${2:?full archive required}")
work=$(mktemp -d)
directory=$work/installed
mkdir -p "$directory"
hash=$(printf '%s' "$directory" | sha256sum)
project=papiliovpn-price-api-${hash:0:12}
cleanup() {
    if [[ -f "$directory/current" ]]; then "$directory/run.sh" stop || true; fi
    docker volume rm "${project}_postgres_data" "${project}_redis_data" >/dev/null 2>&1 || true
    rm -rf -- "$work"
}
trap cleanup EXIT
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
health="http://127.0.0.1:$port/health"
cat > "$directory/compose.override.yml" <<YAML
services:
  api:
    ports: !override ["127.0.0.1:$port:8080"]
YAML

mkdir "$work/corrupt"
bad="$work/corrupt/${archive##*/}"
ln -s "$archive" "$bad"
printf '%064d  %s\n' 0 "${bad##*/}" > "$bad.sha256"
if bash "$installer" --archive "$bad" --directory "$work/rejected" --yes; then
    printf 'Expected a checksum mismatch to fail.\n' >&2
    exit 1
fi
[[ ! -e "$work/rejected/current" && ! -e "$work/rejected/config.yml" ]]

flags=(--archive "$archive" --directory "$directory" --health-url "$health" --yes)
bash "$installer" "${flags[@]}"
curl --fail --silent --show-error --max-time 5 "$health" | jq -e '.success and .data.status == "ok"'
postgres=$(docker ps --quiet --filter "label=com.docker.compose.project=$project" --filter 'label=com.docker.compose.service=postgres')
docker exec "$postgres" psql -U price -d price -v ON_ERROR_STOP=1 \
    -c "INSERT INTO assets (title,code) VALUES ('Preserve this asset','HOST_SMOKE')"
config=$(sha256sum "$directory/config.yml" "$directory/.env")
first=$(< "$directory/current")

bash "$installer" "${flags[@]}"
[[ $(sha256sum "$directory/config.yml" "$directory/.env") == "$config" ]]
postgres=$(docker ps --quiet --filter "label=com.docker.compose.project=$project" --filter 'label=com.docker.compose.service=postgres')
[[ $(docker exec "$postgres" psql -U price -d price -tAc "SELECT count(*) FROM assets WHERE code='HOST_SMOKE'") == 1 ]]
[[ $(< "$directory/current") != "$first" ]]
current=$(< "$directory/current")

if bash "$installer" --archive "$archive" --directory "$directory" --yes --health-url http://127.0.0.1:1/health; then
    printf 'Expected the unreachable health check to fail.\n' >&2
    exit 1
fi
[[ $(< "$directory/current") == "$current" ]]
curl --retry 5 --retry-all-errors --fail --silent --show-error --max-time 5 "$health" | jq -e '.success and .data.status == "ok"'
if "$directory/run.sh" seed; then
    printf 'Seeding a running installation should be rejected.\n' >&2
    exit 1
fi

"$directory/run.sh" stop
"$directory/run.sh" seed
"$directory/run.sh" seed
postgres=$(docker ps --quiet --filter "label=com.docker.compose.project=$project" --filter 'label=com.docker.compose.service=postgres')
[[ $(docker exec "$postgres" psql -U price -d price -tAc "SELECT count(*) FROM assets WHERE code IN ('usd','usdt','HOST_SMOKE')") == 3 ]]
printf 'Host install, reinstall, rollback and seeding passed.\n'
