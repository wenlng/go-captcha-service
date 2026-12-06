package helper

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateCaptchaKey(t *testing.T) {
	seen := make(map[string]struct{})
	for i := 0; i < 10000; i++ {
		key, err := GenerateCaptchaKey()
		require.NoError(t, err)

		uid, err := uuid.Parse(key)
		require.NoError(t, err)
		assert.Equal(t, uuid.Version(4), uid.Version())

		_, dup := seen[key]
		require.False(t, dup, "duplicate captcha key %s", key)
		seen[key] = struct{}{}
	}
}
