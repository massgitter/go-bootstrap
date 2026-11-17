package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/crypto"
)

type Client struct {
	*goredis.Client
}

// Connect initializes a Redis client supporting standalone or Sentinel failover mode,
// and optional AES-GCM Vault-encrypted BasicAuth decryption.
// vaultKeys can optionally pass (secretKey, iv) for decrypting cfg.EncryptedBasicAuth.
func Connect(ctx context.Context, cfg config.RedisConfig, vaultKeys ...string) (*Client, error) {
	if !cfg.Enabled {
		return nil, errors.New("redis is disabled")
	}

	password := cfg.Password
	if cfg.EncryptedBasicAuth != "" {
		var secretKey, iv string
		if len(vaultKeys) >= 2 {
			secretKey, iv = vaultKeys[0], vaultKeys[1]
		}
		if secretKey == "" || iv == "" {
			return nil, errors.New("redis encrypted auth provided but secret key or IV is missing")
		}
		_, pwd, err := crypto.DecodeEncryptedBasicAuth(cfg.EncryptedBasicAuth, secretKey, iv)
		if err != nil {
			return nil, fmt.Errorf("failed to decode REDIS_BASICAUTH: %w", err)
		}
		password = pwd
	}

	var client *goredis.Client
	if cfg.SentinelEnabled {
		masterName := strings.TrimSpace(cfg.MasterName)
		if masterName == "" {
			masterName = "mymaster"
		}

		var sentinelAddrs []string
		if len(cfg.SentinelAddrs) > 0 {
			sentinelAddrs = cfg.SentinelAddrs
		} else if cfg.Host != "" {
			port := cfg.Port
			if port == 0 {
				port = 26379
			}
			hosts := strings.Split(cfg.Host, ",")
			for _, h := range hosts {
				if trimmed := strings.TrimSpace(h); trimmed != "" {
					if strings.Contains(trimmed, ":") {
						sentinelAddrs = append(sentinelAddrs, trimmed)
					} else {
						sentinelAddrs = append(sentinelAddrs, fmt.Sprintf("%s:%d", trimmed, port))
					}
				}
			}
		}

		if len(sentinelAddrs) == 0 {
			return nil, errors.New("redis sentinel enabled but no sentinel addresses provided")
		}

		dialTimeout := cfg.DialTimeout
		if dialTimeout <= 0 {
			dialTimeout = 3 * time.Second
		}
		readTimeout := cfg.ReadTimeout
		if readTimeout <= 0 {
			readTimeout = 3 * time.Second
		}
		writeTimeout := cfg.WriteTimeout
		if writeTimeout <= 0 {
			writeTimeout = 3 * time.Second
		}

		client = goredis.NewFailoverClient(&goredis.FailoverOptions{
			MasterName:    masterName,
			SentinelAddrs: sentinelAddrs,
			Password:      password,
			DB:            cfg.DB,
			DialTimeout:   dialTimeout,
			ReadTimeout:   readTimeout,
			WriteTimeout:  writeTimeout,
			MaxRetries:    3,
		})
	} else {
		opts := newOptions(cfg)
		if password != "" {
			opts.Password = password
		}
		client = goredis.NewClient(opts)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis connection: %w", err)
	}

	return &Client{Client: client}, nil
}

func (c *Client) Ping(ctx context.Context) error {
	return c.Client.Ping(ctx).Err()
}

func (c *Client) Get(ctx context.Context, key string) (string, error) {
	value, err := c.Client.Get(ctx, key).Result()
	if errors.Is(err, goredis.Nil) {
		return "", ErrCacheMiss
	}
	return value, err
}

func (c *Client) Set(ctx context.Context, key string, value string) error {
	return c.Client.Set(ctx, key, value, 0).Err()
}

func (c *Client) SetWithTTL(ctx context.Context, key string, value string, ttl time.Duration) error {
	return c.Client.Set(ctx, key, value, ttl).Err()
}

func (c *Client) Delete(ctx context.Context, key string) error {
	return c.Client.Del(ctx, key).Err()
}

func (c *Client) Publish(ctx context.Context, channel string, payload string) error {
	return c.Client.Publish(ctx, channel, payload).Err()
}

func (c *Client) Increment(ctx context.Context, key string) (int64, error) {
	return c.Client.Incr(ctx, key).Result()
}

func (c *Client) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return c.Client.Expire(ctx, key, ttl).Err()
}

// SetJSON marshals value to JSON and stores it with the given ttl.
func (c *Client) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	if key == "" {
		return errors.New("redis set JSON: key must not be empty")
	}
	bytes, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("redis set JSON: marshal value for key %s: %w", key, err)
	}
	return c.Client.Set(ctx, key, bytes, ttl).Err()
}

// GetJSON retrieves JSON data at key and unmarshals it into dest.
// Returns (true, nil) if found, (false, nil) if key does not exist.
func (c *Client) GetJSON(ctx context.Context, key string, dest any) (bool, error) {
	if key == "" {
		return false, errors.New("redis get JSON: key must not be empty")
	}
	if dest == nil {
		return false, errors.New("redis get JSON: nil destination provided")
	}

	data, err := c.Client.Get(ctx, key).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return false, nil
		}
		return false, err
	}

	if err := json.Unmarshal(data, dest); err != nil {
		return false, fmt.Errorf("redis get JSON: unmarshal cache value for key %s: %w", key, err)
	}
	return true, nil
}

// DeleteJSON deletes the given key.
func (c *Client) DeleteJSON(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("redis delete JSON: empty key")
	}
	return c.Client.Del(ctx, key).Err()
}

func newOptions(cfg config.RedisConfig) *goredis.Options {
	return &goredis.Options{
		Addr:         cfg.EffectiveAddress(),
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  cfg.DialTimeout,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
	}
}
