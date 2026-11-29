#!/usr/bin/env bash
set -Eeuo pipefail

release_version='' # Filled when building the standalone installer.
directory=/opt/papiliovpn-price-api
health_url=http://127.0.0.1:8081/health
archive=''
yes=false
seed=false
work=''
candidate=''
pending=''
previous=''
deploying=false
install_log=''
diagnostics_fd=2
stage=0
stage_started=0
blue=''
green=''
red=''
reset=''

usage() {
  cat <<'HELP'
PapilioVPN Price API installer for Linux amd64

  --yes               Install or upgrade without a prompt
  --directory PATH    Absolute installation path (default /opt/papiliovpn-price-api)
  --archive FILE      Install from a full release archive and its .sha256 file
  --health-url URL    Override the host /health URL
  --seed              Apply the initial pricing definitions on first install
  --help              Show this help
HELP
}

fail() {
  printf '%bError:%b %s\n' "$red" "$reset" "$*" >&"$diagnostics_fd"
  if [[ -n "$install_log" ]]; then
    printf 'Error: %s\n' "$*" >> "$install_log"
    printf 'Installation log: %s\n' "$install_log" >&"$diagnostics_fd"
  fi
  exit 1
}

step() {
  stage=$((stage + 1))
  stage_started=$SECONDS
  printf '\n%b[%02d/05] %s%b\n' "$blue" "$stage" "$*" "$reset"
  printf '[%s] %s\n' "$(date -Iseconds)" "$*" >> "$install_log"
}

done_step() {
  local elapsed=$((SECONDS - stage_started))
  printf '        %b✓%b %s (%ss)\n' "$green" "$reset" "$*" "$elapsed"
  printf '        %s (%ss)\n' "$*" "$elapsed" >> "$install_log"
}

fetch() {
  local -a display=(--silent)
  if [[ "$2" == *.tar.gz && -t 2 ]]; then display=(--progress-bar); fi
  curl --disable --fail "${display[@]}" --show-error --location --proto '=https' --proto-redir '=https' \
    --connect-timeout 15 --max-time 600 --retry 2 --output "$2" -- "$1"
}

check_hash() {
  local result
  result=$(sha256sum < "$1")
  [[ ${result%% *} == "$2" ]] || fail "SHA-256 mismatch for $3."
}

local_docker() {
  docker --host unix:///var/run/docker.sock "$@"
}

install_docker() {
  case "$os_id" in
    debian|ubuntu)
      [[ ${VERSION_CODENAME:-} =~ ^[a-z0-9]+$ ]] || fail 'The apt release codename is missing.'
      if ! grep -qF "download.docker.com/linux/$os_id" /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources 2>/dev/null; then
        local alternate=debian
        if [[ "$os_id" == debian ]]; then alternate=ubuntu; fi
        # Docker signs both apt repositories with the same key.
        if ! fetch "https://download.docker.com/linux/$os_id/gpg" "$work/docker.asc" &&
            ! fetch "https://download.docker.com/linux/$alternate/gpg" "$work/docker.asc"; then
          fail 'Could not get the Docker apt signing key.'
        fi
        install -d -m 0755 /etc/apt/keyrings
        install -m 0644 "$work/docker.asc" /etc/apt/keyrings/papiliovpn-docker.asc
        cat > "$work/docker.sources" <<APT
