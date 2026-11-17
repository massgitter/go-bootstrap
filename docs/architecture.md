# Architecture Blueprint & Guidelines

This document serves as the reusable blueprint and specification for services built on this modular monolith architecture.

---

## 1. Core Principles

1. **Modular Monolith over Microservices**: Keep all business contexts inside a single deployable binary. Enforce strict boundaries in code so that extraction into a microservice is frictionless if scale ever demands it.
2. **Zero Framework Dependencies in Domain**: `domain/` contains only business entities, state machines, and pure logic. No MongoDB BSON tags, no HTTP annotations, no external framework imports.
3. **Consumer-Driven Interfaces**: Application use cases define the interfaces they require (`Repository`, `NotificationRaiser`, etc.). The outer layers (Mongo, Redis, Adapters) implement them.
4. **Decoupled Inter-Module Communication**: Modules **never** import other business modules directly. If Module A needs Module B, Module A defines an interface in its `application/` layer, and an adapter maps them at the composition root (`internal/system/app/dependencies.go`).
5. **Fail-Fast Configuration**: Config is validated strictly on startup before listening on ports. No silent zero values for required secrets or database URIs.
6. **Graceful Degradation for Optimization**: Caching and rate limiting are performance optimizations. If Redis is down, the system degrades to in-memory caching or misses safely rather than taking the service down.

---

## 2. Directory Layout & Layer Responsibilities

```
cmd/
  main.go                      # Process entrypoint: load config, bootstrap dependencies, run.
internal/
  modules/
    <bounded-context>/         # One folder per business domain (e.g. item, user, billing)
      domain/                  # Pure entities, value objects, state machines
      application/             # Use cases, commands, consumer-defined repository interfaces
      repository/
        mongo/                 # MongoDB queries & index definitions
        cache/                 # Cache-aside decorator with copy-in/copy-out semantics
      transport/
        http/                  # Chi HTTP handlers, route definitions, wire DTOs
  system/
    app/                       # Composition root: wires all dependencies and starts HTTP server
    config/                    # Vault / Environment config loader with fail-fast validation
    errors/                    # Application errors carrying machine codes & HTTP statuses
    health/                    # /live and /ready checks
    version/                   # Version, commit, build metadata
    transport/http/            # Shared router, global middleware, /live and /ready
    platform/                  # Shared infrastructure implementations
      observability/           # Structured logging (log/slog)
      persistence/mongodb/     # MongoDB connection lifecycle & ping
      cache/                   # Cache[V] interface, Redis client, in-memory LRU store
      httpx/                   # HTTP context, pagination, error serialization, and middleware
```

---

## 3. How to Add a New Business Module

To add a new domain module (e.g., `billing`):

### Step 1: Create Domain (`internal/modules/billing/domain/`)
* Define your core entities (`Invoice`, `Transaction`).
* Implement invariants and state transitions (e.g., `CanTransition(from, to)`).
* Provide a `Clone()` method on entities to guarantee defensive memory isolation.

### Step 2: Create Application (`internal/modules/billing/application/`)
* Define input commands (e.g., `CreateInvoiceCommand`).
* Define the `Repository` interface specifying the storage operations this use-case needs.
* Implement the `Service` with business logic and optimistic concurrency handling.

### Step 3: Create Repository (`internal/modules/billing/repository/`)
* `mongo/`: Implement `application.Repository` using MongoDB. Create `EnsureIndexes(ctx)` for unique keys and query patterns.
* `cache/`: Implement the cache-aside decorator wrapping `mongo.Repository` using `platformcache.Cache[V]`.

### Step 4: Create Transport (`internal/modules/billing/transport/http/`)
* Define request/response DTOs (never leak database models or sensitive domain fields to clients).
* Implement `RegisterRoutes(router chi.Router)`.

### Step 5: Wire in Composition Root (`internal/system/app/dependencies.go`)
* Instantiate the repository, cache decorator, service, and HTTP handler in `RegisterRuntimeModules`.
* Append the handler to `deps.Registrars`.

---

## 4. Cross-Module Communication Pattern

When `Module A` (e.g., `orders`) needs data from `Module B` (e.g., `catalog`):

```mermaid
graph LR
    subgraph Module A [Orders Module]
        OrderService[Orders Application Service]
        CatalogLookup[<<interface>> ProductLookup]
    end

    subgraph Module B [Catalog Module]
        CatalogService[Catalog Application Service]
    end

    subgraph Composition Root [app/dependencies.go]
        Adapter[catalogadapter.Adapter]
    end

    OrderService --> CatalogLookup
    Adapter -.->|implements| CatalogLookup
    Adapter -->|calls| CatalogService
```

1. In `internal/modules/orders/application/`: define a minimal interface `ProductLookup`:
   ```go
   type ProductLookup interface {
       GetProductPrice(ctx context.Context, productID string) (float64, error)
   }
   ```
2. In `internal/modules/orders/catalogadapter/adapter.go`: implement that interface by calling `CatalogService`.
3. In `internal/system/app/dependencies.go`: construct the adapter and pass it into `OrderService`.

---

## 5. Banking Platform Capabilities

### A. Dual Persistence (PostgreSQL + GORM & MongoDB)
* **PostgreSQL via GORM** (`platform/persistence/postgres/`):
  Used for transactional financial entities (vouchers, cards, contracts, accounts, aliases). Includes connection pool configuration (`MaxOpenConns`, `MaxIdleConns`, `ConnMaxLifetime`) and `/ready` health check integration.
* **MongoDB** (`platform/persistence/mongodb/`):
  Used for audit logs, user profiles, and event payloads.

### B. Banking Cryptography & Payload Middleware
* **secp256k1 ECDH** (`platform/crypto/ecdh.go`):
  Derives shared secrets between mobile app ephemeral keys and the backend server key.
* **AES-256-GCM** (`platform/crypto/aes_gcm.go`):
  End-to-end payload encryption with IV and SHA-256 checksum verification.
* **PIN / Password Cipher** (`platform/crypto/pin_cipher.go`):
  AES-GCM encryption for cardholder PINs and sensitive authentication credentials.
* **Payload Decryption Middleware** (`httpx/middleware/payload_crypto.go`):
  Transparently decrypts encrypted mobile requests, attaches the client public key to the request context, and restores plaintext JSON into `r.Body`. In development mode (`NODE_ENV=development`), automatically allows plaintext requests.

### C. Outbound Core Banking HTTP Client
* **Resilient Client** (`platform/client/client.go`):
  Connection pooling (`MaxIdleConns: 100`, `IdleConnTimeout: 90s`), correlation ID propagation (`X-Request-ID`, `X-Correlation-ID`), and exponential backoff retry with jitter on upstream 5xx errors.
* **OAuth2 Token Manager** (`platform/client/token.go`):
  Thread-safe token cache preventing token thrashing across concurrent requests and microservice instances.

### D. Request Validation (`httpx.DecodeAndValidate`)
* Uses `github.com/go-playground/validator/v10` (`platform/httpx/request.go`).
* Validates struct tags (`validate:"required,numeric,len=10"`) and maps validation errors into structured `apperrors.Error` mapped to HTTP 400/422.

### E. Background Scheduler (`system/scheduler/`)
* **Cron Scheduling** (`system/scheduler/scheduler.go`):
  Uses `robfig/cron/v3` integrated with the application graceful shutdown lifecycle.
* **Distributed Locking**:
  `WithDistributedLock` decorator ensures scheduled jobs execute on **exactly one pod** in multi-replica deployments.
