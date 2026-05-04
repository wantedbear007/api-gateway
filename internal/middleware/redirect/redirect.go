// Package redirect provides HTTP→HTTPS redirect middleware.
package redirect

import (
	"fmt"

	"github.com/gofiber/fiber/v2"
	"github.com/yourorg/api-gateway/internal/config"
)

// Middleware returns a Fiber handler that redirects plain HTTP to HTTPS.
func Middleware(cfg config.RedirectConfig) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !cfg.HTTPToHTTPS {
			return c.Next()
		}
		if c.Protocol() == "https" {
			return c.Next()
		}
		host := c.Hostname()
		target := fmt.Sprintf("https://%s:%d%s", host, cfg.HTTPSPort, c.OriginalURL())
		return c.Redirect(target, fiber.StatusMovedPermanently)
	}
}
