// Package circuitbreaker provides a per-upstream circuit-breaker middleware.
package circuitbreaker

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/metrics"
)

type state int32

const (
	stateClosed   state = 0
	stateOpen     state = 1
	stateHalfOpen state = 2
)

// Breaker is a per-upstream circuit breaker.
type Breaker struct {
	name      string
	threshold int
	timeout   time.Duration
	metrics   *metrics.Metrics

	mu        sync.Mutex
	st        state
	failures  int
	openedAt  time.Time
}

func newBreaker(name string, cfg config.CircuitBreakerConfig, m *metrics.Metrics) *Breaker {
	return &Breaker{
		name:      name,
		threshold: cfg.Threshold,
		timeout:   cfg.Timeout,
		metrics:   m,
	}
}

func (b *Breaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	switch state(atomic.LoadInt32((*int32)(&b.st))) {
	case stateClosed:
		return true
	case stateOpen:
		if time.Since(b.openedAt) > b.timeout {
			b.st = stateHalfOpen
			return true
		}
		return false
	case stateHalfOpen:
		return true
	}
	return true
}

func (b *Breaker) success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures = 0
	b.st = stateClosed
}

func (b *Breaker) failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	if b.failures >= b.threshold {
		if b.st != stateOpen {
			b.st = stateOpen
			b.openedAt = time.Now()
			if b.metrics != nil {
				b.metrics.CircuitBreaker.WithLabelValues(b.name, "opened").Inc()
			}
		}
	}
}

// -----------------------------------------------------------------
// Registry maps upstream name → Breaker
// -----------------------------------------------------------------

type Registry struct {
	cfg     config.CircuitBreakerConfig
	metrics *metrics.Metrics
	mu      sync.RWMutex
	breakers map[string]*Breaker
}

func NewRegistry(cfg config.CircuitBreakerConfig, m *metrics.Metrics) *Registry {
	return &Registry{
		cfg:      cfg,
		metrics:  m,
		breakers: make(map[string]*Breaker),
	}
}

func (r *Registry) get(upstream string) *Breaker {
	r.mu.RLock()
	b, ok := r.breakers[upstream]
	r.mu.RUnlock()
	if ok {
		return b
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b = newBreaker(upstream, r.cfg, r.metrics)
	r.breakers[upstream] = b
	return b
}

// Middleware returns a Fiber handler that enforces the circuit breaker.
// The upstream name must be stored in c.Locals("upstream") by the router.
func (r *Registry) Middleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !r.cfg.Enabled {
			return c.Next()
		}
		upstreamName, _ := c.Locals("upstream").(string)
		if upstreamName == "" {
			return c.Next()
		}
		b := r.get(upstreamName)
		if !b.allow() {
			return fiber.NewError(fiber.StatusServiceUnavailable,
				fmt.Sprintf("circuit breaker open for upstream %q", upstreamName))
		}
		if err := c.Next(); err != nil {
			b.failure()
			return err
		}
		status := c.Response().StatusCode()
		if status >= 500 {
			b.failure()
		} else {
			b.success()
		}
		return nil
	}
}
