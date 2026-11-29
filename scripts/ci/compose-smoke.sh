#!/usr/bin/env bash
set -Eeuo pipefail
archive=$(realpath -- "${1:?Compose archive required}")
work=$(mktemp -d)
project="papiliovpn-price-compose-${work##*.}"
bundle=$work/price-api
compose=(docker compose --project-name "${project,,}" --project-directory "$bundle"
    --env-file "$bundle/.env" --file "$bundle/compose.yml" --file "$bundle/compose.override.yml")
cleanup() {
    if [[ -f "$bundle/.env" && -f "$bundle/compose.override.yml" ]]; then
        "${compose[@]}" down --volumes || true
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT

(cd "$(dirname "$archive")" && sha256sum -c "${archive##*/}.sha256")
tar -xzf "$archive" -C "$work"
image=$(sed -n 's/^PRICE_IMAGE=//p' "$bundle/compose.env.example")
[[ "$image" =~ ^ghcr\.io/papiliovpn/price-api:sha-([0-9a-f]{40})$ ]]
revision=${BASH_REMATCH[1]}
[[ -f "$bundle/image.tar" ]] || { printf 'Compose bundle is missing its local API image.\n' >&2; exit 1; }
docker load -i "$bundle/image.tar"
[[ $(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image") == "$revision" ]]

cp "$bundle/compose.env.example" "$bundle/.env"
printf 'PRICE_CONFIG_GID=%s\n' "$(id -g)" >> "$bundle/.env"
sed 's/^  key: ""$/  key: "compose-smoke-test-only-signing-key"/' \
    "$bundle/config.example.yml" > "$bundle/config.yml"
cat > "$bundle/compose.override.yml" <<'YAML'
services:
  api:
    ports: !override ["127.0.0.1:0:8080"]
YAML

# Packaging already made the database images available locally.
"${compose[@]}" up --detach --no-build --pull never --wait --wait-timeout 120
address=$("${compose[@]}" port api 8080)
curl --fail --silent --show-error --max-time 5 "http://$address/health" |
    jq -e '.success and .data.status == "ok"'
