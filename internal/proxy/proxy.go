// Package proxy implements the reverse-proxy core with retry + backoff.
package proxy

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/loadbalancer"
	"github.com/yourorg/api-gateway/internal/logger"
	"github.com/yourorg/api-gateway/internal/metrics"
	"github.com/yourorg/api-gateway/internal/upstream"
	"go.uber.org/zap"
)

// Handler proxies Fiber requests to upstream targets.
type Handler struct {
	pools    map[string]*upstream.Pool
	lbs      map[string]loadbalancer.Balancer
	retryCfg map[string]config.RetryConfig
	metrics  *metrics.Metrics
	client   *http.Client
}

// New creates a proxy Handler.
func New(
	pools map[string]*upstream.Pool,
	lbs map[string]loadbalancer.Balancer,
	retryCfg map[string]config.RetryConfig,
	m *metrics.Metrics,
) *Handler {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:        200,
		MaxIdleConnsPerHost: 50,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &Handler{
		pools:    pools,
		lbs:      lbs,
		retryCfg: retryCfg,
		metrics:  m,
		client:   &http.Client{Transport: transport, Timeout: 30 * time.Second},
	}
}

// ProxyTo returns a Fiber handler for the named upstream.
func (h *Handler) ProxyTo(upstreamName string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Locals("upstream", upstreamName)

		pool, ok := h.pools[upstreamName]
		if !ok {
			return fiber.NewError(fiber.StatusBadGateway, "unknown upstream: "+upstreamName)
		}
		lb := h.lbs[upstreamName]
		retry := h.retryCfg[upstreamName]

		start := time.Now()
		defer func() {
			h.metrics.RequestDuration.WithLabelValues(
				c.Method(), c.Path(), upstreamName,
			).Observe(time.Since(start).Seconds())
		}()

		attempts := retry.Attempts
		if attempts <= 0 {
			attempts = 1
		}

		var lastErr error
		for i := 0; i < attempts; i++ {
			target, err := lb.Next(pool)
			if err != nil {
				return fiber.NewError(fiber.StatusBadGateway, err.Error())
			}

			if err = h.forward(c, target, upstreamName); err != nil {
				lastErr = err
				logger.L().Warn("upstream attempt failed",
					zap.String("upstream", upstreamName),
					zap.String("target", target.URL),
					zap.Int("attempt", i+1),
					zap.Error(err))
				h.metrics.UpstreamErrors.WithLabelValues(upstreamName, target.URL).Inc()

				delay := retry.Delay
				if i > 0 {
					delay = time.Duration(float64(delay) * float64(i) * 1.5)
				}
				if retry.MaxDelay > 0 && delay > retry.MaxDelay {
					delay = retry.MaxDelay
				}
				if delay > 0 && i < attempts-1 {
					time.Sleep(delay)
				}
				continue
			}
			return nil
		}
		return fmt.Errorf("all upstream attempts failed: %w", lastErr)
	}
}

func (h *Handler) forward(c *fiber.Ctx, target *upstream.Target, upstreamName string) error {
	url := target.URL + c.OriginalURL()

	ctx, cancel := context.WithTimeout(c.Context(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, c.Method(), url, io.NopCloser(c.Request().BodyStream()))
	if err != nil {
		return err
	}

	// Copy request headers.
	c.Request().Header.VisitAll(func(k, v []byte) {
		req.Header.Set(string(k), string(v))
	})
	req.Header.Set("X-Forwarded-For", c.IP())
	req.Header.Set("X-Forwarded-Host", c.Hostname())
	req.Header.Set("X-Forwarded-Proto", c.Protocol())

	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Copy response headers.
	for k, vs := range resp.Header {
		for _, v := range vs {
			c.Response().Header.Add(k, v)
		}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	c.Status(resp.StatusCode)
	return c.Send(body)
}
