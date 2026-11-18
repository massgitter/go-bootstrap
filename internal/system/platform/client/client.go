// Package client provides a resilient outbound HTTP client with connection pooling,
// automatic correlation ID propagation, retry with exponential backoff, circuit breaking,
// mutual TLS (mTLS), custom enterprise CA support, and token caching for external
// Core Banking Systems (CBS), EthSwitch, and payment network APIs.
package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"go-bootstrap/internal/system/platform/httpx"
)

var (
	// ErrCircuitOpen is returned when outbound calls are blocked due to frequent upstream failures.
	ErrCircuitOpen = errors.New("circuit breaker is open: upstream service unavailable")
)

// CircuitState represents the current operating state of the circuit breaker.
type CircuitState int

const (
	StateClosed CircuitState = iota
	StateHalfOpen
	StateOpen
)

func (s CircuitState) String() string {
	switch s {
	case StateClosed:
		return "CLOSED"
	case StateHalfOpen:
		return "HALF-OPEN"
	case StateOpen:
		return "OPEN"
	default:
		return "UNKNOWN"
	}
}

// CircuitBreakerConfig controls automatic fast-failure during upstream outages.
type CircuitBreakerConfig struct {
	Enabled          bool
	FailureThreshold int           // consecutive failures to trip open (default: 5)
	ResetTimeout     time.Duration // duration in open state before testing recovery (default: 30s)
	HalfOpenMaxCalls int           // max requests allowed in half-open state (default: 2)
}

// CircuitBreaker protects the application from cascading failures when an external
// service is down or timing out.
type CircuitBreaker struct {
	mu               sync.Mutex
	state            CircuitState
	failureCount     int
	successCount     int
	consecutiveCalls int
	lastFailureTime  time.Time
	config           CircuitBreakerConfig
}

// NewCircuitBreaker initializes a circuit breaker with production defaults.
func NewCircuitBreaker(cfg CircuitBreakerConfig) *CircuitBreaker {
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = 5
	}
	if cfg.ResetTimeout <= 0 {
		cfg.ResetTimeout = 30 * time.Second
	}
	if cfg.HalfOpenMaxCalls <= 0 {
		cfg.HalfOpenMaxCalls = 2
	}
	return &CircuitBreaker{
		state:  StateClosed,
		config: cfg,
	}
}

