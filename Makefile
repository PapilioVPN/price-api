.PHONY: run lint check integration build package

run:
	go run ./cmd/price-api

lint:
	@test -z "$$(gofmt -l cmd internal scripts migrations)" || { gofmt -l cmd internal scripts migrations; exit 1; }
	@bash -n install.sh
	@bash -n run.sh
	@find scripts deploy -name '*.sh' -exec bash -n {} \;
	go vet ./...

check: lint
	go test -race ./...

integration:
	go test -race -tags=integration -count=1 -timeout=90s ./...

build:
	mkdir -p bin
	go build -trimpath -o bin/ ./cmd/...

package:
	./scripts/ci/package.sh
