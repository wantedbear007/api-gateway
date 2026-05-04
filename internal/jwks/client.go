// Package jwks fetches and caches JWKS (JSON Web Key Sets) and exposes
// a method to verify RS256/ES256 JWT signatures without relying on opaque
// third-party validation helpers.
package jwks

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/yourorg/api-gateway/internal/logger"
	"go.uber.org/zap"
)

// -----------------------------------------------------------------
// JWKS wire types
// -----------------------------------------------------------------

type keySet struct {
	Keys []jsonWebKey `json:"keys"`
}

type jsonWebKey struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"` // RSA
	E   string `json:"e"` // RSA
	Crv string `json:"crv"` // EC
	X   string `json:"x"` // EC
	Y   string `json:"y"` // EC
}

// -----------------------------------------------------------------
// Client
// -----------------------------------------------------------------

// Client manages JWKS lifecycle and key lookup.
type Client struct {
	url      string
	interval time.Duration
	mu       sync.RWMutex
	keys     map[string]crypto.PublicKey
	http     *http.Client
	done     chan struct{}
}

// New returns a started Client that periodically refreshes keys.
func New(url string, refreshInterval time.Duration) (*Client, error) {
	c := &Client{
		url:      url,
		interval: refreshInterval,
		keys:     make(map[string]crypto.PublicKey),
		http:     &http.Client{Timeout: 10 * time.Second},
		done:     make(chan struct{}),
	}
	if err := c.refresh(context.Background()); err != nil {
		return nil, fmt.Errorf("initial JWKS fetch: %w", err)
	}
	go c.loop()
	return c, nil
}

// PublicKey returns the public key for a given kid.
func (c *Client) PublicKey(kid string) (crypto.PublicKey, error) {
	c.mu.RLock()
	k, ok := c.keys[kid]
	c.mu.RUnlock()
	if !ok {
		// Attempt one eager refresh before giving up.
		if err := c.refresh(context.Background()); err != nil {
			return nil, fmt.Errorf("kid %q not found and refresh failed: %w", kid, err)
		}
		c.mu.RLock()
		k, ok = c.keys[kid]
		c.mu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("kid %q not found in JWKS", kid)
		}
	}
	return k, nil
}

// Stop terminates the refresh loop.
func (c *Client) Stop() { close(c.done) }

func (c *Client) loop() {
	t := time.NewTicker(c.interval)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
			if err := c.refresh(context.Background()); err != nil {
				logger.L().Warn("JWKS refresh failed", zap.Error(err))
			}
		}
	}
}

func (c *Client) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("JWKS endpoint returned %d", resp.StatusCode)
	}

	var ks keySet
	if err := json.Unmarshal(body, &ks); err != nil {
		return fmt.Errorf("parse JWKS: %w", err)
	}

	parsed := make(map[string]crypto.PublicKey, len(ks.Keys))
	for _, k := range ks.Keys {
		pub, err := parseKey(k)
		if err != nil {
			logger.L().Warn("skip unparseable JWKS key", zap.String("kid", k.Kid), zap.Error(err))
			continue
		}
		parsed[k.Kid] = pub
	}

	c.mu.Lock()
	c.keys = parsed
	c.mu.Unlock()
	logger.L().Debug("JWKS refreshed", zap.Int("keys", len(parsed)))
	return nil
}

// -----------------------------------------------------------------
// Key parsers
// -----------------------------------------------------------------

func parseKey(k jsonWebKey) (crypto.PublicKey, error) {
	switch k.Kty {
	case "RSA":
		return parseRSA(k)
	case "EC":
		return parseEC(k)
	default:
		return nil, fmt.Errorf("unsupported key type: %s", k.Kty)
	}
}

func b64url(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}

func parseRSA(k jsonWebKey) (*rsa.PublicKey, error) {
	nb, err := b64url(k.N)
	if err != nil {
		return nil, err
	}
	eb, err := b64url(k.E)
	if err != nil {
		return nil, err
	}
	e := 0
	for _, b := range eb {
		e = e<<8 | int(b)
	}
	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nb),
		E: e,
	}, nil
}

func parseEC(k jsonWebKey) (*ecdsa.PublicKey, error) {
	var curve elliptic.Curve
	switch k.Crv {
	case "P-256":
		curve = elliptic.P256()
	case "P-384":
		curve = elliptic.P384()
	case "P-521":
		curve = elliptic.P521()
	default:
		return nil, fmt.Errorf("unsupported EC curve: %s", k.Crv)
	}
	xb, err := b64url(k.X)
	if err != nil {
		return nil, err
	}
	yb, err := b64url(k.Y)
	if err != nil {
		return nil, err
	}
	return &ecdsa.PublicKey{
		Curve: curve,
		X:     new(big.Int).SetBytes(xb),
		Y:     new(big.Int).SetBytes(yb),
	}, nil
}
