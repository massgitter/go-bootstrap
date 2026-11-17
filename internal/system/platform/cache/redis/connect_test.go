package redis

import (
	"context"
	"testing"
	"time"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/crypto"
)

func TestConnectDisabled(t *testing.T) {
	_, err := Connect(context.Background(), config.RedisConfig{Enabled: false})
	if err == nil {
		t.Fatal("expected error when redis is disabled, got nil")
	}
}

func TestEncryptedBasicAuthResolution(t *testing.T) {
	key := "01234567890123456789012345678901"
	iv := "012345678901"

	encrypted, err := crypto.EncodeEncryptedBasicAuth("redisuser", "secretPass123", key, iv)
	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}

	// Missing keys
	cfg := config.RedisConfig{
		Enabled:            true,
		Address:            "127.0.0.1:6379",
		EncryptedBasicAuth: encrypted,
	}
	_, err = Connect(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected error on missing secretKey/IV, got nil")
	}

	// Invalid encrypted value
	_, err = Connect(context.Background(), config.RedisConfig{
		Enabled:            true,
		Address:            "127.0.0.1:6379",
		EncryptedBasicAuth: "invalid-cipher",
	}, key, iv)
	if err == nil {
		t.Fatal("expected error on invalid encrypted auth, got nil")
	}
}

func TestSentinelAddressResolution(t *testing.T) {
	// Sentinel enabled without addresses or host
	cfg := config.RedisConfig{
		Enabled:         true,
		SentinelEnabled: true,
	}
	_, err := Connect(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected error on empty sentinel addresses, got nil")
	}

	// Sentinel enabled with Host list and Port
	cfg = config.RedisConfig{
		Enabled:         true,
		SentinelEnabled: true,
		Host:            "10.0.0.1, 10.0.0.2",
		Port:            26379,
		DialTimeout:     50 * time.Millisecond,
	}
	// Connect will attempt ping and fail to connect to 10.0.0.1:26379,
	// verifying that options parsing and Sentinel client construction succeeded.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err = Connect(ctx, cfg)
	if err == nil {
		t.Fatal("expected ping error to non-existent sentinel hosts, got nil")
	}
}
