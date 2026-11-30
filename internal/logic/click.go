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
	"strconv"
	"strings"

	"github.com/wenlng/go-captcha-service/internal/adapt"
	"github.com/wenlng/go-captcha-service/internal/cache"
	"github.com/wenlng/go-captcha-service/internal/common"
	"github.com/wenlng/go-captcha-service/internal/config"
	"github.com/wenlng/go-captcha-service/internal/consts"
	"github.com/wenlng/go-captcha-service/internal/helper"
	"github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha"
	"github.com/wenlng/go-captcha/v2/click"
	"go.uber.org/zap"
)

// ClickCaptLogic .
type ClickCaptLogic struct {
	svcCtx *common.SvcContext

	cacheMgr   *cache.CacheManager
	dynamicCfg *config.DynamicConfig
	logger     *zap.Logger
	captcha    *gocaptcha.GoCaptcha
}

// NewClickCaptLogic .
func NewClickCaptLogic(svcCtx *common.SvcContext) *ClickCaptLogic {
	return &ClickCaptLogic{
		svcCtx:     svcCtx,
		cacheMgr:   svcCtx.CacheMgr,
		dynamicCfg: svcCtx.DynamicConfig,
		logger:     svcCtx.Logger,
		captcha:    svcCtx.Captcha,
	}
}

// GetData .
func (cl *ClickCaptLogic) GetData(ctx context.Context, id string) (res *adapt.CaptData, err error) {
	res = &adapt.CaptData{}

	if id == "" {
		return nil, fmt.Errorf("missing id parameter")
	}

	var capt *gocaptcha.ClickCaptInstance
	ttype := cl.svcCtx.Captcha.GetCaptTypeWithKey(id)
	switch ttype {
	case consts.GoCaptchaTypeClick:
		capt = cl.svcCtx.Captcha.GetClickInstanceWithKey(id)
		break
	case consts.GoCaptchaTypeClickShape:
		capt = cl.svcCtx.Captcha.GetClickShapeInstanceWithKey(id)
		break
	}
	if capt == nil || capt.Instance == nil {
		return nil, fmt.Errorf("missing captcha type")
	}

	captData, err := capt.Instance.Generate()
	if err != nil {
		return nil, fmt.Errorf("generate captcha data failed: %v", err)
	}

	data := captData.GetData()
	if data == nil {
		return nil, fmt.Errorf("generate captcha data failed: %v", err)
	}

	res.MasterImageBase64, err = captData.GetMasterImage().ToBase64()
	if err != nil {
		return nil, fmt.Errorf("failed to convert base64 encoding: %v", err)
	}

	res.ThumbImageBase64, err = captData.GetThumbImage().ToBase64()
	if err != nil {
		return nil, fmt.Errorf("failed to convert base64 encoding: %v", err)
	}

	cacheData := &cache.CaptCacheData{
		Data:   data,
		Type:   ttype,
		Status: 0,
	}
	bindClient(ctx, cl.dynamicCfg.Get(), cacheData)
	cacheDataByte, err := json.Marshal(cacheData)
	if err != nil {
		return nil, fmt.Errorf("failed to json marshal: %v", err)
	}

	key, err := helper.GenerateCaptchaKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate id: %v", err)
	}

	err = cl.cacheMgr.GetCache().SetCache(ctx, key, string(cacheDataByte))
	if err != nil {
		return res, fmt.Errorf("failed to write cache:: %v", err)
	}

	opts := capt.Instance.GetOptions()
	res.MasterWidth = int32(opts.GetImageSize().Width)
	res.MasterHeight = int32(opts.GetImageSize().Height)
	res.ThumbWidth = int32(opts.GetThumbImageSize().Width)
	res.ThumbHeight = int32(opts.GetThumbImageSize().Height)
	res.CaptchaKey = key
	return res, nil
}

// CheckData verifies the answer for a click captcha. The captcha entry is
// consumed by the first check: whether the answer is right or wrong, later
// checks for the same key return false.
func (cl *ClickCaptLogic) CheckData(ctx context.Context, key string, dots string) (bool, error) {
	if key == "" {
		return false, fmt.Errorf("invalid key")
	}

	c := cl.cacheMgr.GetCache()
	cacheCaptData, err := takePendingCaptCacheData(ctx, c, key)
	if err != nil || cacheCaptData == nil {
		return false, err
	}

	if cacheCaptData.Status != captStatusPending {
		return false, nil
	}

	// Reject entries issued for a different captcha type (the id in the
	// request is chosen by the client).
	if !isCaptType(cacheCaptData, consts.GoCaptchaTypeClick, consts.GoCaptchaTypeClickShape) {
		return false, nil
	}

	var dct map[int]*click.Dot
	captDataStr, err := json.Marshal(cacheCaptData.Data)
	if err != nil {
		return false, fmt.Errorf("failed to json marshal: %v", err)
	}
	err = json.Unmarshal(captDataStr, &dct)
	if err != nil {
		return false, fmt.Errorf("failed to json unmarshal: %v", err)
	}

	src := strings.Split(dots, ",")
	ret := false
	if (len(dct)*2) == len(src) && clientMatches(ctx, cacheCaptData) {
		for i := 0; i < len(dct); i++ {
			dot := dct[i]
			j := i * 2
			k := i*2 + 1
			sx, _ := strconv.Atoi(src[j])
			sy, _ := strconv.Atoi(src[k])
			ret = click.Validate(sx, sy, dot.X, dot.Y, dot.Width, dot.Height, 0)
			if !ret {
				break
			}
		}
	}

	if !ret {
		return false, nil
	}

	// Fail closed: the entry is already consumed, so if it cannot be stored
	// as verified the answer is rejected and the user needs a new captcha.
	if err = markCaptVerified(ctx, c, key, cacheCaptData); err != nil {
		return false, err
	}

	return ret, nil
}
