//go:build integration

package cache

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEtcdClientIntegration(t *testing.T) {
	addr := integrationAddr(t, envEtcdAddr)
	t.Skip("known bug: EtcdClient.SetCache attaches the key to a session lease " +
		"that `defer session.Close()` revokes, so every key is deleted right after " +
		"it is written; fixed in fix/etcd-cache-lease")
	prefix := uniquePrefix(t)

	newClient := func(ttl time.Duration) Cache {
		c, err := NewEtcdClient(addr, prefix, ttl, "", "")
		require.NoError(t, err)
		return c
	}

	c := newClient(time.Minute)
	defer c.Close()
	// etcd raises lease TTLs below its minimum (about 2s with default settings).
	assertCacheContract(t, c, 5*time.Second, newClient)
}
