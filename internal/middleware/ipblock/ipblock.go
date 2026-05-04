// Package ipblock provides IP address blocking with exact match and CIDR support.
package ipblock

import (
	"net"
	"sync"

	"github.com/gofiber/fiber/v2"
	"github.com/yourorg/api-gateway/internal/config"
)

// Blocker holds compiled deny/allow lists.
type Blocker struct {
	mu         sync.RWMutex
	denyExact  map[string]struct{}
	denyCIDRs  []*net.IPNet
	allowExact map[string]struct{}
	enabled    bool
}

func New(cfg config.IPBlockConfig) *Blocker {
	b := &Blocker{enabled: cfg.Enabled}
	b.reload(cfg)
	return b
}

// Reload replaces the block lists (called on config hot-reload).
func (b *Blocker) Reload(cfg config.IPBlockConfig) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reload(cfg)
}

func (b *Blocker) reload(cfg config.IPBlockConfig) {
	b.denyExact = make(map[string]struct{}, len(cfg.DenyList))
	for _, ip := range cfg.DenyList {
		b.denyExact[ip] = struct{}{}
	}

	b.denyCIDRs = nil
	for _, cidr := range cfg.DenyCIDRs {
		_, ipNet, err := net.ParseCIDR(cidr)
		if err == nil {
			b.denyCIDRs = append(b.denyCIDRs, ipNet)
		}
	}

	b.allowExact = make(map[string]struct{}, len(cfg.AllowList))
	for _, ip := range cfg.AllowList {
		b.allowExact[ip] = struct{}{}
	}
}

// Middleware returns the Fiber handler.
func (b *Blocker) Middleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !b.enabled {
			return c.Next()
		}
		ip := c.IP()
		if b.isDenied(ip) {
			return fiber.ErrForbidden
		}
		return c.Next()
	}
}

func (b *Blocker) isDenied(ipStr string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()

	// If explicitly allowed, pass through.
	if _, ok := b.allowExact[ipStr]; ok {
		return false
	}

	if _, ok := b.denyExact[ipStr]; ok {
		return true
	}

	parsed := net.ParseIP(ipStr)
	if parsed == nil {
		return false
	}
	for _, cidr := range b.denyCIDRs {
		if cidr.Contains(parsed) {
			return true
		}
	}
	return false
}
