// Package errors provides domain-level sentinel errors and wrapping helpers.
package errors

import (
	"errors"
	"fmt"
)

// Sentinel errors.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrBadGateway   = errors.New("bad gateway")
	ErrTimeout      = errors.New("upstream timeout")
	ErrRateLimit    = errors.New("rate limit exceeded")
)

// Wrap wraps an error with a message.
func Wrap(err error, msg string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", msg, err)
}

// Is is a convenience re-export.
var Is = errors.Is
var As = errors.As
