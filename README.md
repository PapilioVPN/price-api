<p align="center">
  <img src="assets/readme/banner.svg" alt="PapilioVPN Price API" width="100%">
</p>

<p align="center">
  <strong>English</strong> · <a href="README.fa.md">فارسی</a>
</p>

# PapilioVPN Price API

An independent Go service that gathers market quotes, calculates final prices by
asset code, and serves current prices and historical charts. It owns its catalog,
source configuration, pricing schedules, PostgreSQL migrations and Redis state.

Final prices can be delivered to other PapilioVPN services over JetStream using
[Go Bridge](https://github.com/PapilioVPN/go-bridge). See the
[versioned price contract](docs/bridge/prices.v1.md).

## Quick start

After the release is published, on a Linux amd64 server run:

```sh
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f"; else sudo bash "$f"; fi)
```

Use `--yes` for unattended installation. See the [install guide](docs/install.md)
for offline and manual Compose installation, standalone binaries, seed and
upgrades. For a source checkout, run `make check build` with Go 1.26.11 or later.
