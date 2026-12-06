package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha-service/internal/cache"
	"github.com/wenlng/go-captcha-service/internal/common"
	"github.com/wenlng/go-captcha-service/internal/config"
	"github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha"
	config2 "github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha/config"
	"go.uber.org/zap"
)

// newTestSvcCtx builds a service context backed by an in-memory cache.
func newTestSvcCtx(t *testing.T) *common.SvcContext {
	t.Helper()

	cacheMgr, err := cache.NewCacheManager(&cache.CacheMgrParams{
		Type:      cache.CacheTypeMemory,
		KeyPrefix: "TEST_CAPTCHA_DATA:",
		Ttl:       10 * time.Second,
		CleanInt:  30 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = cacheMgr.Close() })

	captcha, err := gocaptcha.Setup(&config2.DynamicCaptchaConfig{Config: config2.DefaultConfig()})
	require.NoError(t, err)

	return &common.SvcContext{
		CacheMgr:      cacheMgr,
		DynamicConfig: &config.DynamicConfig{Config: config.DefaultConfig()},
		Logger:        zap.NewNop(),
		Captcha:       captcha,
	}
}
