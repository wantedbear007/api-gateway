# API Gateway

A production-grade, horizontally scalable API Gateway written in Go using [Fiber](https://gofiber.io/).

## Features

| Feature | Details |
|---|---|
| **Load Balancing** | Round-robin & weighted; pluggable `Balancer` interface |
| **Rate Limiting** | Per-IP, per-API-key, per-user; in-memory or Redis backed |
| **Response Cache** | Per-route TTL; in-memory or Redis backed |
| **Authentication** | JWT with manual JWKS verification (`kid` header, RS256/ES256) + API-key |
| **Circuit Breaker** | Per-upstream; closed → open → half-open state machine |
| **IP Blocking** | Exact IP + CIDR deny-list; per-IP allow-list override |
| **Health Probes** | `/livez` `/readyz` `/healthz` |
| **Prometheus Metrics** | Requests, latency histograms, upstream errors, rate-limit hits |
| **Structured Logging** | Zap JSON logger; hot-reloadable log level |
| **Graceful Shutdown** | 15 s drain window; upstream health checker stops cleanly |
| **TLS Termination** | Fiber native TLS; HTTP→HTTPS redirect middleware |
| **Config Hot Reload** | `fsnotify`-backed Viper; no restart required |
| **Retry with Backoff** | Per-upstream attempt count + exponential delay |
| **Body Size Limit** | Configurable max body bytes |
| **Request ID** | Injected on every request; surfaced in error responses |

---

## Quick Start

### Prerequisites

- Go 1.23+
- Docker & Docker Compose (optional)
- `make`

### 1. Clone & configure

```bash
git clone https://github.com/yourorg/api-gateway.git
cd api-gateway
cp configs/config.yaml configs/config.local.yaml
# Edit config.local.yaml to point at your upstreams
```

### 2. Run locally

```bash
make run
# or with a custom config:
go run ./cmd/gateway/main.go --config configs/config.local.yaml
```

### 3. Run with Docker Compose (gateway + Redis + Prometheus + Grafana)

```bash
make docker-compose
```

Services:
- Gateway:    http://localhost:8080
- Prometheus: http://localhost:9091
- Grafana:    http://localhost:3000 (anonymous admin)

---

## Makefile targets

| Target | Description |
|---|---|
| `make run` | Run locally (uses `air` if installed for hot-reload) |
| `make build` | Compile binary to `./bin/gateway` |
| `make test` | Run all tests with race detector |
| `make test-cover` | Tests + HTML coverage report |
| `make lint` | `golangci-lint` (falls back to `go vet`) |
| `make docker` | Build Docker image |
| `make docker-compose` | Start full stack |
| `make docker-down` | Stop stack |
| `make clean` | Remove build artifacts |
| `make tidy` | `go mod tidy` |
| `make tools` | Install `air` + `golangci-lint` |

---

## Middleware Chain Order

```
Request
  │
  ├─ recover          (panic → 500)
  ├─ request-id       (inject X-Request-Id)
  ├─ access-logger    (structured HTTP log)
  ├─ compress         (gzip response)
  ├─ redirect         (HTTP → HTTPS)
  ├─ ip-block         (deny-list / CIDR)
  ├─ body-limit       (max request size)
  ├─ metrics          (Prometheus counters)
  ├─ rate-limit       (IP / API-key / user)
  ├─ circuit-breaker  (per-upstream open/close)
  ├─ auth             (JWT JWKS / API-key)
  ├─ cache            (GET response cache)
  │
  └─ proxy → upstream (retry + backoff)
```

---

## Configuration

All settings live in `configs/config.yaml`. The gateway hot-reloads the file on change (no restart needed).

Key sections:

```yaml
upstreams:
  - name: "service-a"
    targets:
      - url: "http://localhost:3001"
        weight: 1
    load_balancer: round_robin   # or: weighted
    retry:
      attempts: 3
      delay: 100ms

routes:
  - path: "/api/v1/users"
    upstream: "service-a"
    auth_required: true
    cache_enabled: false
```

Environment variables override YAML keys using `_` as separator:

```bash
CACHE_REDIS_ENABLED=true CACHE_REDIS_ADDR=redis:6379 ./bin/gateway
```

---

## TLS

Generate self-signed certs for local dev:

```bash
bash scripts/gen-certs.sh
```

Then enable TLS in config:

```yaml
server:
  tls:
    enabled: true
    cert_file: ./certs/server.crt
    key_file:  ./certs/server.key
```

---

## Project Layout

```
cmd/gateway/main.go          Entry point; signal handling; graceful shutdown
internal/
  app/wire.go                Dependency injection / wiring
  config/config.go           Viper loader + hot-reload
  server/server.go           Fiber setup; route registration; health probes
  middleware/
    auth/                    JWT JWKS + API-key
    ratelimit/               Sliding-window counter (IP/key/user)
    cache/                   GET response cache
    circuitbreaker/          Per-upstream state machine
    ipblock/                 IP + CIDR deny-list
    bodylimit/               Max body size
    redirect/                HTTP→HTTPS
  proxy/proxy.go             Reverse proxy; retry + backoff
  loadbalancer/balancer.go   Round-robin & weighted strategies
  upstream/upstream.go       Target pool; healthy/unhealthy state
  health/checker.go          Upstream probes; /livez /readyz /healthz
  jwks/client.go             JWKS fetch/cache; manual RS256/ES256 verify
  metrics/metrics.go         Prometheus instruments
  logger/logger.go           Zap; hot-reloadable
  store/                     Key-value interface; Memory + Redis backends
pkg/errors/                  Sentinel errors; Wrap helper
configs/config.yaml          Example config
deployments/docker/          Dockerfile + docker-compose + prometheus.yml
scripts/                     gen-certs.sh
tests/unit/                  Unit tests
```

---

## Evolving to Enterprise Scale

| Concern | Path forward |
|---|---|
| **Distributed rate limiting** | Switch `store.Store` to Redis Cluster |
| **Config management** | Consul / etcd watcher instead of fsnotify |
| **Tracing** | Wire `go.opentelemetry.io/otel` exporter (Jaeger / OTLP) |
| **API key validation** | Replace no-op with PostgreSQL/Redis lookup |
| **mTLS** | Add `tls.Config` with `ClientAuth: tls.RequireAndVerifyClientCert` |
| **Plugin system** | Introduce `middleware.Chain` with runtime registration |
| **Multi-region** | Run behind anycast L4 LB; each pod is stateless |
| **Admin API** | `internal/admin` package with live config mutations over REST |

---

## License

MIT
