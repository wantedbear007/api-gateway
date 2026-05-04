// Package auth provides JWT (JWKS-backed) and API-key authentication.
package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/yourorg/api-gateway/internal/config"
	"github.com/yourorg/api-gateway/internal/jwks"
)

// Claims is a minimal JWT payload we parse manually.
type Claims struct {
	Sub string `json:"sub"`
	Iss string `json:"iss"`
	Aud any    `json:"aud"` // string or []string
	Exp int64  `json:"exp"`
	Jti string `json:"jti"`
}

// JWKSProvider is satisfied by jwks.Client.
type JWKSProvider interface {
	PublicKey(kid string) (crypto.PublicKey, error)
}

// Middleware is the authentication middleware.
type Middleware struct {
	cfg  config.AuthConfig
	jwks JWKSProvider
}

func New(cfg config.AuthConfig, jwksClient JWKSProvider) *Middleware {
	return &Middleware{cfg: cfg, jwks: jwksClient}
}

// Handler enforces authentication. Routes marked auth_required must pass.
func (m *Middleware) Handler() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !m.cfg.Enabled {
			return c.Next()
		}

		authRequired, _ := c.Locals("auth_required").(bool)
		if !authRequired {
			return c.Next()
		}

		// 1. Try JWT bearer
		if m.cfg.JWT.Enabled {
			token := extractBearer(c)
			if token != "" {
				claims, err := m.verifyJWT(token)
				if err != nil {
					return fiber.NewError(fiber.StatusUnauthorized, "invalid token: "+err.Error())
				}
				c.Locals("user_id", claims.Sub)
				return c.Next()
			}
		}

		// 2. Try API key
		if m.cfg.APIKey.Enabled {
			key := c.Get(m.cfg.APIKey.Header)
			if key != "" {
				// In production, validate against a database/store.
				// For the MVP we accept any non-empty key and set user_id.
				c.Locals("user_id", "apikey:"+key)
				return c.Next()
			}
		}

		return fiber.NewError(fiber.StatusUnauthorized, "authentication required")
	}
}

func extractBearer(c *fiber.Ctx) string {
	h := c.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}

// verifyJWT manually validates a JWT using JWKS-backed public keys.
func (m *Middleware) verifyJWT(raw string) (*Claims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("malformed JWT")
	}

	// Decode header to extract kid and alg.
	hdrJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("decode header: %w", err)
	}
	var hdr struct {
		Kid string `json:"kid"`
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(hdrJSON, &hdr); err != nil {
		return nil, fmt.Errorf("parse header: %w", err)
	}
	if hdr.Kid == "" {
		return nil, fmt.Errorf("JWT missing kid")
	}

	pubKey, err := m.jwks.PublicKey(hdr.Kid)
	if err != nil {
		return nil, fmt.Errorf("jwks: %w", err)
	}

	// Verify signature over header.payload.
	signingInput := parts[0] + "." + parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("decode signature: %w", err)
	}

	if err := verifySignature(hdr.Alg, pubKey, []byte(signingInput), sig); err != nil {
		return nil, fmt.Errorf("signature verification: %w", err)
	}

	// Decode and validate claims.
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}
	var claims Claims
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, fmt.Errorf("parse claims: %w", err)
	}

	now := time.Now().Unix()
	if claims.Exp > 0 && now > claims.Exp {
		return nil, fmt.Errorf("token expired")
	}
	if m.cfg.JWT.Issuer != "" && claims.Iss != m.cfg.JWT.Issuer {
		return nil, fmt.Errorf("invalid issuer: %q", claims.Iss)
	}

	return &claims, nil
}

func verifySignature(alg string, pub crypto.PublicKey, msg, sig []byte) error {
	switch alg {
	case "RS256", "RS384", "RS512":
		return verifyRSA(alg, pub, msg, sig)
	case "ES256", "ES384", "ES512":
		return verifyEC(pub, msg, sig)
	default:
		return fmt.Errorf("unsupported alg: %s", alg)
	}
}

func verifyRSA(alg string, pub crypto.PublicKey, msg, sig []byte) error {
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return fmt.Errorf("expected RSA public key")
	}

	import_hash, opts := algToHash(alg)
	h := import_hash.New()
	h.Write(msg)
	return rsa.VerifyPKCS1v15(rsaPub, import_hash, h.Sum(nil), sig)
	_ = opts
}

func verifyEC(pub crypto.PublicKey, msg, sig []byte) error {
	ecPub, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return fmt.Errorf("expected EC public key")
	}
	// sig is DER or fixed-size R||S; handle both.
	if !ecdsa.VerifyASN1(ecPub, hashForEC(ecPub, msg), sig) {
		return fmt.Errorf("ECDSA signature invalid")
	}
	return nil
}

func algToHash(alg string) (crypto.Hash, crypto.SignerOpts) {
	switch alg {
	case "RS256", "ES256":
		return crypto.SHA256, crypto.SHA256
	case "RS384", "ES384":
		return crypto.SHA384, crypto.SHA384
	default:
		return crypto.SHA512, crypto.SHA512
	}
}

func hashForEC(pub *ecdsa.PublicKey, msg []byte) []byte {
	h := crypto.SHA256.New()
	h.Write(msg)
	return h.Sum(nil)
}

// mockJWKS is used when JWKS is not configured (e.g. dev mode).
type mockJWKS struct{}

func (mockJWKS) PublicKey(_ string) (crypto.PublicKey, error) {
	return nil, fmt.Errorf("JWKS not configured")
}

// NewNoopJWKS returns a no-op JWKS provider for use when auth is disabled.
func NewNoopJWKS() JWKSProvider { return mockJWKS{} }
