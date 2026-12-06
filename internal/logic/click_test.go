package logic

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha/v2/click"
)

const testClickID = "click-default-ch"

func TestClickCaptLogic(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	logic := NewClickCaptLogic(svcCtx)
	ctx := context.Background()

	t.Run("GetData", func(t *testing.T) {
		data, err := logic.GetData(ctx, testClickID)
		require.NoError(t, err)
		assert.NotEmpty(t, data.CaptchaKey)
		assert.NotEmpty(t, data.MasterImageBase64)
	})

	t.Run("GetData_UnknownID", func(t *testing.T) {
		_, err := logic.GetData(ctx, "unknown-id")
		assert.Error(t, err)
	})

	t.Run("CheckData", func(t *testing.T) {
		data, err := logic.GetData(ctx, testClickID)
		require.NoError(t, err)

		var dct map[int]*click.Dot
		readCaptData(t, svcCtx, data.CaptchaKey, &dct)

		var dots []string
		for i := 0; i < len(dct); i++ {
			dots = append(dots, strconv.Itoa(dct[i].X), strconv.Itoa(dct[i].Y))
		}

		ok, err := logic.CheckData(ctx, data.CaptchaKey, strings.Join(dots, ","))
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("CheckData_Wrong", func(t *testing.T) {
		data, err := logic.GetData(ctx, testClickID)
		require.NoError(t, err)

		ok, err := logic.CheckData(ctx, data.CaptchaKey, "111,222")
		require.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestCaptchaKeysAreUnique(t *testing.T) {
	logic := NewClickCaptLogic(newTestSvcCtx(t))
	seen := make(map[string]struct{})
	for i := 0; i < 20; i++ {
		data, err := logic.GetData(context.Background(), testClickID)
		require.NoError(t, err)
		_, dup := seen[data.CaptchaKey]
		require.False(t, dup, "back-to-back get-data calls returned the same key")
		seen[data.CaptchaKey] = struct{}{}
	}
}
