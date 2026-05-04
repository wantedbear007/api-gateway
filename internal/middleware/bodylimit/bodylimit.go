// Package bodylimit enforces a maximum request body size.
package bodylimit

import (
	"github.com/gofiber/fiber/v2"
)

// Middleware rejects requests whose body exceeds maxBytes.
func Middleware(maxBytes int) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if maxBytes > 0 && len(c.Body()) > maxBytes {
			return fiber.NewError(fiber.StatusRequestEntityTooLarge,
				"request body exceeds limit")
		}
		return c.Next()
	}
}