Types: deb
URIs: https://download.docker.com/linux/$os_id
Suites: $VERSION_CODENAME
Components: stable
Architectures: amd64
Signed-By: /etc/apt/keyrings/papiliovpn-docker.asc
APT
        install -m 0644 "$work/docker.sources" /etc/apt/sources.list.d/papiliovpn-docker.sources
      fi
      apt-get update
      DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends docker-ce docker-ce-cli containerd.io docker-compose-plugin
      ;;
    almalinux|centos|fedora|ol|rhel|rocky)
      local repository=$os_id
      case "$os_id" in
        almalinux) repository=alma ;;
        ol) repository=oracle ;;
      esac
      if ! grep -qE '^\[docker-ce-stable\]' /etc/yum.repos.d/*.repo 2>/dev/null; then
        cat > "$work/docker-ce.repo" <<RPM
[docker-ce-stable]
name=Docker CE Stable
baseurl=https://download.docker.com/linux/$repository/\$releasever/\$basearch/stable
enabled=1
gpgcheck=1
gpgkey=https://download.docker.com/linux/$repository/gpg
RPM
        install -m 0644 "$work/docker-ce.repo" /etc/yum.repos.d/papiliovpn-docker.repo
      fi
      dnf install -y docker-ce docker-ce-cli containerd.io docker-compose-plugin
      ;;
    amzn)
      case "${VERSION_ID:-}" in
        2023) dnf install -y docker ;;
        2) amazon-linux-extras install -y docker ;;
        *) fail "Automatic Docker installation is unavailable for Amazon Linux ${VERSION_ID:-unknown}." ;;
      esac
      ;;
    arch)
      pacman -S --needed --noconfirm docker docker-compose
      ;;
    opensuse|opensuse-leap|opensuse-tumbleweed|opensuse-slowroll|sles)
      zypper --non-interactive install docker
      ;;
    *)
      fail "Automatic Docker installation is unavailable for $os_id. Install Docker and Compose for this distribution, then rerun."
      ;;
  esac
}

ensure_docker() {
  if ! command -v docker >/dev/null; then
    (( EUID == 0 )) || fail 'Docker is missing. Run the installer with sudo.'
    [[ -d /run/systemd/system ]] || fail 'Automatic Docker setup requires a running systemd instance.'
    printf '        Installing Docker for %s. See install.log for package output.\n' "${PRETTY_NAME:-$os_id}"
    install_docker >> "$install_log" 2>&1
  fi
  if (( EUID == 0 )) && [[ -d /run/systemd/system ]] &&
      [[ $(systemctl show -p LoadState --value docker.service) == loaded ]]; then
    systemctl enable --now docker.service >> "$install_log" 2>&1
  fi
  local_docker info >/dev/null || fail 'The local Docker daemon is unavailable. Check docker.service and access to /var/run/docker.sock.'
  if local_docker compose version >/dev/null 2>&1; then
    return
  fi

  (( EUID == 0 )) || fail 'Docker Compose is missing. Run the installer with sudo.'
  printf '        Installing the official Docker Compose plugin.\n'
  fetch 'https://github.com/docker/compose/releases/download/v5.1.4/docker-compose-linux-x86_64' "$work/docker-compose"
  check_hash "$work/docker-compose" 33b208d7e76639db742fae84b966cc01dacae58ca3fc4dabbc907045aefdf0c4 'Docker Compose'
  install -d -m 0755 /usr/local/lib/docker/cli-plugins
  install -m 0755 "$work/docker-compose" /usr/local/lib/docker/cli-plugins/docker-compose
  local_docker compose version >> "$install_log"
}

compose() (
  unset PRICE_POSTGRES_PASSWORD PRICE_CONFIG_GID
  local slot=$1 api postgres redis
  shift
  { read -r api; read -r postgres; read -r redis; } < "$slot/images"
  local -a args=(--project-name "$project" --project-directory "$directory"
    --env-file "$directory/.env" --file "$slot/compose.yml")
  if [[ -f "$directory/compose.override.yml" ]]; then
    args+=(--file "$directory/compose.override.yml")
  fi
  PRICE_IMAGE="$api" PRICE_POSTGRES_IMAGE="$postgres" PRICE_REDIS_IMAGE="$redis" \
    local_docker compose "${args[@]}" "$@"
)

cleanup() {
  local status=$?
  trap - EXIT
  if [[ "$deploying" == true ]]; then
    if [[ -n "$previous" ]]; then
      compose "$previous" up --detach --no-build --pull never >&2 ||
        printf 'Could not restore the previous containers. Inspect %s.\n' "$install_log" >&2
    else
      compose "$candidate" down >&2 || true
    fi
  fi
  if [[ -n "$pending" ]]; then rm -f -- "$pending"; fi
  if [[ -n "$candidate" ]]; then rm -rf -- "$candidate"; fi
  if [[ -n "$work" ]]; then rm -rf -- "$work"; fi
  if [[ -n "$install_log" ]]; then printf 'Exit status: %s\n' "$status" >> "$install_log"; fi
  exit "$status"
}

verify_bundle() {
  local name=${archive##*/} expected listed extra file
  [[ -f "$archive" && -f "$archive.sha256" ]] || fail 'The archive and its adjacent .sha256 file are required.'
  read -r expected listed extra < "$archive.sha256"
  [[ "$expected" =~ ^[[:xdigit:]]{64}$ && "$listed" == "$name" && -z "$extra" ]] ||
    fail "The checksum file must identify $name."
  check_hash "$archive" "${expected,,}" "$name"
  tar -xzf "$archive" -C "$work" --no-same-owner --no-same-permissions \
    price-api/compose.yml price-api/config.example.yml price-api/images price-api/image.tar price-api/run.sh
  for file in compose.yml config.example.yml images image.tar run.sh; do
    [[ -f "$work/price-api/$file" && ! -L "$work/price-api/$file" ]] || fail "Invalid archive member: $file."
  done
}

