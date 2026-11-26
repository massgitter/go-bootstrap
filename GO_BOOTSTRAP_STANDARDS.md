# Official `go-bootstrap` Architecture Standards & Decisions

This document contains the complete and authoritative architecture standards, decisions, conventions, and configuration schemas established from the `go-bootstrap` and `superapp-kiosk-aop` projects. All microservices (including `superapp-cas`) must adhere strictly to these standards during any rebase or refactoring.

---

## 1. Core Architectural Separation

1. **Shared Platform Infrastructure (`internal/system/`)**:
   - Contains generic system concerns:
     - `config`: Configuration loading, validation, Vault KV v2 parsing, and secret masking.
     - `health`: Liveness and readiness probe management.
     - `errors`: Domain error modeling and RFC 7807 / standard error responses.
     - `scheduler`: Background task runner with distributed Redis locking.
     - `transport/http`: Gorilla Mux router, middleware stack, route prefixing, and crypto handlers.
     - `platform/persistence`: PostgreSQL (GORM/pgx + UoW transaction manager) and MongoDB (driver v2).
     - `platform/cache`: Redis client and in-memory cache with fallback.
     - `platform/crypto`: AES-256-GCM basic auth cipher, payload encryption/decryption, masking helpers.
     - `platform/httpx`: Standard HTTP responses (`PrettyPrint`, `HttpResponse`, `BuildHttpResponse`, `BuildDataResponse`, `WriteJSON`), reusable HTTP client, and standard middleware stack.
     - `platform/observability`: Structured logging via `log/slog` with automatic PCI/PII masking.
     - `platform/sms`: Standard Dashen SMS client.
   - **Rule**: Application-specific values (e.g. listening `Port`, custom vendor URLs, feature flags) must **never** be hardcoded into shared platform structs.

2. **Service Domain Modules (`internal/modules/`)**:
   - Contains business logic, domain entities, use cases, repository interfaces, and HTTP transport registrars.
   - Modules receive typed configurations, loggers, and database clients from `dependencies.go` (composition root).

---

## 2. HTTP Routing, BasePath & ServicePath

1. **Separation of BasePath & ServicePath**:
   - **`HTTPConfig.BasePath`**: The shared API gateway prefix common to all microservices (default: `"/v2.0/chatbirrapi"`).
     - **CRITICAL RULE**: `BasePath` represents the shared gateway prefix and **must NOT** contain the service-specific path (e.g., must NOT be `"/v2.0/chatbirrapi/cas"` or `"/v2.0/chatbirrapi/alias-profile"`).
   - **`ServicePath`**: The service-specific path segment defined at the service level:
     - For CAS: `"alias-profile"` (or `"cas"`).
     - For Kiosk: `"kiosk"`.
     - For Cards: `"mastercard"`.
     - For Cardless: `"card-less"`.

2. **Concatenation via `RoutePrefix()`**:
   - `cfg.HTTP.RoutePrefix(serviceOverride ...string)` automatically normalizes and joins BasePath and ServicePath:
     - BasePath `"/v2.0/chatbirrapi"` + ServicePath `"alias-profile"` $\rightarrow$ `"/v2.0/chatbirrapi/alias-profile"`.
     - Handles full URLs (e.g. `http://localhost:4112/v2.0/chatbirrapi`), trimming leading/trailing slashes.

3. **Strict Gateway Route Mounting**:
   - **ALL** HTTP routes must be mounted strictly under `RoutePrefix()`:
     - Liveness: `GET /v2.0/chatbirrapi/alias-profile/live`
     - Readiness: `GET /v2.0/chatbirrapi/alias-profile/ready`
     - Business routes: e.g. `POST /v2.0/chatbirrapi/alias-profile/...`
   - Requests to root `/` or un-concatenated `/v2.0/chatbirrapi/live` return HTTP 404, preventing gateway route collision.
   - **No `/api/v1/` prefixes anywhere**.

---

## 3. Clean Vault KV v2 Standard (Zero Backward Compatibility)

Per explicit architectural requirement: **"don't use backward compatibility. just use a clean vault config"**.

1. **Total Elimination of `routeFlatKey`**:
   - No legacy flat environment variables (e.g. `_JWTSECRET`, `MONGODB_URL`, `PG_URI`, `POSTGRES_DATABASE_HOST`, `PWDSecretKey`, `PWDiv`, `REDIS_HOST`).
   - `normalizeConfigInput` exclusively handles:
     1. Standard nested maps (`map[string]any`).
     2. Dot notation (`http.basePath`, `mongo.host`, `cas.port`).
     3. Canonical centralized SMS routing to `sms.url` (legacy `dashenSmsUrl` / `DASHEN_SMS_URL` routed to `sms.url`).

