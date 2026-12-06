package cache

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestMemcacheClientClose needs no server: the client connects lazily, so
// closing an unused client must not dial and must be idempotent.
func TestMemcacheClientClose(t *testing.T) {
	client, err := NewMemcacheClient("127.0.0.1:1", "TEST_KEY:", time.Minute, "", "")
	assert.NoError(t, err)

	assert.NoError(t, client.Close())
	assert.NoError(t, client.Close())

	// Requests after Close fail instead of reconnecting.
	_, err = client.GetCache(context.Background(), "key")
	assert.Error(t, err)
}
