// Package upstream manages upstream targets and their health state.
package upstream

import (
	"sync"
	"sync/atomic"
)

// Target represents a single upstream host.
type Target struct {
	URL     string
	Weight  int
	healthy atomic.Bool
	// failCount is used by the health checker.
	failCount atomic.Int32
}

func NewTarget(url string, weight int) *Target {
	t := &Target{URL: url, Weight: weight}
	t.healthy.Store(true)
	return t
}

func (t *Target) IsHealthy() bool   { return t.healthy.Load() }
func (t *Target) MarkHealthy()      { t.healthy.Store(true); t.failCount.Store(0) }
func (t *Target) MarkUnhealthy()    { t.healthy.Store(false) }
func (t *Target) IncrFail() int32   { return t.failCount.Add(1) }
func (t *Target) ResetFail()        { t.failCount.Store(0) }

// -----------------------------------------------------------------
// Pool – ordered set of targets for one upstream service
// -----------------------------------------------------------------

type Pool struct {
	mu      sync.RWMutex
	targets []*Target
}

func NewPool(targets []*Target) *Pool {
	return &Pool{targets: targets}
}

func (p *Pool) All() []*Target {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]*Target, len(p.targets))
	copy(out, p.targets)
	return out
}

func (p *Pool) Healthy() []*Target {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []*Target
	for _, t := range p.targets {
		if t.IsHealthy() {
			out = append(out, t)
		}
	}
	return out
}
