package app

import (
	"time"

	"go-bootstrap/internal/system/config"
	platformcache "go-bootstrap/internal/system/platform/cache"
	rediscache "go-bootstrap/internal/system/platform/cache/redis"
	appmiddleware "go-bootstrap/internal/system/platform/httpx/middleware"
)

const (
	EntityCacheTTL = 5 * time.Minute
	ListCacheTTL   = 30 * time.Second
)

func newModuleCache[V any](deps *RuntimeDependencies, cfg config.Config, keyPrefix string) platformcache.Cache[V] {
	var redisClient rediscache.KVClient
	if deps.Redis != nil {
		redisClient = deps.Redis
	}
	return platformcache.NewCache[V](redisClient, keyPrefix, cfg.Cache.Memory.Enabled, cfg.Cache.Memory.DefaultTTL, cfg.Cache.Memory.MaxEntries)
}

func cachingEnabled(_ config.Config) bool {
	return true
}

func newRateLimitStore(deps RuntimeDependencies) appmiddleware.RateLimitStore {
	if deps.Redis != nil {
		return appmiddleware.NewRedisRateLimitStore(deps.Redis, "ratelimit:")
	}
	return appmiddleware.NewMemoryRateLimitStore()
}
