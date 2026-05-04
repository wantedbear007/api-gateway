// Package cache provides response caching middleware.
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/metrics"
	"github.com/yourorg/api-gateway/internal/store"
)

// Middleware caches GET responses keyed by path+query.
type Middleware struct {
	cfg     config.CacheConfig
	store   store.Store
	metrics *metrics.Metrics
}

func New(cfg config.CacheConfig, s store.Store, m *metrics.Metrics) *Middleware {
	return &Middleware{cfg: cfg, store: s, metrics: m}
}

type cachedResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    []byte            `json:"body"`
}

// Handler returns the Fiber middleware function.
func (m *Middleware) Handler() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !m.cfg.Enabled {
			return c.Next()
		}

		// Only cache GET requests.
		if c.Method() != fiber.MethodGet {
			return c.Next()
		}

		// Check if this route has caching enabled.
		cacheEnabled, _ := c.Locals("cache_enabled").(bool)
		if !cacheEnabled {
			return c.Next()
		}

		key := cacheKey(c)

		// Try cache hit.
		data, err := m.store.Get(context.Background(), key)
		if err == nil && data != nil {
			m.metrics.CacheHits.WithLabelValues("hit").Inc()
			c.Set("X-Cache", "HIT")
			return c.Send(data)
		}

		m.metrics.CacheHits.WithLabelValues("miss").Inc()

		// Execute upstream.
		if err := c.Next(); err != nil {
			return err
		}

		// Only cache 2xx responses.
		if c.Response().StatusCode() < 200 || c.Response().StatusCode() >= 300 {
			return nil
		}

		ttl := m.cfg.DefaultTTL
		if routeTTL, ok := c.Locals("cache_ttl").(time.Duration); ok && routeTTL > 0 {
			ttl = routeTTL
		}

		body := make([]byte, len(c.Response().Body()))
		copy(body, c.Response().Body())
		_ = m.store.Set(context.Background(), key, body, ttl)
		c.Set("X-Cache", "MISS")
		return nil
	}
}

func cacheKey(c *fiber.Ctx) string {
	raw := c.Path() + "?" + string(c.Request().URI().QueryString())
	sum := sha256.Sum256([]byte(raw))
	return "cache:" + hex.EncodeToString(sum[:])
}
