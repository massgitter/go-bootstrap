package client

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type TokenFetcher interface {
	FetchToken(ctx context.Context) (token string, expiresIn time.Duration, err error)
}

type TokenFetcherFunc func(ctx context.Context) (string, time.Duration, error)

func (f TokenFetcherFunc) FetchToken(ctx context.Context) (string, time.Duration, error) {
	return f(ctx)
}

// TokenManager manages caching and safe renewal of OAuth2 / Core Banking API Bearer tokens.
type TokenManager struct {
	fetcher      TokenFetcher
	mu           sync.RWMutex
	token        string
	expiresAt    time.Time
	safetyMargin time.Duration
}

func NewTokenManager(fetcher TokenFetcher, safetyMargin time.Duration) *TokenManager {
	if safetyMargin <= 0 {
		safetyMargin = 60 * time.Second
	}
	return &TokenManager{
		fetcher:      fetcher,
		safetyMargin: safetyMargin,
	}
}

// GetToken returns a valid cached token or safely fetches a new one if expired or nearing expiration.
func (m *TokenManager) GetToken(ctx context.Context) (string, error) {
	m.mu.RLock()
	if m.token != "" && time.Now().Add(m.safetyMargin).Before(m.expiresAt) {
		tok := m.token
		m.mu.RUnlock()
		return tok, nil
	}
	m.mu.RUnlock()

	m.mu.Lock()
	defer m.mu.Unlock()

	// Double-check under write lock
	if m.token != "" && time.Now().Add(m.safetyMargin).Before(m.expiresAt) {
		return m.token, nil
	}

	token, expiresIn, err := m.fetcher.FetchToken(ctx)
	if err != nil {
		return "", fmt.Errorf("fetch banking token: %w", err)
	}

	m.token = token
	m.expiresAt = time.Now().Add(expiresIn)
	return m.token, nil
}
