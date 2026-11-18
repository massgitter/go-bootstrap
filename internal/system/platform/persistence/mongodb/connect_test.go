package mongodb

import (
	"crypto/tls"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/crypto"
)

func TestBuildMongoURI(t *testing.T) {
	key := "01234567890123456789012345678901"
	iv := "012345678901"

	// Unauthenticated URI
	unauthCfg := config.MongoConfig{
		Host:     "localhost",
		Port:     "27017",
		Database: "my_db",
	}
	uri, err := BuildMongoURI(unauthCfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if uri != "mongodb://localhost:27017/my_db" {
		t.Fatalf("expected unauthenticated URI, got %s", uri)
	}

	// Encrypted basic auth URI construction
	encrypted, err := crypto.EncodeEncryptedBasicAuth("dbuser", "p@ss:w/ord", key, iv)
	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}

	cfg := config.MongoConfig{
		Host:               "mongo-host",
		Port:               "27018",
		Database:           "cards_db",
		AuthSource:         "admin",
		Options:            "replicaSet=rs0&tls=true",
		EncryptedBasicAuth: encrypted,
		ConnectTimeout:     10 * time.Second,
	}

	uri, err = BuildMongoURI(cfg, key, iv)
	if err != nil {
		t.Fatalf("BuildMongoURI failed: %v", err)
	}

	expectedPrefix := "mongodb://dbuser:p%40ss%3Aw%2Ford@mongo-host:27018/cards_db?"
	if len(uri) < len(expectedPrefix) || uri[:len(expectedPrefix)] != expectedPrefix {
		t.Fatalf("unexpected generated URI: %s", uri)
	}
}

func TestApplyMongoTLSOverrides(t *testing.T) {
	clientOpts := options.Client()

	// Insecure TLS enabled via query
	uri := "mongodb://user:pass@localhost:27017/db?tls=true&tlsAllowInvalidCertificates=true"
	applyMongoTLSOverrides(uri, clientOpts)

	if clientOpts.TLSConfig == nil {
		t.Fatal("expected TLSConfig to be set, got nil")
	}
	if !clientOpts.TLSConfig.InsecureSkipVerify {
		t.Fatal("expected InsecureSkipVerify to be true")
	}

	// Normal TLS without invalid certs allowed
	clientOptsNormal := options.Client()
	normalURI := "mongodb://user:pass@localhost:27017/db?tls=true"
	applyMongoTLSOverrides(normalURI, clientOptsNormal)
	if clientOptsNormal.TLSConfig != nil {
		t.Fatal("expected TLSConfig to remain nil for normal TLS")
	}

	// Pre-existing TLSConfig cloned
	existingTLS := &tls.Config{ServerName: "mongoserver"}
	clientOptsCustom := options.Client().SetTLSConfig(existingTLS)
	insecureURI := "mongodb://user:pass@localhost:27017/db?ssl=true&sslInsecure=true"
	applyMongoTLSOverrides(insecureURI, clientOptsCustom)
	if !clientOptsCustom.TLSConfig.InsecureSkipVerify {
		t.Fatal("expected InsecureSkipVerify on cloned TLS config")
	}
	if clientOptsCustom.TLSConfig.ServerName != "mongoserver" {
		t.Fatalf("expected preserved ServerName, got %s", clientOptsCustom.TLSConfig.ServerName)
	}
}
