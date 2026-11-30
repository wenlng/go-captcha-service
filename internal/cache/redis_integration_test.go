//go:build integration

package cache

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRedisClientIntegration(t *testing.T) {
	addr := integrationAddr(t, envRedisAddr)
	prefix := uniquePrefix(t)

	newClient := func(ttl time.Duration) Cache {
		c, err := NewRedisClient(addr, prefix, ttl, "", "", "")
		require.NoError(t, err)
		return c
	}

	c := newClient(time.Minute)
	defer c.Close()
	assertCacheContract(t, c, time.Second, newClient)
}
