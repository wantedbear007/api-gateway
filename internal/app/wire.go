// Package app wires all dependencies together.
package app

import (
	"fmt"

	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/health"
	"github.com/yourorg/api-gateway/internal/jwks"
	"github.com/yourorg/api-gateway/internal/loadbalancer"
	"github.com/yourorg/api-gateway/internal/logger"
	mwauth "github.com/yourorg/api-gateway/internal/middleware/auth"
	mwcache "github.com/yourorg/api-gateway/internal/middleware/cache"
	"github.com/yourorg/api-gateway/internal/middleware/circuitbreaker"
	"github.com/yourorg/api-gateway/internal/middleware/ipblock"
	"github.com/yourorg/api-gateway/internal/middleware/ratelimit"
	"github.com/yourorg/api-gateway/internal/metrics"
	"github.com/yourorg/api-gateway/internal/proxy"
	"github.com/yourorg/api-gateway/internal/server"
	"github.com/yourorg/api-gateway/internal/store"
	"github.com/yourorg/api-gateway/internal/upstream"
	"go.uber.org/zap"
)

// Wire builds the full dependency graph and returns a ready-to-start Server.
func Wire(cfg *config.Config) (*server.Server, *health.Checker, *health.GatewayStatus, error) {
	// ---- Logger ----
	if err := logger.Init(logger.Config{
		Level:    cfg.Logging.Level,
		Format:   cfg.Logging.Format,
		Output:   cfg.Logging.Output,
		FilePath: cfg.Logging.FilePath,
	}); err != nil {
		return nil, nil, nil, fmt.Errorf("logger: %w", err)
	}

	// ---- Metrics ----
	m := metrics.New(cfg.Metrics.Namespace)

	// ---- Store (cache + rate limit) ----
	var s store.Store
	if cfg.Cache.Redis.Enabled {
		r, err := store.NewRedis(cfg.Cache.Redis.Addr, cfg.Cache.Redis.Password, cfg.Cache.Redis.DB)
		if err != nil {
			logger.L().Warn("redis unavailable, falling back to in-memory store", zap.Error(err))
			s = store.NewMemory()
		} else {
			s = r
		}
	} else {
		s = store.NewMemory()
	}

	// ---- Upstreams + Load Balancers ----
	pools := make(map[string]*upstream.Pool, len(cfg.Upstreams))
	lbs := make(map[string]loadbalancer.Balancer, len(cfg.Upstreams))
	retryCfgs := make(map[string]config.RetryConfig, len(cfg.Upstreams))

	for _, u := range cfg.Upstreams {
		targets := make([]*upstream.Target, 0, len(u.Targets))
		for _, t := range u.Targets {
			targets = append(targets, upstream.NewTarget(t.URL, t.Weight))
		}
		pools[u.Name] = upstream.NewPool(targets)
		lbs[u.Name] = loadbalancer.New(u.LoadBalancer)
		retryCfgs[u.Name] = u.Retry
	}

	// ---- Health checker ----
	checker := health.NewChecker()
	for _, u := range cfg.Upstreams {
		checker.Register(u.Name, pools[u.Name], u.HealthCheck)
	}
	gwStatus := health.NewGatewayStatus()

	// ---- Proxy ----
	px := proxy.New(pools, lbs, retryCfgs, m)

	// ---- JWKS ----
	var jwksProvider mwauth.JWKSProvider
	if cfg.Auth.Enabled && cfg.Auth.JWT.Enabled && cfg.Auth.JWT.JWKSUrl != "" {
		client, err := jwks.New(cfg.Auth.JWT.JWKSUrl, cfg.Auth.JWT.JWKSRefreshInterval)
		if err != nil {
			logger.L().Warn("JWKS init failed; JWT auth will reject all tokens", zap.Error(err))
			jwksProvider = mwauth.NewNoopJWKS()
		} else {
			jwksProvider = client
		}
	} else {
		jwksProvider = mwauth.NewNoopJWKS()
	}

	// ---- Middleware ----
	authMW := mwauth.New(cfg.Auth, jwksProvider)
	rlMW := ratelimit.New(cfg.RateLimit, s, m)
	cacheMW := mwcache.New(cfg.Cache, s, m)
	ipblocker := ipblock.New(cfg.IPBlock)
	cb := circuitbreaker.NewRegistry(cfg.CircuitBreaker, m)

	// ---- Server ----
	srv := server.New(&server.Dependencies{
		Cfg:       cfg,
		Proxy:     px,
		RateLimit: rlMW,
		Auth:      authMW,
		Cache:     cacheMW,
		IPBlock:   ipblocker,
		CB:        cb,
		Metrics:   m,
		GWStatus:  gwStatus,
	})

	return srv, checker, gwStatus, nil
}
