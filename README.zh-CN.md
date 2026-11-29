<p align="center">
  <img src="assets/readme/banner.svg" alt="PapilioVPN Price API" width="100%">
</p>

<h1 align="center">PapilioVPN Price API</h1>

<p align="center" lang="zh-CN">采集市场报价，按资产代码计算价格，并通过 HTTP 提供最新价格和历史图表。通过 JetStream 向其他服务发送最终价格更新。</p>

<p align="center">
  <a href="README.md" lang="en"><img src="assets/flags/gb.svg" width="24" alt=""> English</a> ·
  <a href="README.fa.md" lang="fa"><img src="assets/flags/ir-lion-and-sun.svg" width="24" alt=""> فارسی</a> ·
  <a href="README.ru.md" lang="ru"><img src="assets/flags/ru.svg" width="24" alt=""> Русский</a> ·
  <strong lang="zh-CN"><img src="assets/flags/cn.svg" width="24" alt=""> 简体中文</strong>
</p>

<p align="center">
  <a href="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/PapilioVPN/price-api/actions/workflows/ci.yml/badge.svg?branch=main"></a>
</p>

<p align="center">
  <a href="#quick-start">快速开始</a> ·
  <a href="#capabilities">功能</a> ·
  <a href="#interfaces">API 与事件</a> ·
  <a href="#benchmarks">基准测试</a> ·
  <a href="#development">开发</a>
</p>

<a name="quick-start"></a>

## 快速开始

发布版本后，通过 SSH 在 Linux amd64 服务器上运行以下命令。安装程序会按需配置 Docker 和 Compose，校验发布包，并启动 Price API、TimescaleDB 和 Redis。

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f"; else sudo bash "$f"; fi)
```

<details>
<summary>快速无人值守安装</summary>

```bash
(f=$(mktemp) && trap 'rm -f "$f"' EXIT && curl -fsSL https://github.com/PapilioVPN/price-api/releases/download/v0.1.0/price-api-0.1.0-linux-amd64-install.sh -o "$f" && if [ "$(id -u)" -eq 0 ]; then bash "$f" --yes; else sudo bash "$f" --yes; fi)
```

</details>

API 默认监听 `127.0.0.1:8081`。安装程序会显示健康检查地址，并将最近一次安装日志写入 `/opt/papiliovpn-price-api/install.log`。离线安装、Compose、独立二进制文件、初始化数据和升级步骤见[安装指南](docs/install.md)。

<a name="capabilities"></a>

## 功能

| 模块 | Price API 功能 |
| --- | --- |
| **目录** | 资产及市场标的代码、泡沫指标定义和公开可见性设置。 |
| **数据源** | 数据供应商分组、可配置的 HTTP 请求，以及从 JSON 或 HTML 提取数据。 |
| **价格计算** | 定时和手动计算、数据源优先级、聚合、换算以及派生价格。USD 和 USDT 分别提供初始化定义。 |
| **价格查询** | 按资产代码查询最新价格、折线图、OHLC 蜡烛图和 WebSocket 实时更新。 |
| [**Bridge 传递**](docs/bridge/prices.v1.md) | 通过 Go Bridge 和 JetStream 发布最终价格，消息包含资产代码、货币和计算时间。 |

<a name="interfaces"></a>

## API 与事件

- 公开价格可通过 `GET /assets/prices` 和 `GET /assets/{code}/price` 查询。`/admin` 路由需要已签名的管理员令牌以及相应权限。
- [价格传递协议](docs/bridge/prices.v1.md)说明了 JetStream 消息以及公开和需认证的 WebSocket 数据流。

<a name="benchmarks"></a>

## 基准测试

[图表查询基准测试工作流](https://github.com/PapilioVPN/price-api/actions/workflows/benchmarks.yml)测量查询 1、10 和 30 个时间序列历史数据时的性能。

<a name="development"></a>

## 开发

使用 Go 1.26.11 或更新版本。隔离运行集成测试需要 Docker 和 Compose。

```bash
make check build
./install.sh test
./run.sh test integration
```