init_config() {
  if [[ -f "$directory/config.yml" && -f "$directory/.env" ]]; then return; fi
  [[ ! -e "$directory/config.yml" && ! -e "$directory/.env" ]] ||
    fail 'An existing installation must have both config.yml and .env.'
  command -v openssl >/dev/null || fail 'OpenSSL is required to generate initial credentials.'
  local password key
  password=$(openssl rand -hex 24)
  key=$(openssl rand -hex 32)
  sed -e "s/price:change-me@/price:$password@/" -e "s/^  key: \"\"$/  key: \"$key\"/" \
    "$work/price-api/config.example.yml" > "$work/config.yml"
  printf 'PRICE_POSTGRES_PASSWORD=%s\nPRICE_CONFIG_GID=%s\n' "$password" "$(id -g)" > "$work/price.env"
  install -m 0640 "$work/config.yml" "$directory/config.yml"
  install -m 0600 "$work/price.env" "$directory/.env"
}

show_ready() {
  printf '\n%b╭─ Price API v%s is ready%b\n  Configuration  %s/config.yml\n  Health         %s\n  Installer log  %s\n  Management     %s/run.sh [status|logs|up|stop|seed|migrate]\n' \
    "$green" "$1" "$reset" "$directory" "$health_url" "$install_log" "$directory"
}

