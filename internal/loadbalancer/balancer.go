// Package loadbalancer provides pluggable LB strategies.
package loadbalancer

import (
	"errors"
	"sync/atomic"

	"github.com/yourorg/api-gateway/internal/upstream"
)

// ErrNoHealthyTarget is returned when all targets are down.
var ErrNoHealthyTarget = errors.New("no healthy upstream targets")

// Balancer picks the next target from a pool.
type Balancer interface {
	Next(pool *upstream.Pool) (*upstream.Target, error)
}

// -----------------------------------------------------------------
// Round-robin
// -----------------------------------------------------------------

type RoundRobin struct {
	counter atomic.Uint64
}

func NewRoundRobin() *RoundRobin { return &RoundRobin{} }

func (r *RoundRobin) Next(pool *upstream.Pool) (*upstream.Target, error) {
	healthy := pool.Healthy()
	if len(healthy) == 0 {
		return nil, ErrNoHealthyTarget
	}
	idx := r.counter.Add(1) - 1
	return healthy[idx%uint64(len(healthy))], nil
}

// -----------------------------------------------------------------
// Weighted
// -----------------------------------------------------------------

type Weighted struct {
	counter atomic.Uint64
}

func NewWeighted() *Weighted { return &Weighted{} }

func (w *Weighted) Next(pool *upstream.Pool) (*upstream.Target, error) {
	healthy := pool.Healthy()
	if len(healthy) == 0 {
		return nil, ErrNoHealthyTarget
	}

	// Build an expanded slice: target repeated `weight` times.
	var expanded []*upstream.Target
	for _, t := range healthy {
		wt := t.Weight
		if wt <= 0 {
			wt = 1
		}
		for i := 0; i < wt; i++ {
			expanded = append(expanded, t)
		}
	}

	idx := w.counter.Add(1) - 1
	return expanded[idx%uint64(len(expanded))], nil
}

// -----------------------------------------------------------------
// Factory
// -----------------------------------------------------------------

func New(strategy string) Balancer {
	switch strategy {
	case "weighted":
		return NewWeighted()
	default:
		return NewRoundRobin()
	}
}
