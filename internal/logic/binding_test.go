package logic

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha-service/internal/common"
	"github.com/wenlng/go-captcha/v2/rotate"
	"github.com/wenlng/go-captcha/v2/slide"
)

func TestCaptchaClientBinding(t *testing.T) {
	alice := common.WithClientIP(context.Background(), "198.51.100.1")
	mallory := common.WithClientIP(context.Background(), "203.0.113.66")

	solveSlide := func(t *testing.T, bind bool, issueCtx, checkCtx context.Context) bool {
		svcCtx := newTestSvcCtx(t)
		svcCtx.DynamicConfig.Config.BindCaptchaToClientIP = bind
		sl := NewSlideCaptLogic(svcCtx)

		data, err := sl.GetData(issueCtx, "slide-default")
		require.NoError(t, err)
		var block slide.Block
		entry := readCaptData(t, svcCtx, data.CaptchaKey, &block)
		if bind {
			want := common.ClientIPFromContext(issueCtx)
			if want == "" {
				want = "unknown"
			}
			assert.Equal(t, want, entry.Client)
		} else {
			assert.Empty(t, entry.Client)
		}

		ok, err := sl.CheckData(checkCtx, data.CaptchaKey, fmt.Sprintf("%d,%d", block.X, block.Y))
		require.NoError(t, err)
		return ok
	}

	t.Run("DisabledByDefault", func(t *testing.T) {
		assert.True(t, solveSlide(t, false, alice, mallory))
	})

	t.Run("SameClientPasses", func(t *testing.T) {
		assert.True(t, solveSlide(t, true, alice, alice))
	})

	t.Run("OtherClientFails", func(t *testing.T) {
		assert.False(t, solveSlide(t, true, alice, mallory))
	})

	t.Run("UnknownClientFails", func(t *testing.T) {
		assert.False(t, solveSlide(t, true, alice, context.Background()))
	})

	t.Run("UnknownClientAtIssueFailsClosed", func(t *testing.T) {
		assert.False(t, solveSlide(t, true, context.Background(), context.Background()))
		assert.False(t, solveSlide(t, true, context.Background(), common.WithClientIP(context.Background(), "unknown")))
	})

	t.Run("Rotate", func(t *testing.T) {
		svcCtx := newTestSvcCtx(t)
		svcCtx.DynamicConfig.Config.BindCaptchaToClientIP = true
		lg := NewRotateCaptLogic(svcCtx)

		data, err := lg.GetData(alice, "rotate-default")
		require.NoError(t, err)
		var block rotate.Block
		readCaptData(t, svcCtx, data.CaptchaKey, &block)

		ok, err := lg.CheckData(mallory, data.CaptchaKey, 360-block.Angle)
		require.NoError(t, err)
		assert.False(t, ok)
	})
}
