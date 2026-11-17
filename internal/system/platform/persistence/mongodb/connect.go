// Package mongodb owns MongoDB client lifecycle, pooling, TLS configuration, and DAL abstractions.
package mongodb

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/crypto"
)

type Client struct {
	*mongo.Client
	database string
}

// BuildMongoURI constructs a MongoDB connection URI using either direct cfg.URI,
// or by decoding cfg.EncryptedBasicAuth and combining host, port, db, and options.
func BuildMongoURI(cfg config.MongoConfig, vaultKeys ...string) (string, error) {
	if strings.TrimSpace(cfg.URI) != "" {
		return strings.TrimSpace(cfg.URI), nil
	}

	if strings.TrimSpace(cfg.EncryptedBasicAuth) == "" {
		return "", errors.New("MONGODB_BASICAUTH is missing from configuration")
	}

	var secretKey, iv string
	if len(vaultKeys) >= 2 {
		secretKey, iv = vaultKeys[0], vaultKeys[1]
	}
	if secretKey == "" || iv == "" {
		return "", errors.New("MONGODB_BASICAUTH provided but secret key or IV is missing")
	}

	username, password, err := crypto.DecodeEncryptedBasicAuth(cfg.EncryptedBasicAuth, secretKey, iv)
	if err != nil {
		return "", fmt.Errorf("failed to decode MONGODB_BASICAUTH: %w", err)
	}

	host := strings.TrimSpace(cfg.Host)
	port := strings.TrimSpace(cfg.Port)
	dbName := strings.TrimSpace(cfg.Database)
	authSource := strings.TrimSpace(cfg.AuthSource)
	mongoOptions := strings.TrimSpace(cfg.Options)

	if host == "" || dbName == "" {
		return "", errors.New("mongo host and database name are required")
	}

	uri := fmt.Sprintf(
		"mongodb://%s:%s@%s",
		url.QueryEscape(username),
		url.QueryEscape(password),
		host,
	)

	if !strings.Contains(host, ",") && port != "" {
		uri += ":" + port
	}

	uri += "/" + dbName

	queryParts := make([]string, 0, 2)
	if authSource != "" {
		queryParts = append(queryParts, "authSource="+url.QueryEscape(authSource))
	}
	if mongoOptions != "" {
		queryParts = append(queryParts, mongoOptions)
	}
	if len(queryParts) > 0 {
		uri += "?" + strings.Join(queryParts, "&")
	}

	return uri, nil
}

func Connect(ctx context.Context, cfg config.MongoConfig, vaultKeys ...string) (*Client, error) {
	uri, err := BuildMongoURI(cfg, vaultKeys...)
	if err != nil {
		return nil, fmt.Errorf("build mongo uri: %w", err)
	}

	connectTimeout := cfg.ConnectTimeout
	if connectTimeout <= 0 {
		connectTimeout = 10 * time.Second
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	serverSelectionTimeout := cfg.ServerSelectionTimeout
	if serverSelectionTimeout <= 0 {
		serverSelectionTimeout = 5 * time.Second
	}
	heartbeatInterval := cfg.HeartbeatInterval
	if heartbeatInterval <= 0 {
		heartbeatInterval = 10 * time.Second
	}
	maxPoolSize := cfg.MaxPoolSize
	if maxPoolSize <= 0 {
		maxPoolSize = 50
	}
	minPoolSize := cfg.MinPoolSize
	if minPoolSize <= 0 {
		minPoolSize = 5
	}

	clientOptions := options.Client().
		ApplyURI(uri).
		SetMaxPoolSize(maxPoolSize).
		SetMinPoolSize(minPoolSize).
		SetConnectTimeout(connectTimeout).
		SetTimeout(timeout).
		SetServerSelectionTimeout(serverSelectionTimeout).
		SetHeartbeatInterval(heartbeatInterval).
		SetRetryWrites(true).
		SetBSONOptions(&options.BSONOptions{ObjectIDAsHexString: true})

	applyMongoTLSOverrides(uri, clientOptions)

	client, err := mongo.Connect(clientOptions)
	if err != nil {
		return nil, fmt.Errorf("connect mongodb client: %w", err)
	}

	c := &Client{Client: client, database: cfg.Database}
	if err := c.PingContext(ctx); err != nil {
		_ = client.Disconnect(ctx)
		return nil, fmt.Errorf("ping mongodb connection: %w", err)
	}
	return c, nil
}

func (c *Client) PingContext(ctx context.Context) error {
	return c.Client.Ping(ctx, readpref.Primary())
}

func (c *Client) Close(ctx context.Context) error {
	return c.Client.Disconnect(ctx)
}

func (c *Client) Database() *mongo.Database {
	return c.Client.Database(c.database)
}

func applyMongoTLSOverrides(rawURI string, clientOptions *options.ClientOptions) {
	queryValues, err := mongoURIQueryValues(rawURI)
	if err != nil {
		return
	}

	if !mongoQueryBool(queryValues, "tls", "ssl") {
		return
	}

	if !mongoQueryBool(queryValues, "tlsAllowInvalidCertificates", "sslAllowInvalidCertificates", "tlsInsecure", "sslInsecure") {
		return
	}

	tlsConfig := &tls.Config{InsecureSkipVerify: true}
	if clientOptions.TLSConfig != nil {
		tlsConfig = clientOptions.TLSConfig.Clone()
		tlsConfig.InsecureSkipVerify = true
	}

	clientOptions.SetTLSConfig(tlsConfig)
}

func mongoURIQueryValues(rawURI string) (url.Values, error) {
	parsedURI, err := url.Parse(rawURI)
	if err != nil {
		return nil, err
	}
	return parsedURI.Query(), nil
}

func mongoQueryBool(values url.Values, keys ...string) bool {
	for _, key := range keys {
		for _, value := range values[key] {
			if strings.EqualFold(value, "true") {
				return true
			}
		}
	}
	return false
}
