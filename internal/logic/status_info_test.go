package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha/v2/slide"
)

func TestGetStatusInfoDoesNotExposeAnswer(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	sl := NewSlideCaptLogic(svcCtx)
	cl := NewCommonLogic(svcCtx)
	ctx := context.Background()

	data, err := sl.GetData(ctx, "slide-default")
	require.NoError(t, err)

	assertNoAnswer := func(t *testing.T, wantStatus int) {
		info, err := cl.GetStatusInfo(ctx, data.CaptchaKey)
		require.NoError(t, err)
		raw, err := json.Marshal(info)
		require.NoError(t, err)
		assert.JSONEq(t, fmt.Sprintf(`{"data":{},"type":%d,"status":%d}`, info.Type, wantStatus), string(raw))
	}

	t.Run("Pending", func(t *testing.T) { assertNoAnswer(t, 0) })

	// The answer must still be in the cache, and check-data must still work.
	var block slide.Block
	readCaptData(t, svcCtx, data.CaptchaKey, &block)
	require.True(t, block.X != 0 || block.Y != 0, "stored answer is missing")

	ok, err := sl.CheckData(ctx, data.CaptchaKey, fmt.Sprintf("%d,%d", block.X, block.Y))
	require.NoError(t, err)
	require.True(t, ok)

	t.Run("Verified", func(t *testing.T) { assertNoAnswer(t, 1) })
}