// Allow checks if the outbound call should be permitted through the circuit.
func (cb *CircuitBreaker) Allow() error {
	if cb == nil || !cb.config.Enabled {
		return nil
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()

	now := time.Now()
	if cb.state == StateOpen {
		if now.Sub(cb.lastFailureTime) > cb.config.ResetTimeout {
			cb.state = StateHalfOpen
			cb.consecutiveCalls = 0
			cb.successCount = 0
		} else {
			return ErrCircuitOpen
		}
	}

	if cb.state == StateHalfOpen {
		if cb.consecutiveCalls >= cb.config.HalfOpenMaxCalls {
			return ErrCircuitOpen
		}
		cb.consecutiveCalls++
	}

	return nil
}

// RecordSuccess records a successful upstream call, resetting or closing the breaker.
func (cb *CircuitBreaker) RecordSuccess() {
	if cb == nil || !cb.config.Enabled {
		return
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()

	if cb.state == StateHalfOpen {
		cb.successCount++
		if cb.successCount >= cb.config.HalfOpenMaxCalls {
			cb.state = StateClosed
			cb.failureCount = 0
			cb.consecutiveCalls = 0
			cb.successCount = 0
		}
	} else if cb.state == StateClosed {
		cb.failureCount = 0
	}
}

// RecordFailure records a failed upstream call, potentially tripping the circuit to Open.
func (cb *CircuitBreaker) RecordFailure() {
	if cb == nil || !cb.config.Enabled {
		return
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.lastFailureTime = time.Now()
	if cb.state == StateHalfOpen {
		cb.state = StateOpen
		cb.failureCount = cb.config.FailureThreshold
		cb.consecutiveCalls = 0
		cb.successCount = 0
	} else if cb.state == StateClosed {
		cb.failureCount++
		if cb.failureCount >= cb.config.FailureThreshold {
			cb.state = StateOpen
		}
	}
}

// State returns the current circuit state.
func (cb *CircuitBreaker) State() CircuitState {
	if cb == nil {
		return StateClosed
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.state
}

// TLSConfig defines Mutual TLS (mTLS) and custom Root CA truststore settings.
type TLSConfig struct {
	ClientCertPEM      []byte
	ClientKeyPEM       []byte
	ClientCertFile     string
	ClientKeyFile      string
	RootCAPEM          []byte
	RootCAFile         string
	InsecureSkipVerify bool
}

// Config defines connection pool, TLS, and resilience settings for outbound banking calls.
type Config struct {
	BaseURL               string
	Timeout               time.Duration
	MaxIdleConns          int
	MaxIdleConnsPerHost   int
	IdleConnTimeout       time.Duration
	TLSHandshakeTimeout   time.Duration
	ExpectContinueTimeout time.Duration
	ProxyURL              string
	TLS                   TLSConfig
	CircuitBreaker        CircuitBreakerConfig
}

// DefaultConfig returns production-hardened defaults for high-volume banking communication.
func DefaultConfig(baseURL string, timeout time.Duration) Config {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	return Config{
		BaseURL:               baseURL,
		Timeout:               timeout,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   25,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		CircuitBreaker: CircuitBreakerConfig{
			Enabled:          true,
			FailureThreshold: 5,
			ResetTimeout:     30 * time.Second,
			HalfOpenMaxCalls: 2,
		},
	}
}

// Client wraps an HTTP client with correlation tracking, connection pooling, and resilience.
type Client struct {
	httpClient *http.Client
	baseURL    string
	cb         *CircuitBreaker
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

	if c.ProxyURL != "" {
		if pURL, err := url.Parse(c.ProxyURL); err == nil {
			transport.Proxy = http.ProxyURL(pURL)
		}
	}

	tlsConfig, err := buildTLSConfig(c.TLS)
	if err == nil && tlsConfig != nil {
		transport.TLSClientConfig = tlsConfig
	}

	return &Client{
		httpClient: &http.Client{
			Transport: transport,
			Timeout:   c.Timeout,
		},
		baseURL: c.BaseURL,
		cb:      NewCircuitBreaker(c.CircuitBreaker),
	}
}

// Do executes an HTTP request, checking the circuit breaker, propagating correlation IDs,
// and recording upstream success/failure metrics.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	if err := c.cb.Allow(); err != nil {
		return nil, err
	}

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
		c.cb.RecordFailure()
		return nil, fmt.Errorf("outbound banking call failed: %w", err)
	}

	if resp.StatusCode >= 500 {
		c.cb.RecordFailure()
	} else {
		c.cb.RecordSuccess()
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
			// Do not retry if circuit breaker is open
			if errors.Is(err, ErrCircuitOpen) {
				return nil, err
			}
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

func (c *Client) CircuitBreaker() *CircuitBreaker {
	return c.cb
}

func buildTLSConfig(cfg TLSConfig) (*tls.Config, error) {
	tlsConf := &tls.Config{
		InsecureSkipVerify: cfg.InsecureSkipVerify,
	}
	hasCustomConfig := cfg.InsecureSkipVerify

	// Load Client Certificates for Mutual TLS (mTLS)
	var certPEM, keyPEM []byte
	if len(cfg.ClientCertPEM) > 0 && len(cfg.ClientKeyPEM) > 0 {
		certPEM, keyPEM = cfg.ClientCertPEM, cfg.ClientKeyPEM
	} else if cfg.ClientCertFile != "" && cfg.ClientKeyFile != "" {
		var err error
		certPEM, err = os.ReadFile(cfg.ClientCertFile)
		if err != nil {
			return nil, fmt.Errorf("read client cert file: %w", err)
		}
		keyPEM, err = os.ReadFile(cfg.ClientKeyFile)
		if err != nil {
			return nil, fmt.Errorf("read client key file: %w", err)
		}
	}

	if len(certPEM) > 0 && len(keyPEM) > 0 {
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse client x509 keypair: %w", err)
		}
		tlsConf.Certificates = []tls.Certificate{cert}
		hasCustomConfig = true
	}

	// Load Custom Root CA certificates
	var rootCAPEM []byte
	if len(cfg.RootCAPEM) > 0 {
		rootCAPEM = cfg.RootCAPEM
	} else if cfg.RootCAFile != "" {
		var err error
		rootCAPEM, err = os.ReadFile(cfg.RootCAFile)
		if err != nil {
			return nil, fmt.Errorf("read root ca file: %w", err)
		}
	}

	if len(rootCAPEM) > 0 {
		certPool, err := x509.SystemCertPool()
		if err != nil || certPool == nil {
			certPool = x509.NewCertPool()
		}
		if ok := certPool.AppendCertsFromPEM(rootCAPEM); ok {
			tlsConf.RootCAs = certPool
			hasCustomConfig = true
		}
	}

	if !hasCustomConfig {
		return nil, nil
	}
	return tlsConf, nil
}
