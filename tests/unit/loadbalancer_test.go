package loadbalancer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/api-gateway/internal/loadbalancer"
	"github.com/yourorg/api-gateway/internal/upstream"
)

func makePool(targets ...*upstream.Target) *upstream.Pool {
	return upstream.NewPool(targets)
}

func TestRoundRobin_DistributesEvenly(t *testing.T) {
	t1 := upstream.NewTarget("http://t1:3000", 1)
	t2 := upstream.NewTarget("http://t2:3000", 1)
	pool := makePool(t1, t2)

	lb := loadbalancer.NewRoundRobin()

	counts := map[string]int{}
	for i := 0; i < 10; i++ {
		got, err := lb.Next(pool)
		require.NoError(t, err)
		counts[got.URL]++
	}
	assert.Equal(t, 5, counts["http://t1:3000"])
	assert.Equal(t, 5, counts["http://t2:3000"])
}

func TestRoundRobin_NoHealthyTargets(t *testing.T) {
	t1 := upstream.NewTarget("http://t1:3000", 1)
	t1.MarkUnhealthy()
	pool := makePool(t1)

	lb := loadbalancer.NewRoundRobin()
	_, err := lb.Next(pool)
	assert.ErrorIs(t, err, loadbalancer.ErrNoHealthyTarget)
}

func TestWeighted_RespectsWeight(t *testing.T) {
	t1 := upstream.NewTarget("http://t1:3000", 1)
	t2 := upstream.NewTarget("http://t2:3000", 3)
	pool := makePool(t1, t2)

	lb := loadbalancer.NewWeighted()

	counts := map[string]int{}
	for i := 0; i < 400; i++ {
		got, err := lb.Next(pool)
		require.NoError(t, err)
		counts[got.URL]++
	}
	// t2 should get ~3x more traffic than t1
	ratio := float64(counts["http://t2:3000"]) / float64(counts["http://t1:3000"])
	assert.InDelta(t, 3.0, ratio, 0.5, "weighted ratio should be ~3")
}

func TestFactory_ReturnsCorrectType(t *testing.T) {
	assert.IsType(t, &loadbalancer.Weighted{}, loadbalancer.New("weighted"))
	assert.IsType(t, &loadbalancer.RoundRobin{}, loadbalancer.New("round_robin"))
	assert.IsType(t, &loadbalancer.RoundRobin{}, loadbalancer.New("unknown"))
}
