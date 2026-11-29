#!/usr/bin/env bash
set -Eeuo pipefail
PROJECT_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$PROJECT_ROOT"
mkdir -p dist
tar --create --gzip --file dist/price-api-runtime.tar.gz \
    install.sh run.sh scripts/install scripts/run \
    deploy/compose.yml deploy/deploy.sh config.example.yml \
    README.md README.fa.md README.ru.md README.zh-CN.md assets/readme/banner.svg assets/flags docs/bridge/prices.v1.md docs/install.md
(cd dist && sha256sum price-api-runtime.tar.gz > checksums.txt)
