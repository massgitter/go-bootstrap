# go-bootstrap

A production-grade, modular monolith architecture boilerplate for Go web services, built on Clean Architecture and Domain-Driven Design (DDD) principles.

---

## Features

- **Modular Monolith**: Strict bounded contexts (`internal/modules/<context>`) with decoupled inter-module adapters.
- **Clean 4-Layer Separation**: Pure `domain`, use-case `application`, `repository` (Mongo + Cache Decorator), and Chi `transport/http`.
- **Dual Configuration**: Supports HashiCorp Vault for enterprise secret management, with transparent direct `.env` fallback for quick local development.
- **Two-Tier Resilient Caching**: Redis-backed with in-memory LRU fallback and graceful error degradation.
- **JWT Authentication & Revocation**: Short-lived access tokens, refresh tokens, and JTI-based token revocation denylist.
- **Observability & Health**: Structured `log/slog` logging, dynamic dependency `/live` and `/ready` probes, request tracing (`X-Request-ID`).
- **Comprehensive Hardening**: Security headers, configurable CORS, payload size limit, and rate limiting (Redis or in-memory).

---

## Quick Start

### 1. Prerequisites
- Go 1.24+ installed
- Docker & Docker Compose (for MongoDB, Redis, Vault)

### 2. Start Infrastructure
```bash
make docker-up
```
Starts MongoDB (`localhost:27017`), Redis (`localhost:6379`), and Vault (`localhost:8200`).

### 3. Configure
```bash
cp .env.example .env
```
By default, `.env` runs in direct development mode with standard localhost MongoDB.
To use Vault:
```bash
make vault-seed
```

### 4. Run the Service
```bash
make run
```
Service starts on `http://localhost:8080`.
- Liveness check: `GET http://localhost:8080/v2.0/chatbirrapi/mastercard/live`
- Readiness check: `GET http://localhost:8080/v2.0/chatbirrapi/mastercard/ready`
- Sample API: `GET http://localhost:8080/v2.0/chatbirrapi/mastercard/items`

---

## Testing

Run all unit and integration tests with the race detector:
```bash
make test
```

Format code and run static analysis:
```bash
make fmt
make vet
```

---

## Project Layout

```
cmd/
  main.go                      # Entrypoint: load config, bootstrap dependencies, run.
docs/
  architecture.md              # Reusable architectural blueprint & module creation guide.
internal/
  modules/
    item/                      # Reference bounded context demonstrating all 4 layers
      domain/                  # Pure entities & state transitions
      application/             # Service, commands, consumer-defined repository interface
      repository/
        mongo/                 # MongoDB implementation with optimistic locking
        cache/                 # Cache-aside decorator with memory isolation
      transport/
        http/                  # Chi HTTP handlers, wire DTOs, route registration
  system/
    app/                       # Composition root: wires the full object graph
    config/                    # Vault & Env configuration loader
    errors/                    # Machine-readable application error codes
    health/                    # /live and /ready health checks
    platform/                  # MongoDB, Redis, memory cache, middleware, logging
    transport/http/            # Shared Chi router and global middleware
```

See [docs/architecture.md](docs/architecture.md) for full architectural guidelines.
