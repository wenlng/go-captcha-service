package logic

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha/v2/click"
	"github.com/wenlng/go-captcha/v2/rotate"
	"github.com/wenlng/go-captcha/v2/slide"
)

func TestSlideCaptchaIsSingleUse(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	sl := NewSlideCaptLogic(svcCtx)
	cl := NewCommonLogic(svcCtx)
	ctx := context.Background()

	newChallenge := func(t *testing.T) (string, string) {
		data, err := sl.GetData(ctx, "slide-default")
		require.NoError(t, err)
		var block slide.Block
		readCaptData(t, svcCtx, data.CaptchaKey, &block)
		return data.CaptchaKey, fmt.Sprintf("%d,%d", block.X, block.Y)
	}

	t.Run("CheckDataReplayFails", func(t *testing.T) {
		key, answer := newChallenge(t)

		ok, err := sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		assert.True(t, ok)

		ok, err = sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		assert.False(t, ok, "a solved captcha must not verify twice")
	})

	t.Run("CheckStatusRedeemsOnce", func(t *testing.T) {
		key, answer := newChallenge(t)

		ok, err := sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		require.True(t, ok)

		ok, err = cl.CheckStatus(ctx, key)
		require.NoError(t, err)
		assert.True(t, ok)

		ok, err = cl.CheckStatus(ctx, key)
		require.NoError(t, err)
		assert.False(t, ok, "a solved captcha must be redeemable only once")
	})

	t.Run("CheckStatusBeforeSolveDoesNotConsume", func(t *testing.T) {
		key, answer := newChallenge(t)

		ok, err := cl.CheckStatus(ctx, key)
		require.NoError(t, err)
		assert.False(t, ok)

		// The pending captcha survives and can still be solved and redeemed.
		ok, err = sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		assert.True(t, ok)

		ok, err = cl.CheckStatus(ctx, key)
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("ConcurrentCheckStatusRedeemsOnce", func(t *testing.T) {
		key, answer := newChallenge(t)
		ok, err := sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		require.True(t, ok)

		var wins int32
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, err := cl.CheckStatus(ctx, key)
				assert.NoError(t, err)
				if ok {
					atomic.AddInt32(&wins, 1)
				}
			}()
		}
		wg.Wait()
		assert.Equal(t, int32(1), wins)
	})

	t.Run("CheckDataOnSolvedKeyDoesNotDestroyIt", func(t *testing.T) {
		key, answer := newChallenge(t)
		ok, err := sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		require.True(t, ok)

		// Someone who learned the key submits again (right or wrong answer).
		ok, err = sl.CheckData(ctx, key, "0,0")
		require.NoError(t, err)
		assert.False(t, ok)
		ok, err = sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		assert.False(t, ok)

		// The backend can still redeem the solved captcha, once.
		ok, err = cl.CheckStatus(ctx, key)
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = cl.CheckStatus(ctx, key)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("WrongAnswerConsumesKey", func(t *testing.T) {
		key, answer := newChallenge(t)

		ok, err := sl.CheckData(ctx, key, "0,0")
		require.NoError(t, err)
		require.False(t, ok)

		ok, err = sl.CheckData(ctx, key, answer)
		require.NoError(t, err)
		assert.False(t, ok, "no second attempt after a wrong answer")
	})

	t.Run("ParallelGuessesSingleAttempt", func(t *testing.T) {
		key, answer := newChallenge(t)
		parts := strings.Split(answer, ",")
		x, _ := strconv.Atoi(parts[0])

		// Many concurrent guesses, one of them correct. Only one request
		// may be evaluated, so at most one can succeed.
		var wins int32
		var wg sync.WaitGroup
		for dx := -40; dx <= 40; dx++ {
			wg.Add(1)
			go func(guess int) {
				defer wg.Done()
				ok, err := sl.CheckData(ctx, key, fmt.Sprintf("%d,%s", guess, parts[1]))
				assert.NoError(t, err)
				if ok {
					atomic.AddInt32(&wins, 1)
				}
			}(x + dx)
		}
		wg.Wait()
		assert.LessOrEqual(t, wins, int32(1))
	})
}

func TestClickCaptchaIsSingleUse(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	lg := NewClickCaptLogic(svcCtx)
	ctx := context.Background()

	data, err := lg.GetData(ctx, testClickID)
	require.NoError(t, err)

	var dct map[int]*click.Dot
	readCaptData(t, svcCtx, data.CaptchaKey, &dct)
	var dots []string
	for i := 0; i < len(dct); i++ {
		dots = append(dots, strconv.Itoa(dct[i].X), strconv.Itoa(dct[i].Y))
	}
	answer := strings.Join(dots, ",")

	ok, err := lg.CheckData(ctx, data.CaptchaKey, answer)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = lg.CheckData(ctx, data.CaptchaKey, answer)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestRotateCaptchaIsSingleUse(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	lg := NewRotateCaptLogic(svcCtx)
	ctx := context.Background()

	data, err := lg.GetData(ctx, "rotate-default")
	require.NoError(t, err)

	var block rotate.Block
	readCaptData(t, svcCtx, data.CaptchaKey, &block)

	ok, err := lg.CheckData(ctx, data.CaptchaKey, 360-block.Angle)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = lg.CheckData(ctx, data.CaptchaKey, 360-block.Angle)
	require.NoError(t, err)
	assert.False(t, ok)
}