2. **Standard CamelCase `mapstructure` Tags**:
   - Every configuration struct field must be mapped with `mapstructure:"camelCase"`:
     - `HTTPConfig`: `basePath`, `servicePath`, `readTimeout`, `writeTimeout`, `idleTimeout`, `readHeaderTimeout`, `allowedOrigins`, `maxRequestBodyBytes`, `rateLimitPerMinute`.
     - `AuthConfig`: `jwtSecret`, `accessTokenTtl`, `refreshTokenTtl`, `internalSyncSecret`, `sessionThreshold`, `tempSessionTimeout`, `approveSecret`.
     - `CryptoConfig`: `pwdSecretKey`, `pwdIv`, `serverPrivateKey`, `serverPublicKey`.
     - `RedisConfig`: `address`, `host`, `port`, `db`, `dialTimeout`, `readTimeout`, `writeTimeout`, `basicAuth`.
     - `MemoryConfig`: `enabled`, `defaultTtl`, `maxEntries`.
     - `MongoConfig`: `enabled`, `host`, `port`, `authSource`, `basicAuth`, `connectTimeout`, `timeout`, `serverSelectionTimeout`, `heartbeatInterval`, `maxPoolSize`, `minPoolSize`, `options`.
     - `PostgresConfig`: `enabled`, `host`, `port`, `sslMode`, `basicAuth`, `options`, `maxOpenConns`, `maxIdleConns`, `connMaxLifetime`, `connMaxIdleTime`.
     - `SMSConfig`: `url`, `timeout`.
     - `PushTokenConfig`: `pushTokenType`, `pushTokenPrivateKey`, `pushTokenProjectId`, `pushTokenPrivateKeyId`, `pushTokenClientEmail`, `pushTokenClientId`, `pushTokenAuthUri`, `pushTokenTokenUri`, `pushTokenAuthProviderCertUrl`, `pushTokenClientCertUrl`, `pushTokenUniverseDomain`.
     - Service-Specific (`CardConfig`, `CASConfig`, `KioskConfig`, `AppConfig`): `port`, `servicePath`, `postgresDatabase`, `mongoDatabase`, `postgresEnabled`, `mongoEnabled`.

3. **Vault Secret Location**:
   - Path: `VAULT_PATH=secret/data/<serviceName>` (e.g. `secret/data/cas`).
   - Native KV v2 nested JSON payload format.

---

## 4. Database Credentials & Pre-Flight Verification

1. **Complete Removal of Plaintext Credentials & URIs**:
   - **`MongoConfig`**:
     - Removed `URI` string field.
     - Credentials are provided exclusively via AES-256-GCM encrypted `basicAuth` (`EncryptedBasicAuth`).
     - At runtime, `BuildMongoURI` dynamically constructs the authenticated URI (`mongodb://user:pass@host:port/dbname?authSource=...`) using decrypted credentials or falls back to an unauthenticated URI when `basicAuth` is empty.
   - **`PostgresConfig`**:
     - Removed plaintext `user`, `password`, and `uri` fields from the configuration struct.
     - Credentials are provided exclusively via AES-256-GCM encrypted `basicAuth` (`EncryptedBasicAuth`).
     - At runtime, `BuildPostgresDSN` dynamically formats the DSN:
       `host=... port=... user=... password=... dbname=... sslmode=...`

2. **AES-256-GCM Decryption**:
   - Encrypted `basicAuth` format: `<hexCipher>.<hexAuthTag>` (matches Node.js `crypto.createCipheriv("aes-256-gcm", ...)`).
   - Decrypted via `crypto.DecodeEncryptedBasicAuth(cfg.EncryptedBasicAuth, cryptoCfg.PWDSecretKey, cryptoCfg.PWDiv)` into `username:password`.

3. **Mandatory Infrastructure Pre-Flight Checks (`VerifyInfrastructureConnections`)**:
   - Implemented in `internal/system/app/app.go`:
     - Actively pings **PostgreSQL** (`sqlDB.PingContext(ctx)`), **Redis** (`client.Ping(ctx)`), and **MongoDB** (`client.PingContext(ctx)`).
     - Called as the first statement in `app.Run(ctx)`.
     - **Fail-Fast**: If any connection is `nil` or ping fails within 5 seconds, the application logs:
       `aborting startup: infrastructure connections not established`
       and immediately aborts startup with an error.
     - The HTTP listener (`server.ListenAndServe()`) and scheduler **never start** until all 3 infrastructure dependencies are verified connected.

