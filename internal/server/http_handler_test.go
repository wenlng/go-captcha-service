package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha-service/internal/middleware"
	"github.com/wenlng/go-captcha-service/proto"
)

type testResponse struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func decodeResponse(t *testing.T, rr *httptest.ResponseRecorder) testResponse {
	t.Helper()
	var resp testResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	return resp
}

func TestHTTPHandlers(t *testing.T) {
	handlers := NewHTTPHandlers(newTestSvcCtx(t))

	t.Run("GetDataHandler", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/get-data?id=click-default-ch", nil)
		rr := httptest.NewRecorder()
		handlers.GetDataHandler(rr, req)

		require.Equal(t, http.StatusOK, rr.Code)
		var data struct {
			CaptchaKey string `json:"captcha_key"`
		}
		require.NoError(t, json.Unmarshal(decodeResponse(t, rr).Data, &data))
		assert.NotEmpty(t, data.CaptchaKey)
	})

	t.Run("GetDataHandler_UnknownID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/get-data?id=unknown-id", nil)
		rr := httptest.NewRecorder()
		handlers.GetDataHandler(rr, req)

		assert.Equal(t, http.StatusNotFound, rr.Code)
		var resp middleware.ErrorResponse
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		assert.Equal(t, "captcha type not found", resp.Message)
	})

	t.Run("CheckDataHandler_InvalidBody", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/public/check-data", bytes.NewReader([]byte("invalid")))
		rr := httptest.NewRecorder()
		handlers.CheckDataHandler(rr, req)

		assert.Equal(t, http.StatusBadRequest, rr.Code)
		var resp middleware.ErrorResponse
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
		assert.Equal(t, "invalid request body", resp.Message)
	})

	t.Run("CheckStatusHandler_UnknownKey", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/check-status?captchaKey=missing", nil)
		rr := httptest.NewRecorder()
		handlers.CheckStatusHandler(rr, req)

		require.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, `"failure"`, string(decodeResponse(t, rr).Data))
	})
}

func TestCheckStatusRedeemsOnce(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	handlers := NewHTTPHandlers(svcCtx)
	grpcServer := NewGoCaptchaServer(svcCtx)
	ctx := context.Background()

	verified := `{"data":{},"type":1,"status":1}`

	t.Run("HTTP", func(t *testing.T) {
		require.NoError(t, svcCtx.CacheMgr.GetCache().SetCache(ctx, "solved-http", verified))
		for _, want := range []string{`"ok"`, `"failure"`} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/public/check-status?captchaKey=solved-http", nil)
			rr := httptest.NewRecorder()
			handlers.CheckStatusHandler(rr, req)
			require.Equal(t, http.StatusOK, rr.Code)
			assert.Equal(t, want, string(decodeResponse(t, rr).Data))
		}
	})

	t.Run("gRPC", func(t *testing.T) {
		require.NoError(t, svcCtx.CacheMgr.GetCache().SetCache(ctx, "solved-grpc", verified))
		for _, want := range []string{"ok", "failure"} {
			resp, err := grpcServer.CheckStatus(ctx, &proto.StatusInfoRequest{CaptchaKey: "solved-grpc"})
			require.NoError(t, err)
			assert.Equal(t, want, resp.Data)
		}
	})
}

func TestJSONBodySizeLimits(t *testing.T) {
	handlers := NewHTTPHandlers(newTestSvcCtx(t))

	t.Run("CheckDataTooLarge", func(t *testing.T) {
		body := `{"id":"slide-default","captchaKey":"k","value":"` + strings.Repeat("1", 100<<10) + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/public/check-data", strings.NewReader(body))
		rr := httptest.NewRecorder()
		handlers.CheckDataHandler(rr, req)
		assert.Equal(t, http.StatusBadRequest, rr.Code)
	})

	t.Run("CheckDataNormal", func(t *testing.T) {
		body := `{"id":"slide-default","captchaKey":"missing","value":"10,20"}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/public/check-data", strings.NewReader(body))
		rr := httptest.NewRecorder()
		handlers.CheckDataHandler(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)
	})

	t.Run("HotConfigTooLarge", func(t *testing.T) {
		body := `{"resources":{"version":"` + strings.Repeat("v", 2<<20) + `"}}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/manage/update-hot-config", strings.NewReader(body))
		rr := httptest.NewRecorder()
		handlers.UpdateHotGoCaptchaConfigHandler(rr, req)
		assert.Equal(t, http.StatusBadRequest, rr.Code)
	})
}

func TestHTTPHandlersBindClientIP(t *testing.T) {
	svcCtx := newTestSvcCtx(t)
	svcCtx.DynamicConfig.Config.BindCaptchaToClientIP = true
	svcCtx.DynamicConfig.Config.TrustedProxies = []string{"10.0.0.1"}
	handlers := NewHTTPHandlers(svcCtx)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/get-data?id=slide-default", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.1")
	rr := httptest.NewRecorder()
	handlers.GetDataHandler(rr, req)
	require.Equal(t, http.StatusOK, rr.Code)

	var data struct {
		CaptchaKey string `json:"captcha_key"`
	}
	require.NoError(t, json.Unmarshal(decodeResponse(t, rr).Data, &data))

	raw, err := svcCtx.CacheMgr.GetCache().GetCache(req.Context(), data.CaptchaKey)
	require.NoError(t, err)
	assert.Contains(t, raw, `"client":"198.51.100.1"`)
}
