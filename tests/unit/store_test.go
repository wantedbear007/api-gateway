package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/api-gateway/internal/store"
)

func TestMemory_SetAndGet(t *testing.T) {
	s := store.NewMemory()
	defer s.Close()

	ctx := context.Background()
	require.NoError(t, s.Set(ctx, "hello", []byte("world"), time.Minute))

	val, err := s.Get(ctx, "hello")
	require.NoError(t, err)
	assert.Equal(t, []byte("world"), val)
}

func TestMemory_MissingKey(t *testing.T) {
	s := store.NewMemory()
	defer s.Close()

	val, err := s.Get(context.Background(), "noexist")
	require.NoError(t, err)
	assert.Nil(t, val)
}

func TestMemory_TTLExpiry(t *testing.T) {
	s := store.NewMemory()
	defer s.Close()

	ctx := context.Background()
	require.NoError(t, s.Set(ctx, "short", []byte("v"), 50*time.Millisecond))
	time.Sleep(100 * time.Millisecond)

	val, err := s.Get(ctx, "short")
	require.NoError(t, err)
	assert.Nil(t, val, "key should have expired")
}

func TestMemory_Incr(t *testing.T) {
	s := store.NewMemory()
	defer s.Close()

	ctx := context.Background()
	n1, err := s.Incr(ctx, "counter", time.Minute)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n1)

	n2, err := s.Incr(ctx, "counter", time.Minute)
	require.NoError(t, err)
	assert.Equal(t, int64(2), n2)
}

func TestMemory_Delete(t *testing.T) {
	s := store.NewMemory()
	defer s.Close()

	ctx := context.Background()
	require.NoError(t, s.Set(ctx, "del", []byte("v"), time.Minute))
	require.NoError(t, s.Delete(ctx, "del"))

	val, err := s.Get(ctx, "del")
	require.NoError(t, err)
	assert.Nil(t, val)
}
