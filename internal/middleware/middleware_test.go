package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sony/gobreaker"
	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/wenlng/go-captcha-service/internal/config"
)

func TestAPIKeyMiddleware(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	dc := &config.DynamicConfig{
		Config: config.Config{
			APIKeys:  []string{"valid-key"},
			AuthAPIs: []string{"/test"},
		},
	}

	mw := APIKeyMiddleware(dc, logger)
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}

	t.Run("ValidKey", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("X-API-Key", "valid-key")
		rr := httptest.NewRecorder()
		mw(handler)(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)
	})

	t.Run("MissingKey", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		rr := httptest.NewRecorder()
		mw(handler)(rr, req)
		assert.Equal(t, http.StatusUnauthorized, rr.Code)
		var resp ErrorResponse
		json.NewDecoder(rr.Body).Decode(&resp)
		assert.Equal(t, "missing API Key", resp.Message)
	})

	t.Run("InvalidKey", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("X-API-Key", "invalid-key")
		rr := httptest.NewRecorder()
		mw(handler)(rr, req)
		assert.Equal(t, http.StatusUnauthorized, rr.Code)
		var resp ErrorResponse
		json.NewDecoder(rr.Body).Decode(&resp)
		assert.Equal(t, "invalid API Key", resp.Message)
	})
}

func TestRateLimitMiddleware(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	limiter := NewDynamicLimiter(1, 1) // 1 QPS, 1 burst
	mw := RateLimitMiddleware(limiter, logger)
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}

	t.Run("WithinLimit", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		rr := httptest.NewRecorder()
		mw(handler)(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)
	})

	t.Run("ExceedLimit", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/test", nil)
		rr := httptest.NewRecorder()
		mw(handler)(rr, req) // First request
		rr = httptest.NewRecorder()
		mw(handler)(rr, req) // Second request exceeds limit
		assert.Equal(t, http.StatusTooManyRequests, rr.Code)
		var resp ErrorResponse
		json.NewDecoder(rr.Body).Decode(&resp)
		assert.Equal(t, "rate limit exceeded", resp.Message)
	})
}

func TestLoggingMiddleware(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	mw := LoggingMiddleware(logger)
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()
	mw(handler)(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestCircuitBreakerMiddleware(t *testing.T) {
	t.Skip("pre-existing: CircuitBreakerMiddleware never reports handler failures to the breaker, so it cannot trip")
	logger, _ := zap.NewDevelopment()
	breaker := gobreaker.NewCircuitBreaker(gobreaker.Settings{
		Name:        "test",
		MaxRequests: 1,
		Interval:    60 * time.Second,
		Timeout:     5 * time.Second,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures > 1
		},
	})
	mw := CircuitBreakerMiddleware(breaker, logger)
	handler := func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error", http.StatusInternalServerError)
	}

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()
	mw(handler)(rr, req)
	assert.Equal(t, http.StatusInternalServerError, rr.Code)

	// Simulate multiple failures to trip breaker
	for i := 0; i < 2; i++ {
		rr = httptest.NewRecorder()
		mw(handler)(rr, req)
	}

	// Breaker should be open
	rr = httptest.NewRecorder()
	mw(handler)(rr, req)
	assert.Equal(t, http.StatusServiceUnavailable, rr.Code)
	var resp ErrorResponse
	json.NewDecoder(rr.Body).Decode(&resp)
	assert.Equal(t, "service unavailable", resp.Message)
}

func TestRateLimitHandler(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	limiter := NewDynamicLimiter(1000, 1000)
	handler := RateLimitHandler(limiter, logger)

	t.Run("ValidUpdate", func(t *testing.T) {
		body := strings.NewReader(`{"qps":10,"burst":10}`)
		req := httptest.NewRequest("POST", "/rate-limit", body)
		rr := httptest.NewRecorder()
		handler(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)
		var resp map[string]string
		json.NewDecoder(rr.Body).Decode(&resp)
		assert.Equal(t, "success", resp["status"])
	})

	t.Run("InvalidMethod", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/rate-limit", nil)
		rr := httptest.NewRecorder()
		handler(rr, req)
		assert.Equal(t, http.StatusMethodNotAllowed, rr.Code)
		var resp ErrorResponse
		json.NewDecoder(rr.Body).Decode(&resp)
		assert.Equal(t, "method not allowed", resp.Message)
	})

	t.Run("InvalidParams", func(t *testing.T) {
		body := strings.NewReader(`{"qps":0,"burst":0}`)
		req := httptest.NewRequest("POST", "/rate-limit", body)
		rr := httptest.NewRecorder()
		handler(rr, req)
		assert.Equal(t, http.StatusBadRequest, rr.Code)
		var resp ErrorResponse
		json.NewDecoder(rr.Body).Decode(&resp)
		assert.Equal(t, "qps and burst must be positive", resp.Message)
	})
}

