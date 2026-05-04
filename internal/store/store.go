// Package store provides a generic key-value interface used by rate-limiter
// and cache middleware. Two backends are included: in-memory and Redis.
package store

import (
	"context"
	"sync"
	"time"
)

// Store is the minimal interface all backends must satisfy.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
	Close() error
}

// -----------------------------------------------------------------
// In-memory backend
// -----------------------------------------------------------------

type entry struct {
	value   []byte
	counter int64
	expiry  time.Time
}

// Memory is a thread-safe in-memory store.
type Memory struct {
	mu   sync.RWMutex
	data map[string]*entry
	done chan struct{}
}

func NewMemory() *Memory {
	m := &Memory{
		data: make(map[string]*entry),
		done: make(chan struct{}),
	}
	go m.gc()
	return m
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.data[key]
	if !ok || (!e.expiry.IsZero() && time.Now().After(e.expiry)) {
		return nil, nil
	}
	return e.value, nil
}

func (m *Memory) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp := time.Time{}
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	m.data[key] = &entry{value: value, expiry: exp}
	return nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.data, key)
	m.mu.Unlock()
	return nil
}

func (m *Memory) Incr(_ context.Context, key string, ttl time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok || (!e.expiry.IsZero() && time.Now().After(e.expiry)) {
		exp := time.Time{}
		if ttl > 0 {
			exp = time.Now().Add(ttl)
		}
		m.data[key] = &entry{counter: 1, expiry: exp}
		return 1, nil
	}
	e.counter++
	return e.counter, nil
}

func (m *Memory) Close() error {
	close(m.done)
	return nil
}

func (m *Memory) gc() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.done:
			return
		case <-t.C:
			now := time.Now()
			m.mu.Lock()
			for k, e := range m.data {
				if !e.expiry.IsZero() && now.After(e.expiry) {
					delete(m.data, k)
				}
			}
			m.mu.Unlock()
		}
	}
}
