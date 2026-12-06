//go:build integration

package cache

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMemcacheClientIntegration(t *testing.T) {
	addr := integrationAddr(t, envMemcacheAddr)
	prefix := uniquePrefix(t)

	newClient := func(ttl time.Duration) Cache {
		c, err := NewMemcacheClient(addr, prefix, ttl, "", "")
		require.NoError(t, err)
		return c
	}

	c := newClient(time.Minute)
	defer c.Close()
	// Memcached expiry has one-second granularity.
	assertCacheContract(t, c, 2*time.Second, newClient)
}