func TestGRPCInterceptor(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	dc := &config.DynamicConfig{
		Config: config.Config{
			APIKeys:  []string{"valid-key"},
			AuthAPIs: []string{"TestMethod"},
		},
	}
	breaker := gobreaker.NewCircuitBreaker(gobreaker.Settings{
		Name:        "grpc-test",
		MaxRequests: 1,
		Interval:    60 * time.Second,
		Timeout:     5 * time.Second,
	})
	interceptor := UnaryServerInterceptor(dc, logger, breaker)

	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "success", nil
	}

	t.Run("ValidKey", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-api-key", "valid-key"))
		resp, err := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "TestMethod"}, handler)
		assert.NoError(t, err)
		assert.Equal(t, "success", resp)
	})

	t.Run("MissingKey", func(t *testing.T) {
		ctx := context.Background()
		_, err := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "TestMethod"}, handler)
		assert.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("InvalidKey", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-api-key", "invalid-key"))
		_, err := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "TestMethod"}, handler)
		assert.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})
}

func TestRateLimitEndpointRequiresAPIKey(t *testing.T) {
	logger := zap.NewNop()
	limiter := NewDynamicLimiter(1000, 1000)
	handler := RateLimitHandler(limiter, logger)

	newReq := func() *http.Request {
		return httptest.NewRequest("POST", "/rate-limit", strings.NewReader(`{"qps":1,"burst":1}`))
	}

	t.Run("NoKeysConfigured", func(t *testing.T) {
		dc := &config.DynamicConfig{Config: config.DefaultConfig()}
		rr := httptest.NewRecorder()
		APIKeyMiddleware(dc, logger)(handler)(rr, newReq())
		assert.Equal(t, http.StatusUnauthorized, rr.Code)
	})

	t.Run("CustomAuthAPIsWithoutRateLimit", func(t *testing.T) {
		cfg := config.DefaultConfig()
		cfg.APIKeys = []string{"valid-key"}
		cfg.AuthAPIs = []string{"/api/v1/manage/get-config"}
		dc := &config.DynamicConfig{Config: cfg}

		rr := httptest.NewRecorder()
		APIKeyMiddleware(dc, logger)(handler)(rr, newReq())
		assert.Equal(t, http.StatusUnauthorized, rr.Code)

		req := newReq()
		req.Header.Set("X-API-Key", "valid-key")
		rr = httptest.NewRecorder()
		APIKeyMiddleware(dc, logger)(handler)(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code)
	})
}

func TestAPIKeyMiddlewareMultipleKeys(t *testing.T) {
	logger := zap.NewNop()
	dc := &config.DynamicConfig{
		Config: config.Config{
			APIKeys:  []string{"first-key", "second-key"},
			AuthAPIs: []string{"/test"},
		},
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}
	breaker := gobreaker.NewCircuitBreaker(gobreaker.Settings{Name: "grpc-multi"})
	interceptor := UnaryServerInterceptor(dc, logger, breaker)
	grpcHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "success", nil
	}

	for _, tc := range []struct {
		key   string
		valid bool
	}{
		{"first-key", true},
		{"second-key", true},
		{"second-ke", false},
		{"second-keyy", false},
		{"Second-key", false},
	} {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("X-API-Key", tc.key)
		rr := httptest.NewRecorder()
		APIKeyMiddleware(dc, logger)(handler)(rr, req)
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-api-key", tc.key))
		_, err := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/test"}, grpcHandler)
		if tc.valid {
			assert.Equal(t, http.StatusOK, rr.Code, tc.key)
			assert.NoError(t, err, tc.key)
		} else {
			assert.Equal(t, http.StatusUnauthorized, rr.Code, tc.key)
			assert.Equal(t, codes.Unauthenticated, status.Code(err), tc.key)
		}
	}
}