main() {
  local initial_archive=false option entry path version identity image ref
  local -a images ids
  while (( $# )); do
    option=$1
    case "$option" in
      --yes) yes=true; shift ;;
      --seed) seed=true; shift ;;
      --directory|--archive|--health-url)
        [[ $# -ge 2 && -n "$2" && "$2" != --* ]] || fail "$option requires a value."
        case "$option" in
          --directory) directory=$2 ;;
          --archive) archive=$2; initial_archive=true ;;
          --health-url) health_url=$2 ;;
        esac
        shift 2 ;;
      --help|-h) usage; return ;;
      *) fail "Unknown option: $1" ;;
    esac
  done
  [[ $(uname -s) == Linux && $(uname -m) == x86_64 ]] || fail 'This release requires Linux amd64.'
  [[ "$directory" == /* && "$directory" != / && $(realpath -m -- "$directory") == "$directory" ]] ||
    fail 'Choose a canonical absolute installation path without symbolic links.'
  [[ "$health_url" == http://*/health || "$health_url" == https://*/health ]] || fail 'Use an HTTP or HTTPS /health URL.'
  local command
  for command in curl tar sha256sum flock; do
    command -v "$command" >/dev/null || fail "Required host command is missing: $command."
  done
  if [[ -r /etc/os-release ]]; then
    # shellcheck source=/dev/null
    . /etc/os-release
  fi
  os_id=${ID:-unknown}
  version=$release_version
  if [[ -n "$archive" ]]; then
    [[ ${archive##*/} =~ ^price-api-([0-9]+\.[0-9]+\.[0-9]+)-linux-amd64\.tar\.gz$ ]] ||
      fail 'Use a full price-api-VERSION-linux-amd64.tar.gz archive.'
    version=${BASH_REMATCH[1]}
  fi
  [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail 'Use a versioned installer or provide --archive.'
  if [[ -t 1 && ${TERM:-dumb} != dumb && -z ${NO_COLOR:-} ]]; then
    blue=$'\033[1;36m'; green=$'\033[1;32m'; red=$'\033[1;31m'; reset=$'\033[0m'
  fi
  printf '%b╭─ PapilioVPN Price API Installer  /  v%s%b\n  Install to  %s\n  Health      %s\n' \
    "$blue" "$version" "$reset" "$directory" "$health_url"
  if [[ "$yes" != true ]]; then
    local reply
    [[ -t 0 ]] || fail 'Use --yes for unattended installation.'
    printf 'Install or upgrade Price API? [y/N] ' >&2
    read -r reply < /dev/tty
    [[ "$reply" == y || "$reply" == Y ]] || return 0
  fi

  umask 077
  work=$(mktemp -d)
  exec {diagnostics_fd}>&2
  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  trap 'fail "Installation stopped at line $LINENO. See the installer log."' ERR
  for path in "$directory" "$directory/config.yml" "$directory/.env" "$directory/releases" "$directory/current" "$directory/compose.override.yml" "$directory/run.sh"; do
    [[ ! -L "$path" && ( ! -e "$path" || -O "$path" ) ]] || fail "Invalid installation-owned path: $path."
  done
  install -d -m 0750 -- "$directory"
  local lock
  exec {lock}< "$directory"
  flock -n "$lock" || fail 'An installation is already running in this directory.'
  pending=$(mktemp "$directory/.install-log.XXXXXXXX")
  mv -Tf -- "$pending" "$directory/install.log"
  pending=''
  install_log=$directory/install.log
  step 'Inspect local installation'
  if [[ -f "$directory/current" ]]; then
    entry=$(< "$directory/current")
    [[ "$entry" =~ ^v[0-9]+\.[0-9]+\.[0-9]+\.[a-zA-Z0-9]+$ ]] || fail 'Invalid installed release marker.'
    previous=$directory/releases/$entry
    [[ -d "$previous" && ! -L "$previous" && -f "$previous/compose.yml" && -f "$previous/images" ]] ||
      fail 'The installed release files are missing.'
    [[ "$seed" != true ]] || fail 'Use the installed runner to seed an existing instance.'
  fi
  project=papiliovpn-price-api
  if [[ "$directory" != /opt/papiliovpn-price-api ]]; then
    local name_hash
    name_hash=$(printf '%s' "$directory" | sha256sum)
    project+=-${name_hash:0:12}
  fi
  if [[ "$initial_archive" != true && -n "$previous" && "${previous##*/}" == "v$version."* ]] &&
    command -v docker >/dev/null && [[ -n $(compose "$previous" ps --status running --quiet api) ]] &&
    curl --disable --fail --silent --noproxy '*' --max-time 2 --output /dev/null -- "$health_url"; then
    done_step 'This version is already running.'
    show_ready "$version"
    return
  fi
  done_step 'Local installation checked'

  step 'Verify the release archive'
  if [[ -z "$archive" ]]; then
    local name=price-api-$version-linux-amd64.tar.gz
    local base=https://github.com/PapilioVPN/price-api/releases/download/v$version
    archive=$work/$name
    fetch "$base/$name.sha256" "$archive.sha256"
    fetch "$base/$name" "$archive"
  fi
  verify_bundle
  done_step 'Archive checksum verified'

  step 'Prepare Docker and Compose'
  if [[ "$initial_archive" == true ]]; then
    local_docker info >/dev/null && local_docker compose version >/dev/null ||
      fail 'Offline installation requires a working local Docker Engine and Compose.'
  else
    ensure_docker
  fi
  if [[ -z "$previous" && -n $(local_docker ps --all --quiet --filter "label=com.docker.compose.project=$project") ]]; then
    fail "Docker Compose project $project exists without an installer record."
  fi
  done_step 'Local Docker and Compose available'

  step 'Load release images'
  mapfile -t images < "$work/price-api/images"
  [[ ${#images[@]} == 3 && "${images[0]}" =~ ^ghcr\.io/papiliovpn/price-api:sha-([0-9a-f]{40})$ ]] ||
    fail 'Invalid image identities in the archive.'
  ref=${BASH_REMATCH[1]}
  [[ "${images[1]}" == "papiliovpn/price-postgres:sha-$ref" && "${images[2]}" == "papiliovpn/price-redis:sha-$ref" ]] ||
    fail 'Invalid database image identities in the archive.'
  local_docker load -i "$work/price-api/image.tar" >> "$install_log" 2>&1
  identity=$(local_docker image inspect --format '{{.Os}}/{{.Architecture}} {{index .Config.Labels "org.opencontainers.image.revision"}} {{index .Config.Labels "org.opencontainers.image.version"}}' "${images[0]}")
  [[ "$identity" == "linux/amd64 $ref $version" ]] || fail 'The runtime image does not match this release.'
  for image in "${images[@]}"; do
    identity=$(local_docker image inspect --format '{{.Id}}' "$image")
    [[ "$identity" =~ ^sha256:[[:xdigit:]]{64}$ ]] || fail 'Invalid imported image ID.'
    ids+=("$identity")
  done
  done_step 'The API, PostgreSQL and Redis images are available locally'

  step 'Start Price API and verify readiness'
  init_config
  install -d -m 0750 "$directory/releases"
  candidate=$(mktemp -d "$directory/releases/v$version.XXXXXXXX")
  install -m 0640 "$work/price-api/compose.yml" "$candidate/compose.yml"
  printf '%s\n' "${ids[@]}" > "$candidate/images"
  compose "$candidate" config --quiet
  deploying=true
  if [[ "$seed" == true ]]; then
    compose "$candidate" run --rm --pull never migrate >> "$install_log" 2>&1
    compose "$candidate" run --rm --pull never --entrypoint /usr/local/bin/price-api-seed migrate >> "$install_log" 2>&1
  fi
  compose "$candidate" up --detach --no-build --pull never --wait --wait-timeout 180 >> "$install_log" 2>&1
  curl --disable --fail --silent --noproxy '*' --max-time 5 --output /dev/null -- "$health_url" ||
    fail "Price API did not become healthy at $health_url."
  install -m 0750 "$work/price-api/run.sh" "$directory/run.sh"
  pending=$(mktemp "$directory/.current.XXXXXXXX")
  printf '%s\n' "${candidate##*/}" > "$pending"
  mv -Tf -- "$pending" "$directory/current"
  pending=''
  deploying=false
  candidate=''
  done_step 'Price API is healthy'
  show_ready "$version"
}

main "$@"
