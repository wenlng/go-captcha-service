/**
 * @Author Awen
 * @Date 2025/04/04
 * @Email wengaolng@gmail.com
 **/

package middleware

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"golang.org/x/time/rate"

	"github.com/wenlng/go-captcha-service/internal/config"
)

const (
	// ipLimiterMaxEntries bounds the memory used to track clients.
	ipLimiterMaxEntries = 100000
	// ipLimiterSweepInterval is how often idle clients are forgotten.
	ipLimiterSweepInterval = time.Minute
	// ipLimiterFullSweepInterval bounds how often a full table triggers an
	// extra sweep, so that a flood of new addresses cannot make every
	// request pay for an O(n) scan under the lock.
	ipLimiterFullSweepInterval = 5 * time.Second
	// ipLimiterMaxIdle caps how long an idle bucket is kept.
	ipLimiterMaxIdle = time.Hour
)

type ipLimiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// IPRateLimiter keeps one token bucket per client IP address.
type IPRateLimiter struct {
	mu        sync.Mutex
	qps       float64
	burst     int
	entries   map[string]*ipLimiterEntry
	lastSweep time.Time
	now       func() time.Time
	maxSize   int

	proxiesMu  sync.RWMutex
	proxiesKey string
	proxies    []*net.IPNet
}

// NewIPRateLimiter creates an empty per-IP rate limiter.
func NewIPRateLimiter() *IPRateLimiter {
	return &IPRateLimiter{
		entries: make(map[string]*ipLimiterEntry),
		now:     time.Now,
		maxSize: ipLimiterMaxEntries,
	}
}

// Allow reports whether a request from ip is allowed under a limit of qps
// requests per second with the given burst. A non-positive qps disables the
// limit. Changing qps or burst resets all buckets.
func (l *IPRateLimiter) Allow(ip string, qps float64, burst int) bool {
	if qps <= 0 {
		return true
	}
	if burst < 1 {
		burst = 1
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if qps != l.qps || burst != l.burst {
		l.qps, l.burst = qps, burst
		l.entries = make(map[string]*ipLimiterEntry)
	}

	// A bucket that has been idle long enough to refill completely behaves
	// exactly like a new one, so it can be dropped without changing results.
	idle := ipLimiterMaxIdle
	if refill := float64(burst) / qps; refill < idle.Seconds() {
		idle = time.Duration(refill*float64(time.Second)) + time.Second
	}

	e, ok := l.entries[ip]
	if !ok {
		sinceSweep := now.Sub(l.lastSweep)
		full := len(l.entries) >= l.maxSize
		if sinceSweep >= ipLimiterSweepInterval || (full && sinceSweep >= ipLimiterFullSweepInterval) {
			for k, old := range l.entries {
				if now.Sub(old.lastSeen) >= idle {
					delete(l.entries, k)
				}
			}
			l.lastSweep = now
		}
		if len(l.entries) >= l.maxSize {
			// Too many active clients to track: only the global limiter
			// applies to clients that are not tracked yet.
			return true
		}
		e = &ipLimiterEntry{limiter: rate.NewLimiter(rate.Limit(qps), burst)}
		l.entries[ip] = e
	}
	e.lastSeen = now
	return e.limiter.AllowN(now, 1)
}

// trustedProxies returns the parsed trusted proxy list, re-parsing it only
// when the configuration changes.
func (l *IPRateLimiter) trustedProxies(list []string, logger *zap.Logger) []*net.IPNet {
	key := strings.Join(list, ",")
	l.proxiesMu.RLock()
	if key == l.proxiesKey && (l.proxies != nil || key == "") {
		proxies := l.proxies
		l.proxiesMu.RUnlock()
		return proxies
	}
	l.proxiesMu.RUnlock()

	l.proxiesMu.Lock()
	defer l.proxiesMu.Unlock()
	if key != l.proxiesKey || (l.proxies == nil && key != "") {
		nets, err := ParseTrustedProxies(list)
		if err != nil {
			logger.Error("[HttpMiddleware] Invalid trusted_proxies, ignoring X-Forwarded-For", zap.Error(err))
			nets = []*net.IPNet{}
		}
		l.proxiesKey, l.proxies = key, nets
	}
	return l.proxies
}

// PerIPRateLimitMiddleware rejects requests from a client IP that exceeds
// per_ip_rate_limit_qps / per_ip_rate_limit_burst with 429. It is disabled
// while per_ip_rate_limit_qps is 0. The health check endpoint is exempt.
func PerIPRateLimitMiddleware(dc *config.DynamicConfig, limiter *IPRateLimiter, logger *zap.Logger) HTTPMiddleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cfg := dc.Get()
			if cfg.PerIPRateLimitQPS <= 0 || r.URL.Path == "/status/health" {
				next(w, r)
				return
			}

			ip := ClientIP(r, limiter.trustedProxies(cfg.TrustedProxies, logger))
			if !limiter.Allow(RateLimitKey(ip), cfg.PerIPRateLimitQPS, cfg.PerIPRateLimitBurst) {
				logger.Warn("[HttpMiddleware] Per-IP rate limit exceeded", zap.String("client", ip))
				WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
			next(w, r)
		}
	}
}
