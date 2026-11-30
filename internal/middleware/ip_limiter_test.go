package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/wenlng/go-captcha-service/internal/config"
)

func TestClientIP(t *testing.T) {
	trusted, err := ParseTrustedProxies([]string{"10.0.0.0/8", "192.168.1.1"})
	require.NoError(t, err)

	cases := []struct {
		name    string
		remote  string
		xff     []string
		trusted bool
		want    string
	}{
		{"NoProxyConfigIgnoresXFF", "203.0.113.7:1234", []string{"1.1.1.1"}, false, "203.0.113.7"},
		{"UntrustedPeerIgnoresXFF", "203.0.113.7:1234", []string{"1.1.1.1"}, true, "203.0.113.7"},
		{"TrustedPeerUsesXFF", "10.0.0.5:1234", []string{"198.51.100.9"}, true, "198.51.100.9"},
		{"SpoofedLeftmostIgnored", "10.0.0.5:1234", []string{"6.6.6.6, 198.51.100.9"}, true, "198.51.100.9"},
		{"ChainOfTrustedProxies", "10.0.0.5:1234", []string{"198.51.100.9, 192.168.1.1", "10.1.2.3"}, true, "198.51.100.9"},
		{"MalformedHopStops", "10.0.0.5:1234", []string{"198.51.100.9, garbage"}, true, "10.0.0.5"},
		{"TrustedPeerWithoutXFF", "10.0.0.5:1234", nil, true, "10.0.0.5"},
		{"IPv6Peer", "[2001:db8::1]:443", nil, true, "2001:db8::1"},
		{"IPv4MappedPeer", "[::ffff:203.0.113.7]:443", nil, false, "203.0.113.7"},
		{"HopWithPort", "10.0.0.5:1234", []string{"198.51.100.9:5678"}, true, "198.51.100.9"},
		{"IPv6HopWithPort", "10.0.0.5:1234", []string{"[2001:db8::9]:5678"}, true, "2001:db8::9"},
		{"BracketedIPv6Hop", "10.0.0.5:1234", []string{"[2001:db8::9]"}, true, "2001:db8::9"},
		{"TrailingComma", "10.0.0.5:1234", []string{"198.51.100.9,"}, true, "198.51.100.9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remote
			for _, h := range tc.xff {
				r.Header.Add("X-Forwarded-For", h)
			}
			var nets = trusted
			if !tc.trusted {
				nets = nil
			}
			assert.Equal(t, tc.want, ClientIP(r, nets))
		})
	}

	_, err = ParseTrustedProxies([]string{"not-an-ip"})
	assert.Error(t, err)
}

func TestIPRateLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewIPRateLimiter()
	l.now = func() time.Time { return now }

	t.Run("Disabled", func(t *testing.T) {
		for i := 0; i < 100; i++ {
			assert.True(t, l.Allow("1.1.1.1", 0, 0))
		}
	})

	t.Run("BurstThenReject", func(t *testing.T) {
		assert.True(t, l.Allow("1.1.1.1", 1, 2))
		assert.True(t, l.Allow("1.1.1.1", 1, 2))
		assert.False(t, l.Allow("1.1.1.1", 1, 2))
		// Another client is not affected.
		assert.True(t, l.Allow("2.2.2.2", 1, 2))
	})

	t.Run("Refill", func(t *testing.T) {
		now = now.Add(time.Second)
		assert.True(t, l.Allow("1.1.1.1", 1, 2))
		assert.False(t, l.Allow("1.1.1.1", 1, 2))
	})

	t.Run("IdleEntriesAreSwept", func(t *testing.T) {
		now = now.Add(10 * time.Minute)
		assert.True(t, l.Allow("3.3.3.3", 1, 2))
		l.mu.Lock()
		_, stale := l.entries["2.2.2.2"]
		l.mu.Unlock()
		assert.False(t, stale)
	})

	t.Run("ParamsChangeResets", func(t *testing.T) {
		assert.True(t, l.Allow("4.4.4.4", 1, 1))
		assert.False(t, l.Allow("4.4.4.4", 1, 1))
		assert.True(t, l.Allow("4.4.4.4", 1, 3))
	})
}

func TestPerIPRateLimitMiddleware(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.PerIPRateLimitQPS = 1
	cfg.PerIPRateLimitBurst = 2
	cfg.TrustedProxies = []string{"10.0.0.1"}
	dc := &config.DynamicConfig{Config: cfg}

	mw := PerIPRateLimitMiddleware(dc, NewIPRateLimiter(), zap.NewNop())
	handler := mw(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

	do := func(path, remote, xff string) int {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		rr := httptest.NewRecorder()
		handler(rr, r)
		return rr.Code
	}

	assert.Equal(t, http.StatusOK, do("/api/v1/public/get-data", "203.0.113.1:1", ""))
	assert.Equal(t, http.StatusOK, do("/api/v1/public/get-data", "203.0.113.1:2", ""))
	assert.Equal(t, http.StatusTooManyRequests, do("/api/v1/public/get-data", "203.0.113.1:3", ""))

	// Behind the trusted proxy each forwarded client has its own bucket,
	// and a client cannot escape its bucket by forging X-Forwarded-For.
	assert.Equal(t, http.StatusOK, do("/api/v1/public/get-data", "10.0.0.1:1", "198.51.100.1"))
	assert.Equal(t, http.StatusOK, do("/api/v1/public/get-data", "10.0.0.1:1", "9.9.9.9, 198.51.100.1"))
	assert.Equal(t, http.StatusTooManyRequests, do("/api/v1/public/get-data", "10.0.0.1:1", "8.8.8.8, 198.51.100.1"))
	assert.Equal(t, http.StatusOK, do("/api/v1/public/get-data", "10.0.0.1:1", "198.51.100.2"))

	// Health checks are never limited.
	for i := 0; i < 5; i++ {
		assert.Equal(t, http.StatusOK, do("/status/health", "203.0.113.1:4", ""))
	}
}

func TestRateLimitKey(t *testing.T) {
	assert.Equal(t, "198.51.100.1", RateLimitKey("198.51.100.1"))
	assert.Equal(t, "2001:db8:1:2::/64", RateLimitKey("2001:db8:1:2:aaaa:bbbb:cccc:dddd"))
	assert.Equal(t, RateLimitKey("2001:db8:1:2::1"), RateLimitKey("2001:db8:1:2::ffff"))
	assert.NotEqual(t, RateLimitKey("2001:db8:1:2::1"), RateLimitKey("2001:db8:1:3::1"))
}

func TestIPRateLimiterAtCapacity(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewIPRateLimiter()
	l.now = func() time.Time { return now }
	l.maxSize = 2

	assert.True(t, l.Allow("1.1.1.1", 1, 1))
	assert.True(t, l.Allow("2.2.2.2", 1, 1))
	// Table is full: untracked clients fall back to the global limiter only.
	assert.True(t, l.Allow("3.3.3.3", 1, 1))
	assert.True(t, l.Allow("3.3.3.3", 1, 1))
	// Tracked clients are still limited.
	assert.False(t, l.Allow("1.1.1.1", 1, 1))

	// Once entries are idle, a later sweep makes room again.
	now = now.Add(10 * time.Second)
	assert.True(t, l.Allow("3.3.3.3", 1, 1))
	assert.False(t, l.Allow("3.3.3.3", 1, 1))
}
