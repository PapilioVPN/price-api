#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$PROJECT_ROOT"
instance=$1
image=${2:-}
[[ $image =~ ^[a-zA-Z0-9._/:-]+(:sha-[0-9a-f]{40}|@sha256:[0-9a-f]{64})$ ]] || {
    printf 'Provide an immutable image tag (sha-COMMIT) or digest.\n' >&2
    exit 2
}
docker compose version >/dev/null
directory="$PROJECT_ROOT/.local/$instance"
install -d -m 700 "$directory"
if [[ ! -f $directory/config.yml || ! -f $directory/compose.yml ]]; then
    [[ -f $directory/config.yml ]] || install -m 640 config.example.yml "$directory/config.yml"
    [[ -f $directory/compose.yml ]] || install -m 600 deploy/compose.yml "$directory/compose.yml"
    printf 'Configure %s/config.yml and its native compose.yml, then repeat installation.\n' "$directory"
    exit 0
fi
docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image"
umask 077
printf 'services:\n  api:\n    image: %s\n    user: "10001:%s"\n  migrate:\n    image: %s\n    user: "10001:%s"\n' \
    "$image" "$(id -g)" "$image" "$(id -g)" > "$directory/release.yml"
docker compose --file "$directory/compose.yml" --file "$directory/release.yml" pull postgres redis
printf 'Ready. Run ./run.sh %s\n' "$instance"
