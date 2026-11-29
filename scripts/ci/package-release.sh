#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$PROJECT_ROOT"
revision=${1:?provide the checked image revision}
out=$(realpath -m -- "${2:-dist/release}")
version=$(< VERSION)
[[ "$revision" =~ ^[0-9a-f]{40}$ && "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
name=price-api-$version-linux-amd64
image=ghcr.io/papiliovpn/price-api:sha-$revision
identity=$(docker image inspect --format '{{.Os}}/{{.Architecture}} {{index .Config.Labels "org.opencontainers.image.revision"}} {{index .Config.Labels "org.opencontainers.image.version"}}' "$image")
[[ "$identity" == "linux/amd64 $revision $version" ]]
work=$(mktemp -d)
container=''
cleanup() {
    if [[ -n "$container" ]]; then docker rm "$container" >/dev/null; fi
    rm -rf -- "$work"
}
trap cleanup EXIT

bundle=$work/price-api
mkdir -p "$bundle/bin" "$out"
installer=$name-install.sh
sed "s/^release_version='' /release_version='$version' /" scripts/install/host.sh > "$out/$installer"
chmod 0755 "$out/$installer"
cp "$out/$installer" "$bundle/install.sh"
install -m 0755 scripts/run/host.sh "$bundle/run.sh"
cp deploy/compose.yml "$bundle/compose.yml"
cp config.example.yml "$bundle/config.example.yml"
cp docs/install.md "$bundle/install.md"
printf 'PRICE_IMAGE=%s\n' "$image" > "$bundle/compose.env.example"
docker save -o "$bundle/image.tar" "$image"
tar -czf "$out/$name-compose.tar.gz" -C "$work" price-api/compose.yml \
    price-api/config.example.yml price-api/compose.env.example price-api/install.md price-api/image.tar

container=$(docker create "$image")
for binary in price-api price-api-healthcheck price-api-migrate price-api-seed; do
    docker cp "$container:/usr/local/bin/$binary" "$bundle/bin/$binary"
    [[ -x "$bundle/bin/$binary" ]]
done

export PRICE_IMAGE=$image
postgres=$(docker compose -f deploy/compose.yml config --images postgres)
redis=$(docker compose -f deploy/compose.yml config --images redis)
postgres_tag=papiliovpn/price-postgres:sha-$revision
redis_tag=papiliovpn/price-redis:sha-$revision
for dependency in "$postgres" "$redis"; do
    if ! docker image inspect "$dependency" >/dev/null 2>&1; then
        docker pull --platform linux/amd64 "$dependency" >&2
    fi
    [[ $(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$dependency") == linux/amd64 ]]
done
docker tag "$postgres" "$postgres_tag"
docker tag "$redis" "$redis_tag"
printf '%s\n' "$image" "$postgres_tag" "$redis_tag" > "$bundle/images"
docker save -o "$bundle/image.tar" "$image" "$postgres_tag" "$redis_tag"
tar -czf "$out/$name.tar.gz" -C "$work" price-api
(
    cd "$out"
    for file in "$installer" "$name.tar.gz" "$name-compose.tar.gz"; do
        sha256sum "$file" > "$file.sha256"
        sha256sum -c "$file.sha256"
    done
)
