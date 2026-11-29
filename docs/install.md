# Install PapilioVPN Price API

[Releases](https://github.com/PapilioVPN/price-api/releases) provide a versioned
Linux amd64 installer, a full archive and a small Compose bundle. Each
download has a matching `.sha256` file. The full archive includes the checked
Price API, PostgreSQL with TimescaleDB and Redis images, plus native binaries.
The smaller Compose bundle contains the Price API image only.

## Quick install on a server

After the release is published, run this on Linux amd64 with Bash, curl and OpenSSL.

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f"; else sudo bash "$f"; fi)
```

Use `--yes` for an unattended install or upgrade. Use `--seed` on the first
installation to add initial asset, source and pricing definitions. Seeding
can enable scheduled market-source requests when the service starts.
The installer uses local Docker and Compose when present or sets them up on
supported systemd Linux distributions. It generates a database password and
local JWT key on first installation. Keep them private. To use Core
administrator tokens, configure the signing key and the pricing scope for
the selected Core deployment.

The default installation lives at `/opt/papiliovpn-price-api`. Use
`--directory /absolute/path` for another instance. The default health address
is `http://127.0.0.1:8081/health`. To customize it, keep a
`compose.override.yml` in the installation directory and pass the matching
`--health-url`. The installer writes `install.log` and prints the paths
for configuration and runtime management.

```bash
sudo /opt/papiliovpn-price-api/run.sh status
sudo /opt/papiliovpn-price-api/run.sh logs
sudo /opt/papiliovpn-price-api/run.sh stop
sudo /opt/papiliovpn-price-api/run.sh seed
sudo /opt/papiliovpn-price-api/run.sh up
```

## Offline installation

Transfer the installer, full archive and matching checksums from the release
to a Linux amd64 machine with working Docker and Compose.

```bash
sha256sum -c price-api-0.1.0-linux-amd64-install.sh.sha256
sudo bash price-api-0.1.0-linux-amd64-install.sh \
  --archive price-api-0.1.0-linux-amd64.tar.gz --yes
```

Offline mode loads the three bundled images and starts with `--pull never`.
It does not install Docker or contact GHCR. The installer inside the verified
full archive also supports `--archive`.

## Compose without the installer

Verify and extract the small Compose archive and open its `price-api`
directory. Copy `compose.env.example` to `.env` and `config.example.yml` to
`config.yml` on the first setup. Set `PRICE_POSTGRES_PASSWORD` in `.env` and
use the same password in `postgres.url`. Set `auth.key` and set
`PRICE_CONFIG_GID` to the group that can read the mounted configuration.
Keep `.env` and `config.yml` private and the container's config mount readable.
Load Price API from the bundle and pull just the two database images. No
GHCR login is needed.

```bash
docker load -i image.tar
docker compose pull postgres redis
docker compose up --detach --pull never --wait
curl -fsS http://127.0.0.1:8081/health
```

Manual offline users can extract the full archive instead, run
`docker load -i image.tar`, and use the three lines in `images` as
`PRICE_IMAGE`, `PRICE_POSTGRES_IMAGE` and `PRICE_REDIS_IMAGE` in that order.
Start with `docker compose up --detach --pull never --wait`.

For a source checkout with Docker, build with
`docker build -f deploy/Dockerfile -t price-api:local .` and set
`PRICE_IMAGE=price-api:local` instead of the registry image.

## Standalone binaries and source

The verified full archive contains `bin/price-api`, `bin/price-api-migrate`,
`bin/price-api-seed` and `bin/price-api-healthcheck`. With your own
TimescaleDB and Redis services, copy and edit the example configuration and
run the following.

```bash
./bin/price-api-migrate -config config.yml
./bin/price-api-seed -config config.yml
./bin/price-api -config config.yml
```

Seeding is optional and additive. To build instead, use Go 1.26.11 or later and
run `make check build`. Go is not required when using the release binaries.

## Upgrade

Run the new installer in the same directory. It retains `config.yml`, `.env`,
the Compose override and the database and Redis volumes. It switches the
installed release marker only after health checks pass. If the new containers
fail, it attempts to bring the previous containers back. Database migrations
are not automatically reversed. Back up the database and settings before
upgrading. In a manual Compose install, keep the private files and volumes
and update the image references from the verified new bundle instead.
