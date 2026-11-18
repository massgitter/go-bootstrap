#!/usr/bin/env bash
set -euo pipefail

# Scaffolds a new microservice from go-bootstrap
# Usage: ./scripts/new-service.sh <service-name> <service-path> <port> [target-dir]
# Example: ./scripts/new-service.sh superap-mdes-ms mdes 8082 ../superap-mdes-ms

NAME="${1:-}"
SERVICE_PATH="${2:-}"
PORT="${3:-}"
TARGET_DIR="${4:-}"

if [[ -z "$NAME" || -z "$SERVICE_PATH" || -z "$PORT" ]]; then
    echo "Usage: $0 <service-name> <service-path> <port> [target-dir]"
    echo "Example: $0 superap-mdes-ms mdes 8082 ../superap-mdes-ms"
    exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SOURCE_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

if [[ -z "$TARGET_DIR" ]]; then
    TARGET_DIR="$(dirname "$SOURCE_DIR")/$NAME"
fi

if [[ -d "$TARGET_DIR" ]]; then
    echo "Error: Target directory '$TARGET_DIR' already exists."
    exit 1
fi

echo "==> Scaffolding new microservice: $NAME"
echo "    Service Sub-Path: /v2.0/chatbirrapi/$SERVICE_PATH"
echo "    Listening Port:   $PORT"
echo "    Destination:      $TARGET_DIR"

mkdir -p "$TARGET_DIR"

# Copy template files excluding git, binaries, and local .env
rsync -av --exclude='.git' --exclude='bin' --exclude='.env' "$SOURCE_DIR/" "$TARGET_DIR/"

cd "$TARGET_DIR"

# Replace module name in go.mod
sed -i "s|module go-bootstrap|module $NAME|g" go.mod

# Replace import paths across all Go files
find . -type f -name '*.go' -exec sed -i "s|go-bootstrap/|${NAME}/|g" {} +

# Update .env.example with service-specific defaults
if [[ -f .env.example ]]; then
    sed -i "s|HTTP_SERVICE_PATH=.*|HTTP_SERVICE_PATH=$SERVICE_PATH|g" .env.example || true
    sed -i "s|PORT=.*|PORT=$PORT|g" .env.example || true
    sed -i "s|MONGO_DATABASE=.*|MONGO_DATABASE=${NAME//-/_}_db|g" .env.example || true
    sed -i "s|POSTGRES_DATABASE=.*|POSTGRES_DATABASE=${NAME//-/_}_db|g" .env.example || true
fi

echo "==> Updating go dependencies in $TARGET_DIR..."
go mod tidy || true

echo "==> Microservice '$NAME' successfully created at '$TARGET_DIR'!"
echo "    To get started:"
echo "      cd $TARGET_DIR"
echo "      cp .env.example .env"
echo "      make run"
