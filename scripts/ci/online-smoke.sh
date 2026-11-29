#!/usr/bin/env bash
set -Eeuo pipefail
version=${1:?expected a stable version without v}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
work=$(mktemp -d /tmp/papiliovpn-price-online.XXXXXXXX)
directory=$work/instance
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
name=price-api-$version-linux-amd64-install.sh
base=https://github.com/PapilioVPN/price-api/releases/download/v$version
cd "$work"
for file in "$name" "$name.sha256"; do
    curl --disable --fail --silent --show-error --location --connect-timeout 15 --max-time 60 --output "$file" "$base/$file"
done
sha256sum -c "$name.sha256"
bash "$name" --yes --directory "$directory" --health-url "$health"
curl --disable --fail --silent --show-error --max-time 5 "$health" | jq -e '.success and .data.status == "ok"'
docker ps --filter "label=com.docker.compose.project=$project" --format '{{.Names}} {{.Status}}'
