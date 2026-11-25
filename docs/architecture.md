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
7. **Service-Specific Configuration Extensibility**: Shared platform configurations (`mongo`, `postgres`, `auth`, `basicAuth`, `cache`, `crypto`, `http`, `sms`, `pushToken`) are standardized in `internal/system/config`. Application-specific configuration values (such as the HTTP listening `Port`, service URLs, and business feature flags) must NOT be hardcoded into the shared `HTTPConfig` or boilerplate. Instead, each service defines its own service-specific configuration struct (e.g., `Card CardConfig`, `Kiosk KioskConfig`) and binds its own port to prevent port collisions across services.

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

### A. Dual Persistence & ACID Transactions (PostgreSQL + GORM & MongoDB)
* **PostgreSQL via GORM** (`platform/persistence/postgres/`):
  Used for transactional financial entities (vouchers, cards, contracts, accounts, aliases). Includes connection pool configuration (`MaxOpenConns`, `MaxIdleConns`, `ConnMaxLifetime`) and `/ready` health check integration.
* **Unit-of-Work (UoW) Transaction Manager** (`platform/persistence/postgres/uow.go`):
  Guarantees ACID transactions across multiple repositories in application use-cases via `uow.Execute(ctx, fn)`. Transparently propagates the active transaction through `ctx` via `postgres.ExtractDB(ctx, fallbackDB)` without coupling use-cases to GORM.
* **Versioned SQL Migrations** (`platform/persistence/postgres/migrator.go`):
  Atomic, per-migration transactional runner for production DDL (supporting `*.up.sql` and `*.down.sql` from embedded filesystems) with migration status tracking in `schema_migrations`.
* **MongoDB** (`platform/persistence/mongodb/`):
  Used for audit logs, user profiles, and event payloads.

### B. Banking Cryptography & Payload Middleware
* **secp256k1 ECDH** (`platform/crypto/ecdh.go`):
  Derives shared secrets between mobile app ephemeral keys and the backend server key.
* **AES-256-GCM** (`platform/crypto/aes_gcm.go`):
  End-to-end payload encryption with IV and SHA-256 checksum verification.
* **PIN / Password Cipher** (`platform/crypto/pin_cipher.go`):
  AES-GCM encryption for cardholder PINs and sensitive authentication credentials.
* **PCI-DSS Data Masking** (`platform/crypto/masking.go`):
  Standard 6+4 PAN masking (`MaskPAN`), CVV/PIN masking, account number masking, and structured JSON sanitization (`MaskJSONSensitiveFields`) to prevent credential leaks in logs and test payloads.
* **Payload Decryption Middleware** (`httpx/middleware/payload_crypto.go`):
  Transparently decrypts encrypted mobile requests, attaches the client public key to the request context, and restores plaintext JSON into `r.Body`. In development mode (`NODE_ENV=development`), automatically allows plaintext requests.

### C. Outbound Core Banking HTTP Client
* **Resilient Client** (`platform/client/client.go`):
  Connection pooling (`MaxIdleConns: 100`, `IdleConnTimeout: 90s`), correlation ID propagation (`X-Request-ID`, `X-Correlation-ID`), exponential backoff retry with jitter on upstream 5xx errors, and proxy routing.
* **Mutual TLS (mTLS) & Enterprise Root CAs**:
  Configurable client certificates and private keys (`ClientCertPEM`/`ClientKeyPEM`) and custom truststores (`RootCAPEM`) for bank intranets and payment schemes.
* **Upstream Circuit Breaker**:
  Configurable fast-failure breaker (`Closed`, `Open`, `HalfOpen`) preventing cascading failures and connection exhaustion during CBS or vendor outages.
* **OAuth2 Token Manager** (`platform/client/token.go`):
  Thread-safe token cache preventing token thrashing across concurrent requests and microservice instances.

### D. Financial Idempotency Middleware (`httpx/middleware/idempotency.go`)
* Guarantees exactly-once processing for financial mutating requests (card ordering, PIN change, debits).
* Intercepts `Idempotency-Key` headers, manages distributed locking in Redis (`SET NX EX`), caches completed responses, and replays them with `X-Cache: IDEMPOTENT-REPLAY`.

### E. Request Validation (`httpx.DecodeAndValidate`)
* Uses `github.com/go-playground/validator/v10` (`platform/httpx/request.go`).
* Validates struct tags (`validate:"required,numeric,len=10"`) and maps validation errors into structured `apperrors.Error` mapped to HTTP 400/422.

