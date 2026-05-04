// Package server wires the Fiber app with all middleware and routes.
package server

import (
	"context"
	"fmt"
	"strings"

	"github.com/gofiber/adaptor/v2"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	fiberlogger "github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/requestid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/health"
	mwauth "github.com/yourorg/api-gateway/internal/middleware/auth"
	"github.com/yourorg/api-gateway/internal/middleware/bodylimit"
	mwcache "github.com/yourorg/api-gateway/internal/middleware/cache"
	"github.com/yourorg/api-gateway/internal/middleware/circuitbreaker"
	"github.com/yourorg/api-gateway/internal/middleware/ipblock"
	"github.com/yourorg/api-gateway/internal/middleware/ratelimit"
	"github.com/yourorg/api-gateway/internal/middleware/redirect"
	"github.com/yourorg/api-gateway/internal/metrics"
	"github.com/yourorg/api-gateway/internal/proxy"
)

// Server wraps the Fiber app and owns shutdown.
type Server struct {
	app    *fiber.App
	cfg    *config.Config
}

// Dependencies groups all wired dependencies.
type Dependencies struct {
	Cfg        *config.Config
	Proxy      *proxy.Handler
	RateLimit  *ratelimit.Limiter
	Auth       *mwauth.Middleware
	Cache      *mwcache.Middleware
	IPBlock    *ipblock.Blocker
	CB         *circuitbreaker.Registry
	Metrics    *metrics.Metrics
	GWStatus   *health.GatewayStatus
}

func New(deps *Dependencies) *Server {
	cfg := deps.Cfg

	app := fiber.New(fiber.Config{
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
		ErrorHandler: errorHandler,
		// Body limit is enforced by our middleware (more granular).
		BodyLimit: cfg.Server.MaxBodySize,
	})

	// ---- Global middleware (order matters!) ----
	app.Use(recover.New())
	app.Use(requestid.New())
	app.Use(fiberlogger.New(fiberlogger.Config{
		Format: "[${time}] ${status} - ${latency} ${method} ${path} reqid=${locals:requestid}\n",
	}))
	app.Use(compress.New())

	// HTTP→HTTPS redirect (runs before everything else).
	app.Use(redirect.Middleware(cfg.Redirect))

	// IP blocking.
	app.Use(deps.IPBlock.Middleware())

	// Body size limit.
	app.Use(bodylimit.Middleware(cfg.Server.MaxBodySize))

	// Prometheus metrics tracking.
	app.Use(metricsMiddleware(deps.Metrics))

	// Rate limiting.
	app.Use(deps.RateLimit.Middleware())

	// Circuit breaker (checks Locals["upstream"]).
	app.Use(deps.CB.Middleware())

	// Authentication (checks Locals["auth_required"]).
	app.Use(deps.Auth.Handler())

	// Response cache (checks Locals["cache_enabled"]).
	app.Use(deps.Cache.Handler())

	// ---- Health probes ----
	h := cfg.Health
	app.Get(h.PathLive, livezHandler())
	app.Get(h.PathReady, readyzHandler(deps.GWStatus))
	app.Get(h.PathHealth, healthzHandler())

	// ---- Metrics endpoint ----
	if cfg.Metrics.Enabled {
		app.Get(cfg.Metrics.Path, adaptor.HTTPHandler(promhttp.Handler()))
	}

	// ---- Dynamic upstream routes ----
	registerRoutes(app, cfg, deps.Proxy)

	return &Server{app: app, cfg: cfg}
}

// Start listens on the configured address.
func (s *Server) Start() error {
	addr := fmt.Sprintf("%s:%d", s.cfg.Server.Host, s.cfg.Server.Port)
	if s.cfg.Server.TLS.Enabled {
		return s.app.ListenTLS(addr, s.cfg.Server.TLS.CertFile, s.cfg.Server.TLS.KeyFile)
	}
	return s.app.Listen(addr)
}

// Shutdown gracefully stops the Fiber app.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.app.ShutdownWithContext(ctx)
}

// -----------------------------------------------------------------
// Route registration
// -----------------------------------------------------------------

func registerRoutes(app *fiber.App, cfg *config.Config, px *proxy.Handler) {
	for _, route := range cfg.Routes {
		route := route // capture
		methods := route.Methods
		if len(methods) == 0 {
			methods = []string{"GET", "POST", "PUT", "DELETE", "PATCH"}
		}

		handler := func(c *fiber.Ctx) error {
			// Inject route locals for downstream middleware.
			c.Locals("auth_required", route.AuthRequired)
			c.Locals("cache_enabled", route.CacheEnabled)
			if route.CacheTTL > 0 {
				c.Locals("cache_ttl", route.CacheTTL)
			}
			return px.ProxyTo(route.Upstream)(c)
		}

		for _, method := range methods {
			app.Add(strings.ToUpper(method), route.Path, handler)
		}
	}
}

// -----------------------------------------------------------------
// Health handlers
// -----------------------------------------------------------------

func livezHandler() fiber.Handler {
	return func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok"})
	}
}

func readyzHandler(gw *health.GatewayStatus) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !gw.IsReady() {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "not ready"})
		}
		return c.JSON(fiber.Map{"status": "ready"})
	}
}

func healthzHandler() fiber.Handler {
	return func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "healthy"})
	}
}

// -----------------------------------------------------------------
// Helpers
// -----------------------------------------------------------------

func metricsMiddleware(m *metrics.Metrics) fiber.Handler {
	return func(c *fiber.Ctx) error {
		m.ActiveRequests.Inc()
		defer m.ActiveRequests.Dec()

		err := c.Next()
		status := fmt.Sprintf("%d", c.Response().StatusCode())
		m.RequestsTotal.WithLabelValues(c.Method(), c.Path(), status).Inc()
		return err
	}
}

func errorHandler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	msg := "internal server error"
	if e, ok := err.(*fiber.Error); ok {
		code = e.Code
		msg = e.Message
	}
	return c.Status(code).JSON(fiber.Map{
		"error":      msg,
		"request_id": c.Locals("requestid"),
	})
}
