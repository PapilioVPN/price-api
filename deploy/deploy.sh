#!/usr/bin/env bash
set -Eeuo pipefail
[[ $# == 3 && $1 =~ ^[0-9a-f]{40}$ && $2 == /* && $3 =~ :sha-$1$ ]] || exit 2
sha=$1
base=$2
image=$3
exec 9>"$base/deploy.lock"
flock 9
archive="$base/incoming/$sha.tar.gz"
[[ -f $archive && ! -L $archive ]] || exit 4
directory="$base/.local/sandbox"
compose=(docker compose --file "$directory/compose.yml" --file "$directory/release.yml")
previous=$(docker compose --file "$directory/release.yml" config --images api)
group=$(stat --format '%g' "$directory/config.yml")
docker load --input "$archive"
[[ $(docker image inspect "$image" --format '{{index .Config.Labels "org.opencontainers.image.revision"}}') == "$sha" ]] || exit 6
select_image() {
    printf 'services:\n  api:\n    image: %s\n    user: "10001:%s"\n  migrate:\n    image: %s\n    user: "10001:%s"\n' \
        "$1" "$group" "$1" "$group" > "$directory/release.yml"
}
select_image "$image"
if ! "${compose[@]}" up --detach --no-build --wait --wait-timeout 180; then
    select_image "$previous"
    "${compose[@]}" up --detach --no-build --wait --wait-timeout 180
    exit 7
fi
printf '%s\n' "$sha" > "$base/deployed-sha.next"
mv -f "$base/deployed-sha.next" "$base/deployed-sha"
rm -f "$archive"
printf 'Deployed sandbox revision %s\n' "$sha"
