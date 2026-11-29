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

## Build and seed

Use Go 1.26.11 or later and Git access to the pinned PapilioVPN Go Bridge module.

```sh
GOPRIVATE='github.com/PapilioVPN/*' make check build
```

Copy `config.example.yml` to `config.yml` and configure your own PostgreSQL with
TimescaleDB, Redis and authentication settings. With those services running:

```sh
./bin/price-api-migrate -config config.yml
./bin/price-api-seed -config config.yml
./bin/price-api -config config.yml
```

The seed adds the initial assets, symbols, source mappings and pricing settings
without overwriting existing records. It defines USD and USDT separately and
does not contain provider credentials. Leave the API stopped while seeding.

For the container runtime package, run `make package`. The packaged installer
accepts an immutable image reference and binds to `127.0.0.1:8081` by default. No PapilioVPN release image is required to
build or run from source.
