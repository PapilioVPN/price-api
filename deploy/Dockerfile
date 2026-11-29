FROM golang:1.26.11-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=secret,id=netrc,target=/root/.netrc \
    GOPRIVATE=github.com/PapilioVPN/* go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -p 2 -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM scratch
LABEL org.papiliovpn.project=price-api
LABEL org.opencontainers.image.source=https://github.com/PapilioVPN/price-api
WORKDIR /app
COPY --from=builder /out/ /usr/local/bin/
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY config.example.yml ./config.example.yml
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/price-api"]
CMD ["-config", "/app/config.yml"]
HEALTHCHECK --interval=10s --timeout=5s --start-period=20s --retries=6 CMD ["/usr/local/bin/price-api-healthcheck"]
