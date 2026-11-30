/**
 * @Author Awen
 * @Date 2025/04/04
 * @Email wengaolng@gmail.com
 **/

package logic

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/wenlng/go-captcha-service/internal/cache"
	"github.com/wenlng/go-captcha-service/internal/common"
	"github.com/wenlng/go-captcha-service/internal/config"
	"github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha"
	"go.uber.org/zap"
)

// CommonLogic .
type CommonLogic struct {
	svcCtx *common.SvcContext

	cacheMgr   *cache.CacheManager
	dynamicCfg *config.DynamicConfig
	logger     *zap.Logger
	captcha    *gocaptcha.GoCaptcha
}

// NewCommonLogic .
func NewCommonLogic(svcCtx *common.SvcContext) *CommonLogic {
	return &CommonLogic{
		svcCtx:     svcCtx,
		cacheMgr:   svcCtx.CacheMgr,
		dynamicCfg: svcCtx.DynamicConfig,
		logger:     svcCtx.Logger,
		captcha:    svcCtx.Captcha,
	}
}

// Captcha entry states stored in cache.CaptCacheData.Status.
const (
	captStatusPending  = 0
	captStatusVerified = 1
)

// takeCaptCacheData atomically removes the captcha entry for key from the cache
// and returns it. It returns nil when the entry does not exist, has expired, or
// was already taken by a concurrent caller. Because the read and the delete
// happen in one step, every captcha entry can be consumed at most once.
func takeCaptCacheData(ctx context.Context, c cache.Cache, key string) (*cache.CaptCacheData, error) {
	cacheData, err := c.GetDelCache(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("failed to get cache: %v", err)
	}
	if cacheData == "" {
		return nil, nil
	}

	var captData *cache.CaptCacheData
	if err = json.Unmarshal([]byte(cacheData), &captData); err != nil {
		return nil, fmt.Errorf("failed to json unmarshal: %v", err)
	}
	return captData, nil
}

// markCaptVerified stores the entry back with the verified status so that the
// application backend can confirm it exactly once through CheckStatus.
func markCaptVerified(ctx context.Context, c cache.Cache, key string, captData *cache.CaptCacheData) error {
	captData.Status = captStatusVerified
	cacheDataByte, err := json.Marshal(captData)
	if err != nil {
		return fmt.Errorf("failed to json marshal: %v", err)
	}
	if err = c.SetCache(ctx, key, string(cacheDataByte)); err != nil {
		return fmt.Errorf("failed to update cache: %v", err)
	}
	return nil
}

// CheckStatus reports whether the captcha identified by key has been solved.
// The entry is consumed by this call, so a solved captcha can be redeemed only
// once; any later call for the same key returns false.
func (cl *CommonLogic) CheckStatus(ctx context.Context, key string) (ret bool, err error) {
	if key == "" {
		return false, fmt.Errorf("invalid key")
	}

	captData, err := takeCaptCacheData(ctx, cl.cacheMgr.GetCache(), key)
	if err != nil || captData == nil {
		return false, err
	}

	return captData.Status == captStatusVerified, nil
}

// GetStatusInfo .
func (cl *CommonLogic) GetStatusInfo(ctx context.Context, key string) (data *cache.CaptCacheData, err error) {
	if key == "" {
		return nil, fmt.Errorf("invalid key")
	}

	captData := &cache.CaptCacheData{}

	cacheData, err := cl.cacheMgr.GetCache().GetCache(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("failed to get cache: %v", err)
	}

	if cacheData == "" {
		captData.Data = struct{}{}
		return captData, nil
	}

	err = json.Unmarshal([]byte(cacheData), &captData)
	if err != nil {
		return nil, fmt.Errorf("failed to json unmarshal: %v", err)
	}

	return captData, nil
}

// DelStatusInfo .
func (cl *CommonLogic) DelStatusInfo(ctx context.Context, key string) (ret bool, err error) {
	if key == "" {
		return false, fmt.Errorf("invalid key")
	}

	err = cl.cacheMgr.GetCache().DeleteCache(ctx, key)
	if err != nil {
		return false, fmt.Errorf("failed to delete cache: %v", err)
	}

	return true, nil
}