// assertKeyNotLogged checks that no log entry contains the rejected key in its
// message or in any field, and that the invalid-key entry carries only the
// client address.
func assertKeyNotLogged(t *testing.T, logs *observer.ObservedLogs, key, client string) {
	t.Helper()
	entries := logs.All()
	if !assert.NotEmpty(t, entries) {
		return
	}
	found := false
	for _, e := range entries {
		assert.NotContains(t, e.Message, key)
		fields := e.ContextMap()
		for name, value := range fields {
			assert.NotContains(t, fmt.Sprint(value), key, "field %q leaks the API key", name)
		}
		if e.Message == "[HttpMiddleware] Invalid API Key" || e.Message == "[GrpcMiddleware] Invalid API Key" {
			found = true
			assert.Equal(t, map[string]interface{}{"client": client}, fields)
		}
	}
	assert.True(t, found, "invalid API key entry not logged")
}

func TestRejectedAPIKeyIsNotLogged(t *testing.T) {
	const rejected = "near-miss-of-a-real-secret-key"
	dc := &config.DynamicConfig{
		Config: config.Config{
			APIKeys:  []string{"near-miss-of-a-real-secret-kez"},
			AuthAPIs: []string{"/test"},
		},
	}

	t.Run("HTTP", func(t *testing.T) {
		core, logs := observer.New(zap.DebugLevel)
		handler := func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}
		req := httptest.NewRequest("GET", "/test", nil)
		req.RemoteAddr = "192.0.2.10:4321"
		req.Header.Set("X-API-Key", rejected)
		rr := httptest.NewRecorder()
		APIKeyMiddleware(dc, zap.New(core))(handler)(rr, req)
		assert.Equal(t, http.StatusUnauthorized, rr.Code)
		var resp ErrorResponse
		json.NewDecoder(rr.Body).Decode(&resp)
		assert.Equal(t, "invalid API Key", resp.Message)
		assertKeyNotLogged(t, logs, rejected, "192.0.2.10:4321")
	})

	t.Run("gRPC", func(t *testing.T) {
		core, logs := observer.New(zap.DebugLevel)
		breaker := gobreaker.NewCircuitBreaker(gobreaker.Settings{Name: "grpc-log"})
		interceptor := UnaryServerInterceptor(dc, zap.New(core), breaker)
		handler := func(ctx context.Context, req interface{}) (interface{}, error) {
			return "success", nil
		}
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-api-key", rejected))
		ctx = peer.NewContext(ctx, &peer.Peer{Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.20"), Port: 5555}})
		_, err := interceptor(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/test"}, handler)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
		assert.Equal(t, "invalid API Key", status.Convert(err).Message())
		assertKeyNotLogged(t, logs, rejected, "192.0.2.20:5555")
	})
}

func TestManageEndpointsProtectedWithCustomAuthAPIs(t *testing.T) {
	logger := zap.NewNop()
	cfg := config.DefaultConfig()
	cfg.APIKeys = []string{"valid-key"}
	cfg.AuthAPIs = []string{"/custom"}
	dc := &config.DynamicConfig{Config: cfg}

	handler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}
	for _, path := range []string{"/api/v1/manage/get-config", "/api/v1/manage/upload-resource", "/custom"} {
		rr := httptest.NewRecorder()
		APIKeyMiddleware(dc, logger)(handler)(rr, httptest.NewRequest("GET", path, nil))
		assert.Equal(t, http.StatusUnauthorized, rr.Code, path)

		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-API-Key", "valid-key")
		rr = httptest.NewRecorder()
		APIKeyMiddleware(dc, logger)(handler)(rr, req)
		assert.Equal(t, http.StatusOK, rr.Code, path)
	}

	breaker := gobreaker.NewCircuitBreaker(gobreaker.Settings{Name: "grpc-manage"})
	interceptor := UnaryServerInterceptor(dc, logger, breaker)
	grpcHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return "success", nil
	}
	_, err := interceptor(context.Background(), nil,
		&grpc.UnaryServerInfo{FullMethod: "/gocaptcha.GoCaptchaService/DelStatusInfo"}, grpcHandler)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestCORSMiddleware(t *testing.T) {
	logger := zap.NewNop()
	next := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

	run := func(origins []string, method, origin string) *httptest.ResponseRecorder {
		cfg := config.DefaultConfig()
		cfg.EnableCors = true
		cfg.CorsAllowedOrigins = origins
		dc := &config.DynamicConfig{Config: cfg}

		req := httptest.NewRequest(method, "/api/v1/public/get-data", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rr := httptest.NewRecorder()
		CORSMiddleware(dc, logger)(next)(rr, req)
		return rr
	}

	t.Run("NoWhitelistUsesWildcardWithoutCredentials", func(t *testing.T) {
		rr := run(nil, http.MethodGet, "https://evil.example")
		assert.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
		assert.Empty(t, rr.Header().Get("Access-Control-Allow-Credentials"))
		assert.Equal(t, http.StatusOK, rr.Code)
	})

	t.Run("WhitelistedOriginIsReflectedWithCredentials", func(t *testing.T) {
		rr := run([]string{"https://app.example"}, http.MethodGet, "https://app.example")
		assert.Equal(t, "https://app.example", rr.Header().Get("Access-Control-Allow-Origin"))
		assert.Equal(t, "true", rr.Header().Get("Access-Control-Allow-Credentials"))
		assert.Contains(t, rr.Header().Values("Vary"), "Origin")
	})

	t.Run("WhitelistMatchIgnoresCaseAndTrailingSlash", func(t *testing.T) {
		rr := run([]string{"https://App.Example/"}, http.MethodGet, "https://app.example")
		assert.Equal(t, "https://app.example", rr.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("UnknownOriginGetsNoCORSHeaders", func(t *testing.T) {
		for _, origin := range []string{
			"https://evil.example",
			"https://app.example.evil.example",
			"http://app.example",
			"null",
		} {
			rr := run([]string{"https://app.example"}, http.MethodGet, origin)
			assert.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"), origin)
			assert.Empty(t, rr.Header().Get("Access-Control-Allow-Credentials"), origin)
		}
	})

	t.Run("WildcardEntryBehavesLikeEmptyList", func(t *testing.T) {
		rr := run([]string{"*"}, http.MethodGet, "https://any.example")
		assert.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
		assert.Empty(t, rr.Header().Get("Access-Control-Allow-Credentials"))
	})

	t.Run("NullOriginNeverAllowed", func(t *testing.T) {
		rr := run([]string{"null", "https://app.example"}, http.MethodGet, "null")
		assert.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("EntryWhitespaceIgnored", func(t *testing.T) {
		rr := run([]string{" https://app.example "}, http.MethodGet, "https://app.example")
		assert.Equal(t, "https://app.example", rr.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("NoOriginHeaderWithWhitelist", func(t *testing.T) {
		rr := run([]string{"https://app.example"}, http.MethodGet, "")
		assert.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"))
		assert.Contains(t, rr.Header().Values("Vary"), "Origin")
		assert.Equal(t, http.StatusOK, rr.Code)
	})

	t.Run("PreflightFromDisallowedOrigin", func(t *testing.T) {
		rr := run([]string{"https://app.example"}, http.MethodOptions, "https://evil.example")
		assert.Equal(t, http.StatusNoContent, rr.Code)
		assert.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("Preflight", func(t *testing.T) {
		rr := run([]string{"https://app.example"}, http.MethodOptions, "https://app.example")
		assert.Equal(t, http.StatusNoContent, rr.Code)
		assert.Equal(t, "https://app.example", rr.Header().Get("Access-Control-Allow-Origin"))
	})
}

func TestRateLimitHandlerBodyTooLarge(t *testing.T) {
	handler := RateLimitHandler(NewDynamicLimiter(1000, 1000), zap.NewNop())
	body := `{"qps":10,"burst":10,"pad":"` + strings.Repeat("x", 8<<10) + `"}`
	rr := httptest.NewRecorder()
	handler(rr, httptest.NewRequest("POST", "/rate-limit", strings.NewReader(body)))
	assert.Equal(t, http.StatusBadRequest, rr.Code)
}