### F. Background Scheduler (`system/scheduler/`)
* **Cron Scheduling** (`system/scheduler/scheduler.go`):
  Uses `robfig/cron/v3` integrated with the application graceful shutdown lifecycle.
* **Distributed Locking**:
  `WithDistributedLock` decorator ensures scheduled jobs execute on **exactly one pod** in multi-replica deployments.

---

## 6. Service Configuration & Extension Guidelines

### A. Shared Platform vs. Service-Specific Configuration

The configuration system enforces a strict separation between shared infrastructure and microservice-specific settings:

| Config Layer | Scope | Where Defined | Examples |
| :--- | :--- | :--- | :--- |
| **Shared Platform** | Common to all services across Dashen Super-App | `internal/system/config` | MongoDB URI/cluster, PostgreSQL DSN/cluster, Redis host, JWT secrets, Basic Auth cipher, Crypto keys, SMS gateway (`SMSConfig`), Push notifications (`PushTokenConfig`), logging, shutdown timeout. |
| **Service-Specific** | Unique to the microservice / bounded application | Defined in each service (e.g., `cmd/` or service config package) | HTTP listening `Port` (e.g., `CARD_PORT`, `KIOSK_PORT`), service database names (`postgresDatabase`, `mongoDatabase`), upstream vendor URLs, business feature flags, workflow limits. |

### B. Defining Application-Specific Values & Port

Because multiple services cannot share the same port and each service has distinct runtime dependencies (including dedicated databases on shared database clusters), **application-specific values like `Port`, `PostgresDatabase`, and `MongoDatabase` must be added for each service** rather than baked into the shared platform `HTTPConfig`, `MongoConfig`, or `PostgresConfig`.

Each service defines its own top-level configuration struct that embeds the shared `Config` (or composes it) alongside its service-specific block:

```go
// Example: in superapp-card
type Config struct {
	Environment     config.Environment     `mapstructure:"environment"`
	LogLevel        slog.Level             `mapstructure:"logLevel"`
	ShutdownTimeout time.Duration          `mapstructure:"shutdownTimeout"`
	HTTP            config.HTTPConfig      `mapstructure:"http"`
	Mongo           config.MongoConfig     `mapstructure:"mongo"`
	Postgres        config.PostgresConfig  `mapstructure:"postgres"`
	Auth            config.AuthConfig      `mapstructure:"auth"`
	BasicAuth       config.BasicAuthConfig `mapstructure:"basicAuth"`
	Cache           config.CacheConfig     `mapstructure:"cache"`
	Crypto          config.CryptoConfig    `mapstructure:"crypto"`
	SMS             config.SMSConfig       `mapstructure:"sms"`
	PushToken       config.PushTokenConfig `mapstructure:"pushToken"`
	Card            CardConfig             `mapstructure:"card"`
}

type CardConfig struct {
	Port             int    `mapstructure:"port"` // or CARD_PORT in .env / Vault
	ServicePath      string `mapstructure:"servicePath"`
	PostgresDatabase string `mapstructure:"postgresDatabase"` // Postgres database for cards
	MongoDatabase    string `mapstructure:"mongoDatabase"`    // Mongo database for cards
	PostgresEnabled  bool   `mapstructure:"postgresEnabled"`  // Enable Postgres connection
	MongoEnabled     bool   `mapstructure:"mongoEnabled"`     // Enable Mongo connection
	// Card-specific settings (e.g. MastercardBaseURL, CoBrandedURL)
}
```

```go
// Example: in superapp-kiosk-aop
type Config struct {
	Environment     config.Environment     `mapstructure:"environment"`
	LogLevel        slog.Level             `mapstructure:"logLevel"`
	ShutdownTimeout time.Duration          `mapstructure:"shutdownTimeout"`
	HTTP            config.HTTPConfig      `mapstructure:"http"`
	Mongo           config.MongoConfig     `mapstructure:"mongo"`
	Postgres        config.PostgresConfig  `mapstructure:"postgres"`
	Auth            config.AuthConfig      `mapstructure:"auth"`
	BasicAuth       config.BasicAuthConfig `mapstructure:"basicAuth"`
	Cache           config.CacheConfig     `mapstructure:"cache"`
	Crypto          config.CryptoConfig    `mapstructure:"crypto"`
	SMS             config.SMSConfig       `mapstructure:"sms"`
	PushToken       config.PushTokenConfig `mapstructure:"pushToken"`
	Kiosk           KioskConfig            `mapstructure:"kiosk"`
}

type KioskConfig struct {
	Port             int    `mapstructure:"port"` // or KIOSK_PORT in .env / Vault
	ServicePath      string `mapstructure:"servicePath"`
	PostgresDatabase string `mapstructure:"postgresDatabase"` // Postgres database for kiosk
	MongoDatabase    string `mapstructure:"mongoDatabase"`    // Mongo database for kiosk
	PostgresEnabled  bool   `mapstructure:"postgresEnabled"`  // Enable Postgres connection
	MongoEnabled     bool   `mapstructure:"mongoEnabled"`     // Enable Mongo connection
	// Kiosk-specific settings (e.g. biometric match threshold, branch validation)
}
```

