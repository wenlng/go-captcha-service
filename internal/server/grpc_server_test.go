package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha-service/proto"
)

func TestGrpcServer(t *testing.T) {
	server := NewGoCaptchaServer(newTestSvcCtx(t))
	ctx := context.Background()

	t.Run("GetData", func(t *testing.T) {
		resp, err := server.GetData(ctx, &proto.GetDataRequest{Id: "click-default-ch"})
		require.NoError(t, err)
		assert.NotEmpty(t, resp.CaptchaKey)
		assert.NotEmpty(t, resp.MasterImageBase64)
	})

	t.Run("GetData_UnknownID", func(t *testing.T) {
		resp, err := server.GetData(ctx, &proto.GetDataRequest{Id: "unknown-id"})
		require.NoError(t, err)
		assert.Empty(t, resp.CaptchaKey)
	})

	t.Run("CheckStatus_UnknownKey", func(t *testing.T) {
		resp, err := server.CheckStatus(ctx, &proto.StatusInfoRequest{CaptchaKey: "missing"})
		require.NoError(t, err)
		assert.Equal(t, "failure", resp.Data)
	})
}
