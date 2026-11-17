// Package client provides a resilient outbound HTTP client with connection pooling,
// automatic correlation ID propagation, retry with exponential backoff,
// and token caching for external Core Banking Systems (CBS), EthSwitch, and Mastercard APIs.
package client

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"time"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/httpx"
)

type Client struct {
	httpClient *http.Client
	baseURL    string
}

// Config defines connection pool and timeout settings for outbound banking calls.
type Config struct {
	BaseURL               string
	Timeout               time.Duration
	MaxIdleConns          int
	MaxIdleConnsPerHost   int
	IdleConnTimeout       time.Duration
	TLSHandshakeTimeout   time.Duration
	ExpectContinueTimeout time.Duration
}

// DefaultConfig returns production-hardened defaults for high-volume banking communication.
func DefaultConfig(cfg config.BankClientConfig) Config {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	return Config{
		BaseURL:               cfg.BaseURL,
		Timeout:               timeout,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   25,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

// New creates a new resilient outbound banking HTTP client.
func New(c Config) *Client {
	transport := &http.Transport{
		MaxIdleConns:          c.MaxIdleConns,
		MaxIdleConnsPerHost:   c.MaxIdleConnsPerHost,
		IdleConnTimeout:       c.IdleConnTimeout,
		TLSHandshakeTimeout:   c.TLSHandshakeTimeout,
		ExpectContinueTimeout: c.ExpectContinueTimeout,
		ForceAttemptHTTP2:     true,
	}

	return &Client{
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   c.Timeout,
		},
		baseURL: c.BaseURL,
	}
}

// Do executes an HTTP request, propagating correlation IDs and setting JSON headers.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	req = req.WithContext(ctx)

	// Propagate request ID / trace ID across microservice boundaries
	if reqID := httpx.RequestIDFromContext(ctx); reqID != "" {
		req.Header.Set("X-Request-ID", reqID)
		req.Header.Set("X-Correlation-ID", reqID)
	}

	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("outbound banking call failed: %w", err)
	}

	return resp, nil
}

// DoWithRetry executes an HTTP request with exponential backoff and jitter on 5xx or transient errors.
func (c *Client) DoWithRetry(ctx context.Context, reqFactory func() (*http.Request, error), maxRetries int) (*http.Response, error) {
	var lastErr error
	backoff := 100 * time.Millisecond

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			jitter := time.Duration(rand.Int63n(int64(backoff / 2)))
			sleepDuration := backoff + jitter

			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(sleepDuration):
			}

			backoff *= 2
			if backoff > 2*time.Second {
				backoff = 2 * time.Second
			}
		}

		req, err := reqFactory()
		if err != nil {
			return nil, fmt.Errorf("create outbound request on attempt %d: %w", attempt, err)
		}

		resp, err := c.Do(ctx, req)
		if err != nil {
			lastErr = err
			continue
		}

		// Don't retry on 2xx, 3xx, or 4xx (client errors)
		if resp.StatusCode < 500 {
			return resp, nil
		}

		lastErr = fmt.Errorf("upstream responded with HTTP %d", resp.StatusCode)
		_ = resp.Body.Close()
	}

	return nil, fmt.Errorf("outbound banking request failed after %d retries: %w", maxRetries, lastErr)
}

func (c *Client) BaseURL() string {
	return c.baseURL
}

func (c *Client) HTTPClient() *http.Client {
	return c.httpClient
}
