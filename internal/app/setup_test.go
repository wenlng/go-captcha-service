package app

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestSetupHealthCheck(t *testing.T) {
	grpcLn, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer grpcLn.Close()
	go func() {
		for {
			c, err := grpcLn.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/status/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer healthy.Close()
	assert.NoError(t, setupHealthCheck(strings.TrimPrefix(healthy.URL, "http://"), grpcLn.Addr().String()))

	notFound := httptest.NewServer(http.NotFoundHandler())
	defer notFound.Close()
	assert.Error(t, setupHealthCheck(strings.TrimPrefix(notFound.URL, "http://"), grpcLn.Addr().String()))

	assert.Error(t, setupHealthCheck(strings.TrimPrefix(healthy.URL, "http://"), "127.0.0.1:1"))
}

func TestSetupLoggerLevel(t *testing.T) {
	logger, level, err := newLogger()
	require.NoError(t, err)
	defer logger.Sync()

	assert.True(t, logger.Core().Enabled(zap.InfoLevel))

	setupLoggerLevel(level, "error")
	assert.False(t, logger.Core().Enabled(zap.WarnLevel))
	assert.True(t, logger.Core().Enabled(zap.ErrorLevel))

	setupLoggerLevel(level, "debug")
	assert.True(t, logger.Core().Enabled(zap.DebugLevel))

	setupLoggerLevel(level, "none")
	assert.False(t, logger.Core().Enabled(zap.ErrorLevel))

	setupLoggerLevel(level, "bogus")
	assert.False(t, logger.Core().Enabled(zap.ErrorLevel), "unknown values leave the level unchanged")
}
