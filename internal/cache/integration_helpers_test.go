//go:build integration

package cache

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Integration tests run against real servers started by
// docker-compose.test.yml (see `make test-integration`). Each backend is
// addressed through an environment variable; a test is skipped when its
// variable is not set.
const (
	envRedisAddr    = "TEST_REDIS_ADDR"
	envEtcdAddr     = "TEST_ETCD_ADDR"
	envMemcacheAddr = "TEST_MEMCACHE_ADDR"
)

func integrationAddr(t *testing.T, env string) string {
	t.Helper()
	addr := os.Getenv(env)
	if addr == "" {
		t.Skipf("%s is not set; run `make test-integration`", env)
	}
	return addr
}

// uniquePrefix isolates test runs that share one server.
func uniquePrefix(t *testing.T) string {
	return fmt.Sprintf("TEST_%s_%d:", t.Name(), time.Now().UnixNano())
}

// assertCacheContract exercises the behaviour every Cache backend must provide.
func assertCacheContract(t *testing.T, c Cache, ttl time.Duration, newClient func(ttl time.Duration) Cache) {
	ctx := context.Background()

	t.Run("SetAndGet", func(t *testing.T) {
		require.NoError(t, c.SetCache(ctx, "key1", "value1"))
		v, err := c.GetCache(ctx, "key1")
		require.NoError(t, err)
		assert.Equal(t, "value1", v)
	})

	t.Run("Overwrite", func(t *testing.T) {
		require.NoError(t, c.SetCache(ctx, "key2", "a"))
		require.NoError(t, c.SetCache(ctx, "key2", "b"))
		v, err := c.GetCache(ctx, "key2")
		require.NoError(t, err)
		assert.Equal(t, "b", v)
	})

	t.Run("GetNonExistent", func(t *testing.T) {
		v, err := c.GetCache(ctx, "nonexistent")
		require.NoError(t, err)
		assert.Equal(t, "", v)
	})

	t.Run("Delete", func(t *testing.T) {
		require.NoError(t, c.SetCache(ctx, "key3", "value3"))
		require.NoError(t, c.DeleteCache(ctx, "key3"))
		v, err := c.GetCache(ctx, "key3")
		require.NoError(t, err)
		assert.Equal(t, "", v)
		// Deleting a missing key is not an error.
		require.NoError(t, c.DeleteCache(ctx, "key3"))
	})

	t.Run("Expires", func(t *testing.T) {
		short := newClient(ttl)
		defer short.Close()
		require.NoError(t, short.SetCache(ctx, "key4", "value4"))

		// Still present partway through the TTL (catches premature expiry).
		time.Sleep(ttl / 2)
		v, err := short.GetCache(ctx, "key4")
		require.NoError(t, err)
		assert.Equal(t, "value4", v, "key expired before its TTL")

		assert.Eventually(t, func() bool {
			v, err := short.GetCache(ctx, "key4")
			return err == nil && v == ""
		}, ttl+10*time.Second, 200*time.Millisecond)
	})
}
