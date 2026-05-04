// Package ratelimit provides multi-strategy rate limiting: IP, API-key, user.
package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/metrics"
	"github.com/yourorg/api-gateway/internal/store"
)

// Limiter wraps the store and applies limits per strategy.
type Limiter struct {
	cfg     config.RateLimitConfig
	store   store.Store
	metrics *metrics.Metrics
}

func New(cfg config.RateLimitConfig, s store.Store, m *metrics.Metrics) *Limiter {
	return &Limiter{cfg: cfg, store: s, metrics: m}
}

// Middleware returns a Fiber handler enforcing all configured strategies.
func (l *Limiter) Middleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !l.cfg.Enabled {
			return c.Next()
		}

		for _, s := range l.cfg.Strategies {
			key, rps, burst := l.strategyParams(c, s)
			if key == "" {
				continue
			}
			allowed, remaining, err := l.check(c.Context(), key, rps, burst, l.cfg.Window)
			if err != nil {
				// fail open
				continue
			}
			c.Set("X-RateLimit-Limit", fmt.Sprintf("%d", rps))
			c.Set("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))
			if !allowed {
				l.metrics.RateLimitHits.WithLabelValues(s.Type).Inc()
				return fiber.ErrTooManyRequests
			}
		}
		return c.Next()
	}
}

func (l *Limiter) strategyParams(c *fiber.Ctx, s config.RateLimitStrategy) (key string, rps, burst int) {
	rps = s.RPS
	burst = s.Burst
	switch s.Type {
	case "ip":
		ip := c.IP()
		return "rl:ip:" + ip, rps, burst
	case "api_key":
		apiKey := c.Get("X-API-Key")
		if apiKey == "" {
			return "", 0, 0
		}
		return "rl:apikey:" + apiKey, rps, burst
	case "user":
		userID, _ := c.Locals("user_id").(string)
		if userID == "" {
			return "", 0, 0
		}
		return "rl:user:" + userID, rps, burst
	}
	return "", 0, 0
}

// check uses a sliding-window counter in the store.
func (l *Limiter) check(ctx context.Context, key string, rps, burst int, window time.Duration) (allowed bool, remaining int64, err error) {
	if window == 0 {
		window = time.Second
	}
	count, err := l.store.Incr(ctx, key, window)
	if err != nil {
		return true, 0, err
	}
	limit := int64(rps + burst)
	rem := limit - count
	if rem < 0 {
		rem = 0
	}
	return count <= limit, rem, nil
}
