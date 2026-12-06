package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha-service/internal/middleware"
)

func TestUploadResourceHandlerRejectsUnsupportedType(t *testing.T) {
	handlers := NewHTTPHandlers(newTestSvcCtx(t))

	dir := t.TempDir()
	old, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(old) })

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	require.NoError(t, mw.WriteField("dirname", "images"))
	fw, err := mw.CreateFormFile("files", "evil.html")
	require.NoError(t, err)
	_, err = fw.Write([]byte("<html><script>alert(1)</script></html>"))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/manage/upload-resource", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rr := httptest.NewRecorder()
	handlers.UploadResourceHandler(rr, req)

	assert.Equal(t, http.StatusBadRequest, rr.Code)
	var resp middleware.ErrorResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
	assert.Equal(t, http.StatusBadRequest, resp.Code)
	assert.Contains(t, resp.Message, "unsupported or invalid file")
	assert.NoFileExists(t, filepath.Join(dir, "resources", "images", "evil.html"))
}
