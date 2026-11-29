<p align="center">
  <img src="assets/readme/banner.svg" alt="PapilioVPN Price API" width="100%">
</p>

<h1 align="center">PapilioVPN Price API</h1>

<p align="center" lang="en">Collect market quotes, calculate prices by asset code, and serve current prices and historical charts over HTTP. Deliver final price updates to other services over JetStream.</p>

<p align="center">
  <strong lang="en"><img src="assets/flags/gb.svg" width="24" alt=""> English</strong> ·
  <a href="README.fa.md" lang="fa"><img src="assets/flags/ir-lion-and-sun.svg" width="24" alt=""> فارسی</a> ·
  <a href="README.ru.md" lang="ru"><img src="assets/flags/ru.svg" width="24" alt=""> Русский</a> ·
  <a href="README.zh-CN.md" lang="zh-CN"><img src="assets/flags/cn.svg" width="24" alt=""> 简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml/badge.svg?branch=main"></a>
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#capabilities">Capabilities</a> ·
  <a href="#interfaces">APIs and events</a> ·
  <a href="#benchmarks">Benchmarks</a> ·
  <a href="#development">Development</a>
</p>

<a name="quick-start"></a>

## Quick start

After the release is published, run this on a Linux amd64 server over SSH. The installer sets up Docker and Compose when needed, verifies the release archive, and starts Price API with TimescaleDB and Redis.

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f"; else sudo bash "$f"; fi)
```

<details>
<summary>Quick install without prompts</summary>

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f" --yes; else sudo bash "$f" --yes; fi)
```

</details>

The API listens on `127.0.0.1:8081` by default. The installer prints the health URL and logs its latest run to `/opt/papiliovpn-price-api/install.log`. See the [installation guide](docs/install.md) for offline installation, Compose, standalone binaries, seeding, and upgrades.

<a name="capabilities"></a>

## Capabilities

| Area | What Price API manages |
| --- | --- |
| **Catalog** | Asset and market symbol codes, bubble definitions, and public visibility. |
| **Sources** | Provider groups, configurable HTTP fetchers, and JSON or HTML extraction. |
| **Pricing** | Scheduled and manual calculations, source priorities, aggregation, conversions, and derived prices. USD and USDT have separate seed definitions. |
| **Price reads** | Current prices by asset code, line charts, OHLC candles, and live WebSocket updates. |
| [**Bridge delivery**](docs/bridge/prices.v1.md) | Publish final prices through Go Bridge and JetStream with asset code, currency, and calculation time. |

<a name="interfaces"></a>

## APIs and events

- Public prices are available at `GET /assets/prices` and `GET /assets/{code}/price`. Management routes under `/admin` require a signed administrator token and the corresponding grant.
- The [price delivery contract](docs/bridge/prices.v1.md) documents JetStream messages and public and authenticated WebSocket feeds.

<a name="benchmarks"></a>

## Benchmarks

The [chart benchmark workflow](https://github.com/PapilioVPN/price-api/actions/workflows/benchmarks.yml) measures historical reads for 1, 10, and 30 series.

<a name="development"></a>

## Development

Use Go 1.26.11 or later. For isolated integration tests, use Docker and Compose.

```bash
make check build
./install.sh test
./run.sh test integration
```
