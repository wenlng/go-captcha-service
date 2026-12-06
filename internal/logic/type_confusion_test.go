package logic

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCheckDataRejectsOtherCaptchaTypes guards against answering a captcha
// with the check of another type: the stored data then decodes into zero
// values that a trivial answer matches.
func TestCheckDataRejectsOtherCaptchaTypes(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	ctx := context.Background()
	slideLogic := NewSlideCaptLogic(svcCtx)
	clickLogic := NewClickCaptLogic(svcCtx)
	rotateLogic := NewRotateCaptLogic(svcCtx)

	issue := map[string]func(t *testing.T) string{
		"slide": func(t *testing.T) string {
			d, err := slideLogic.GetData(ctx, "slide-default")
			require.NoError(t, err)
			return d.CaptchaKey
		},
		"drag": func(t *testing.T) string {
			d, err := slideLogic.GetData(ctx, "drag-default")
			require.NoError(t, err)
			return d.CaptchaKey
		},
		"click": func(t *testing.T) string {
			d, err := clickLogic.GetData(ctx, testClickID)
			require.NoError(t, err)
			return d.CaptchaKey
		},
		"click-shape": func(t *testing.T) string {
			d, err := clickLogic.GetData(ctx, "click-shape-default")
			require.NoError(t, err)
			return d.CaptchaKey
		},
		"rotate": func(t *testing.T) string {
			d, err := rotateLogic.GetData(ctx, "rotate-default")
			require.NoError(t, err)
			return d.CaptchaKey
		},
	}
	// Trivial answers that match zero-valued data of the respective check.
	// A cross-type check must return (false, nil): neither "ok" nor a decode
	// error.
	check := map[string]func(t *testing.T, key string) bool{
		"slide": func(t *testing.T, key string) bool {
			ok, err := slideLogic.CheckData(ctx, key, "0,0")
			require.NoError(t, err)
			return ok
		},
		"click": func(t *testing.T, key string) bool {
			ok, err := clickLogic.CheckData(ctx, key, "0,0")
			require.NoError(t, err)
			return ok
		},
		"rotate": func(t *testing.T, key string) bool {
			ok, err := rotateLogic.CheckData(ctx, key, 360)
			require.NoError(t, err)
			return ok
		},
	}
	own := map[string]string{
		"slide": "slide", "drag": "slide",
		"click": "click", "click-shape": "click",
		"rotate": "rotate",
	}

	for issued, newKey := range issue {
		for checker, fn := range check {
			if own[issued] == checker {
				continue
			}
			t.Run(issued+"_via_"+checker, func(t *testing.T) {
				assert.False(t, fn(t, newKey(t)))
			})
		}
	}
}
