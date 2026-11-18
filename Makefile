GO ?= go

VAULT_ADDR ?= http://127.0.0.1:8200
VAULT_TOKEN ?= bootstrap-dev-root-token
VAULT_PATH_BOOTSTRAP ?= secret/data/go-bootstrap-dev
VAULT_MOUNT := $(firstword $(subst /, ,$(VAULT_PATH_BOOTSTRAP)))

.PHONY: run build test fmt vet docker-up docker-down vault-seed new-service

new-service:
	@if [ -z "$(NAME)" ] || [ -z "$(SERVICE_PATH)" ] || [ -z "$(PORT)" ]; then \
		echo "Usage: make new-service NAME=<name> SERVICE_PATH=<path> PORT=<port>"; \
		echo "Example: make new-service NAME=superap-mdes-ms SERVICE_PATH=mdes PORT=8082"; \
		exit 1; \
	fi
	@./scripts/new-service.sh "$(NAME)" "$(SERVICE_PATH)" "$(PORT)"

run:
	$(GO) run ./cmd

build:
	$(GO) build -o bin/go-bootstrap ./cmd

test:
	$(GO) test -v -race ./...

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

docker-up:
	docker compose up -d

docker-down:
	docker compose down -v

vault-seed:
	@curl -s -o /dev/null -w '' -X POST \
		-H "X-Vault-Token: $(VAULT_TOKEN)" \
		-H "Content-Type: application/json" \
		-d '{"type":"kv-v2"}' \
		$(VAULT_ADDR)/v1/sys/mounts/$(VAULT_MOUNT) || true
	curl -sf -X POST \
		-H "X-Vault-Token: $(VAULT_TOKEN)" \
		-H "Content-Type: application/json" \
		-d '{"data":{"serviceName":"go-bootstrap","environment":"development","logLevel":"INFO","shutdownTimeout":"15s","http":{"basePath":"/v2.0/chatbirrapi","servicePath":"mastercard","host":"0.0.0.0","port":8080,"readTimeout":"10s","writeTimeout":"10s","idleTimeout":"60s","readHeaderTimeout":"5s","allowedOrigins":["http://localhost:3000"],"maxRequestBodyBytes":2097152,"rateLimitPerMinute":600},"mongo":{"uri":"mongodb://localhost:27017","database":"bootstrap_db","connectTimeout":"10s"},"auth":{"jwtSecret":"dev-secret-change-in-production-min-32-chars-long","accessTokenTtl":"1h","refreshTokenTtl":"168h","internalSyncSecret":"internal-service-secret-key"},"cache":{"redis":{"enabled":false,"address":"localhost:6379","db":0,"dialTimeout":"5s","readTimeout":"3s","writeTimeout":"3s"},"memory":{"enabled":true,"defaultTTL":"5m","maxEntries":5000}}}}' \
		$(VAULT_ADDR)/v1/$(VAULT_PATH_BOOTSTRAP)
	@echo "\nSeeded $(VAULT_PATH_BOOTSTRAP) in Vault successfully."
