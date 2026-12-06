package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// assertGetDelOnce checks that GetDelCache returns a value once and then
// behaves as if the key does not exist, including under concurrency.
func assertGetDelOnce(t *testing.T, c Cache) {
	ctx := context.Background()

	t.Run("ReturnsAndRemoves", func(t *testing.T) {
		require.NoError(t, c.SetCache(ctx, "k1", "v1"))

		v, err := c.GetDelCache(ctx, "k1")
		require.NoError(t, err)
		assert.Equal(t, "v1", v)

		v, err = c.GetDelCache(ctx, "k1")
		require.NoError(t, err)
		assert.Equal(t, "", v)

		v, err = c.GetCache(ctx, "k1")
		require.NoError(t, err)
		assert.Equal(t, "", v)
	})

	t.Run("Missing", func(t *testing.T) {
		v, err := c.GetDelCache(ctx, "missing")
		require.NoError(t, err)
		assert.Equal(t, "", v)
	})

	t.Run("ConcurrentSingleWinner", func(t *testing.T) {
		require.NoError(t, c.SetCache(ctx, "k2", "v2"))

		var wins int32
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := c.GetDelCache(ctx, "k2")
				assert.NoError(t, err)
				if v == "v2" {
					atomic.AddInt32(&wins, 1)
				}
			}()
		}
		wg.Wait()
		assert.Equal(t, int32(1), wins)
	})
}

func TestMemoryCacheGetDel(t *testing.T) {
	c := NewMemoryCache("TEST_KEY:", time.Minute, time.Minute)
	defer c.Close()
	assertGetDelOnce(t, c)

	t.Run("Expired", func(t *testing.T) {
		short := NewMemoryCache("TEST_KEY:", time.Millisecond, time.Minute)
		defer short.Close()
		require.NoError(t, short.SetCache(context.Background(), "k", "v"))
		time.Sleep(5 * time.Millisecond)
		v, err := short.GetDelCache(context.Background(), "k")
		require.NoError(t, err)
		assert.Equal(t, "", v)
	})
}

func TestRedisClientGetDel(t *testing.T) {
	mr, err := miniredis.Run()
	require.NoError(t, err)
	defer mr.Close()

	c, err := NewRedisClient(mr.Addr(), "TEST_KEY:", time.Minute, "", "", "")
	require.NoError(t, err)
	defer c.Close()
	assertGetDelOnce(t, c)
}