### C. Binding Service Port to the HTTP Server

In `cmd/main.go`, the application passes the resolved service port/address to `app.New`:

```go
// Bind the service-specific port to the HTTP server address:
serviceAddr := fmt.Sprintf(":%d", cfg.Card.Port)
// Or with specific host binding:
// serviceAddr := net.JoinHostPort(cfg.HTTP.Address, strconv.Itoa(cfg.Card.Port))

application := app.New(cfg.Config, logger, build, dependencies, serviceAddr)
```

This architectural rule ensures:
1. **Zero Port Collisions**: Services run side-by-side without port conflicts in local development, QA environments, and Kubernetes pod deployments.
2. **Standardized Platform Evolution**: Security patches, database connection pooling updates, and observability enhancements in `internal/system` apply uniformly across all services without breaking service-specific contracts.
3. **Fail-Fast Port Validation**: Services fail fast during startup if their specific port is missing or invalid.

### D. Shared BasePath and Gateway Routing

Each service across Dashen Super-App communicates through an API gateway prefix or reverse proxy path. The routing design strictly separates the **shared API gateway prefix** from the **service-specific sub-path**:

```go
type HTTPConfig struct {
	BasePath            string        `mapstructure:"basePath"`    // Shared API gateway prefix (e.g. "/v2.0/chatbirrapi")
	ServicePath         string        `mapstructure:"servicePath"` // Microservice sub-path (e.g. "kiosk", "mastercard")
	ReadTimeout         time.Duration `mapstructure:"readTimeout"`
	WriteTimeout        time.Duration `mapstructure:"writeTimeout"`
	IdleTimeout         time.Duration `mapstructure:"idleTimeout"`
	ReadHeaderTimeout   time.Duration `mapstructure:"readHeaderTimeout"`
	MaxRequestBodyBytes int64         `mapstructure:"maxRequestBodyBytes"`
	RateLimitPerMinute  int           `mapstructure:"rateLimitPerMinute"`
}
```

#### Shared Gateway BasePath vs. Service-Specific Path
- **`BasePath` (Shared Gateway Prefix)**: Standardized platform configuration shared across all microservices (default: `/v2.0/chatbirrapi`). It **must NOT** include specific service paths.
- **`ServicePath` (Service Sub-Path)**: Unique to each microservice domain (e.g., `"kiosk"` for `superapp-kiosk-aop`, `"mastercard"` for `superapp-card`, `"alias-profile"` for `cas`, `"card-less"` for `cardless-withdrawal`).

#### Safe Concatenation via `RoutePrefix()`
The helper method `cfg.HTTP.RoutePrefix(serviceOverride ...string)` safely concatenates `NormalizedBasePath()` and `NormalizedServicePath()`, handling full URLs, leading/trailing slashes, and deduplication:
```go
// Example:
// BasePath:    "http://localhost:8080/v2.0/chatbirrapi" -> NormalizedBasePath(): "/v2.0/chatbirrapi"
// ServicePath: "kiosk"                                  -> NormalizedServicePath(): "kiosk"
// RoutePrefix: "/v2.0/chatbirrapi/kiosk"
```

#### Route Mounting Under RoutePrefix
All HTTP routes (`/live`, `/ready`, `/crypto/...`, and module endpoints) are mounted under the concatenated `RoutePrefix` without redundant version sub-paths like `/api/v1/`:
- When configured:
  - `GET /v2.0/chatbirrapi/<service>/live`
  - `GET /v2.0/chatbirrapi/<service>/ready`
  - `POST /v2.0/chatbirrapi/<service>/crypto/encrypt-basic-auth`
  - `POST /v2.0/chatbirrapi/<service>/crypto/decrypt-basic-auth`
  - `/v2.0/chatbirrapi/<service>/<module-routes>`
- When both `BasePath` and `ServicePath` are empty (`""`), routes fallback to root `/` for isolated unit tests.




