// Package health provides upstream health checking and gateway probes.
package health

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/logger"
	"github.com/yourorg/api-gateway/internal/upstream"
	"go.uber.org/zap"
)

// Checker continuously polls upstream targets.
type Checker struct {
	client *http.Client
	checks []*upstreamCheck
	wg     sync.WaitGroup
	done   chan struct{}
}

type upstreamCheck struct {
	name      string
	pool      *upstream.Pool
	cfg       config.HealthCheckConfig
}

func NewChecker() *Checker {
	return &Checker{
		client: &http.Client{Timeout: 5 * time.Second},
		done:   make(chan struct{}),
	}
}

// Register adds a pool to health-checking.
func (c *Checker) Register(name string, pool *upstream.Pool, cfg config.HealthCheckConfig) {
	if !cfg.Enabled {
		return
	}
	if cfg.Timeout > 0 {
		// per-upstream timeout
	}
	c.checks = append(c.checks, &upstreamCheck{name: name, pool: pool, cfg: cfg})
}

// Start launches goroutines for each registered upstream.
func (c *Checker) Start(ctx context.Context) {
	for _, chk := range c.checks {
		chk := chk
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.runLoop(ctx, chk)
		}()
	}
}

// Stop signals all goroutines and waits.
func (c *Checker) Stop() {
	close(c.done)
	c.wg.Wait()
}

func (c *Checker) runLoop(ctx context.Context, chk *upstreamCheck) {
	ticker := time.NewTicker(chk.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-c.done:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, t := range chk.pool.All() {
				go c.probe(chk, t)
			}
		}
	}
}

func (c *Checker) probe(chk *upstreamCheck, t *upstream.Target) {
	url := t.URL + chk.cfg.Path
	timeout := chk.cfg.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		c.markFail(chk, t)
		return
	}

	resp, err := c.client.Do(req)
	if err != nil || resp.StatusCode >= 500 {
		c.markFail(chk, t)
		if resp != nil {
			resp.Body.Close()
		}
		return
	}
	resp.Body.Close()

	if !t.IsHealthy() {
		logger.L().Info("upstream recovered",
			zap.String("upstream", chk.name),
			zap.String("target", t.URL))
	}
	t.MarkHealthy()
}

func (c *Checker) markFail(chk *upstreamCheck, t *upstream.Target) {
	fails := t.IncrFail()
	logger.L().Warn("upstream probe failed",
		zap.String("upstream", chk.name),
		zap.String("target", t.URL),
		zap.Int32("consecutive_fails", fails))

	threshold := int32(chk.cfg.Threshold)
	if threshold <= 0 {
		threshold = 3
	}
	if fails >= threshold {
		if t.IsHealthy() {
			logger.L().Error("upstream marked unhealthy",
				zap.String("upstream", chk.name),
				zap.String("target", t.URL))
		}
		t.MarkUnhealthy()
	}
}

// -----------------------------------------------------------------
// Gateway probes (livez / readyz / healthz)
// -----------------------------------------------------------------

type GatewayStatus struct {
	ready bool
}

func NewGatewayStatus() *GatewayStatus { return &GatewayStatus{} }
func (g *GatewayStatus) SetReady(v bool) { g.ready = v }
func (g *GatewayStatus) IsReady() bool   { return g.ready }