---

## 5. Clean Vault JSON Schema Example (`secret/data/cas`)

```json
{
  "environment": "development",
  "logLevel": "INFO",
  "shutdownTimeout": "15s",
  "http": {
    "basePath": "/v2.0/chatbirrapi",
    "servicePath": "alias-profile",
    "readTimeout": "10s",
    "writeTimeout": "10s",
    "idleTimeout": "60s",
    "readHeaderTimeout": "5s",
    "allowedOrigins": ["*"],
    "maxRequestBodyBytes": 15728640,
    "rateLimitPerMinute": 600
  },
  "mongo": {
    "host": "localhost",
    "port": "27017",
    "authSource": "admin",
    "basicAuth": "",
    "connectTimeout": "10s",
    "timeout": "45s",
    "serverSelectionTimeout": "5s",
    "heartbeatInterval": "10s",
    "maxPoolSize": 50,
    "minPoolSize": 5
  },
  "postgres": {
    "host": "localhost",
    "port": 5432,
    "sslMode": "disable",
    "basicAuth": "d741f2ab49383ef4a042c411684a0461.caa6b206e991a5ffefdb92a3150cf39b",
    "maxOpenConns": 25,
    "maxIdleConns": 10,
    "connMaxLifetime": "15m",
    "connMaxIdleTime": "5m"
  },
  "cache": {
    "redis": {
      "address": "localhost:6379",
      "db": 0,
      "dialTimeout": "5s",
      "readTimeout": "3s",
      "writeTimeout": "3s",
      "basicAuth": ""
    },
    "memory": {
      "enabled": true,
      "defaultTtl": "5m",
      "maxEntries": 10000
    }
  },
  "auth": {
    "jwtSecret": "dev-jwt-secret-key-change-in-production-min-32-chars",
    "internalSyncSecret": "internal-service-secret-key",
    "sessionThreshold": "15",
    "tempSessionTimeout": "15",
    "approveSecret": "dGVzdC1hcHByb3ZlLXNlY3JldA==",
    "accessTokenTtl": "15m",
    "refreshTokenTtl": "168h"
  },
  "crypto": {
    "pwdSecretKey": "a5K4JInQb58FysNlqvE819ztBbmC03Mx",
    "pwdIv": "9HDEwrMudejuqaOW",
    "serverPrivateKey": "-----BEGIN PRIVATE KEY-----\n...\n-----END PRIVATE KEY-----",
    "serverPublicKey": "-----BEGIN PUBLIC KEY-----\n...\n-----END PUBLIC KEY-----"
  },
  "sms": {
    "url": "http://sms.bank.internal:8080",
    "timeout": "10s"
  },
  "pushToken": {
    "pushTokenType": "service_account",
    "pushTokenProjectId": "dashen-superapp",
    "pushTokenPrivateKeyId": "abcd1234efgh5678",
    "pushTokenPrivateKey": "-----BEGIN PRIVATE KEY-----\\n...\\n-----END PRIVATE KEY-----\\n",
    "pushTokenClientEmail": "firebase-adminsdk@dashen-superapp.iam.gserviceaccount.com",
    "pushTokenClientId": "1234567890",
    "pushTokenAuthUri": "https://accounts.google.com/o/oauth2/auth",
    "pushTokenTokenUri": "https://oauth2.googleapis.com/token",
    "pushTokenAuthProviderCertUrl": "https://www.googleapis.com/oauth2/v1/certs",
    "pushTokenClientCertUrl": "https://www.googleapis.com/robot/v1/metadata/x509/firebase-adminsdk%40dashen-superapp.iam.gserviceaccount.com",
    "pushTokenUniverseDomain": "googleapis.com"
  },
  "cas": {
    "port": "4112",
    "servicePath": "alias-profile",
    "postgresDatabase": "cas",
    "mongoDatabase": "cas_mongo_db"
  }
}
```

---

## 6. Testing & Quality Requirements

1. **Race Detection**:
   All unit and integration tests must pass with `-race`:
   ```bash
   go test -v -race -count=1 ./...
   ```
2. **Compilation**:
   Application entrypoint must build cleanly into `bin/`:
   ```bash
   go build -o bin/superapp-cas ./cmd
   ```
3. **Pre-Flight Startup Test**:
   Every service must include an `app_test.go` verifying that `app.Run` aborts immediately if PostgreSQL, Redis, or Mongo connections are uninitialized.
