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

// unknownClient is stored when binding is enabled but the client IP cannot be
// determined. It never equals a resolved IP, so such an entry can never be
// answered (fail closed).
const unknownClient = "unknown"

// bindClient records the requesting client's IP on a new captcha entry when
// bind_captcha_to_client_ip is enabled.
func bindClient(ctx context.Context, cfg config.Config, captData *cache.CaptCacheData) {
	if !cfg.BindCaptchaToClientIP {
		return
	}
	captData.Client = common.ClientIPFromContext(ctx)
	if captData.Client == "" {
		captData.Client = unknownClient
	}
}

// clientMatches reports whether the current request comes from the client
// the captcha was issued to. Entries issued without binding always match;
// a bound entry never matches a request whose client IP is unknown.
func clientMatches(ctx context.Context, captData *cache.CaptCacheData) bool {
	if captData.Client == "" {
		return true
	}
	ip := common.ClientIPFromContext(ctx)
	return ip != "" && ip != unknownClient && captData.Client == ip
}

// isCaptType reports whether a stored captcha entry has one of the given
// types. CheckData must only evaluate an answer against an entry of its own
// type: decoding another type's data into the wrong struct yields zero values
// (X=0, Y=0, Angle=0), which a trivial answer such as "0,0" would match.
func isCaptType(captData *cache.CaptCacheData, types ...int) bool {
	for _, t := range types {
		if captData.Type == t {
			return true
		}
	}
	return false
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

// peekCaptCacheData reads the captcha entry for key without removing it.
func peekCaptCacheData(ctx context.Context, c cache.Cache, key string) (*cache.CaptCacheData, error) {
	cacheData, err := c.GetCache(ctx, key)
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

// takePendingCaptCacheData atomically takes the entry for key only if it is
// still waiting for an answer. A verified entry is left in place, so a
// check-data call on a solved captcha cannot destroy it before the backend
// redeems it. Returns nil when there is no pending entry.
func takePendingCaptCacheData(ctx context.Context, c cache.Cache, key string) (*cache.CaptCacheData, error) {
	peek, err := peekCaptCacheData(ctx, c, key)
	if err != nil || peek == nil || peek.Status != captStatusPending {
		return nil, err
	}

	captData, err := takeCaptCacheData(ctx, c, key)
	if err != nil || captData == nil {
		return nil, err
	}
	if captData.Status == captStatusVerified {
		// Solved concurrently between the peek and the take: put it back.
		if err = markCaptVerified(ctx, c, key, captData); err != nil {
			return nil, err
		}
		return nil, nil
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
// A solved captcha is redeemed (consumed) by this call, so it can be redeemed
// only once; any later call for the same key returns false. Redemption is
// first come, first served, so only the application backend should call it.
// A captcha that is not solved yet is left untouched.
func (cl *CommonLogic) CheckStatus(ctx context.Context, key string) (ret bool, err error) {
	if key == "" {
		return false, fmt.Errorf("invalid key")
	}

	c := cl.cacheMgr.GetCache()

	// Peek first: only a verified entry is worth redeeming.
	peek, err := peekCaptCacheData(ctx, c, key)
	if err != nil || peek == nil || peek.Status != captStatusVerified {
		return false, err
	}

	// Redeem atomically: of concurrent callers, only one receives the entry.
	captData, err := takeCaptCacheData(ctx, c, key)
	if err != nil || captData == nil {
		return false, err
	}

	return captData.Status == captStatusVerified, nil
}

// GetStatusInfo returns the type and verification status of a captcha.
// Data is always empty: the stored answer never leaves the service.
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

	captData.Data = struct{}{}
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
