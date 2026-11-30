package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoad(t *testing.T) {
	configContent := `
{
	"http_port": "8080",
	"grpc_port": "50051",
	"cache_addrs": "localhost:6379",
	"etcd_addrs": "localhost:2379",
	"memcache_addrs": "localhost:11211",
	"cache_type": "redis",
	"cache_ttl": 60,
	"cache_cleanup_interval": 10,
	"service_discovery_type": "etcd",
	"service_discovery_addrs": "localhost:2379",
	"rate_limit_qps": 1000,
	"rate_limit_burst": 1000,
	"load_balancer": "round-robin",
	"api_keys": ["key1", "key2"]
}`
	tmpFile, err := os.CreateTemp("", "Config.json")
	assert.NoError(t, err)
	defer os.Remove(tmpFile.Name())
	_, err = tmpFile.WriteString(configContent)
	assert.NoError(t, err)
	tmpFile.Close()

	config, err := Load(tmpFile.Name())
	assert.NoError(t, err)
	assert.Equal(t, "8080", config.HTTPPort)
	assert.Equal(t, "redis", config.CacheType)
	assert.Equal(t, []string{"key1", "key2"}, config.APIKeys)
}

func TestValidate(t *testing.T) {
	config := Config{
		HTTPPort:              "8080",
		GRPCPort:              "50051",
		CacheAddrs:            "localhost:6379",
		CacheType:             "redis",
		CacheTTL:              60,
		ServiceDiscoveryType:  "etcd",
		ServiceDiscoveryAddrs: "localhost:2379",
		RateLimitQPS:          1000,
		RateLimitBurst:        1000,
		APIKeys:               []string{"key1"},
	}
	assert.NoError(t, Validate(config))

	config.APIKeys = []string{""}
	assert.Error(t, Validate(config))
	config.APIKeys = []string{"key1"}

	config.CacheType = "unknown"
	assert.Error(t, Validate(config))
}

func TestValidateMemcacheTTL(t *testing.T) {
	config := Config{
		HTTPPort:       "8080",
		GRPCPort:       "50051",
		CacheAddrs:     "localhost:11211",
		CacheType:      "memcache",
		CacheTTL:       2592000,
		RateLimitQPS:   1000,
		RateLimitBurst: 1000,
	}
	assert.NoError(t, Validate(config))

	config.CacheTTL = 2592001
	assert.ErrorContains(t, Validate(config), "cache_ttl must not exceed 2592000")

	// The 30-day limit is specific to memcache.
	config.CacheType = "redis"
	config.CacheAddrs = "localhost:6379"
	assert.NoError(t, Validate(config))
}

func TestDynamicConfig(t *testing.T) {
	configContent := `
{
	"http_port": "8080",
	"grpc_port": "50051",
	"cache_addrs": "localhost:6379",
	"etcd_addrs": "localhost:2379",
	"memcache_addrs": "localhost:11211",
	"cache_type": "redis",
	"cache_ttl": 60,
	"cache_cleanup_interval": 10,
	"service_discovery_type": "etcd",
	"service_discovery_addrs": "localhost:2379",
	"rate_limit_qps": 1000,
	"rate_limit_burst": 1000,
	"load_balancer": "round-robin",
	"api_keys": ["key1"]
}`
	tmpDir, err := os.MkdirTemp("", "config_test")
	assert.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	configPath := filepath.Join(tmpDir, "Config.json")
	err = os.WriteFile(configPath, []byte(configContent), 0644)
	assert.NoError(t, err)

	dc, err := NewDynamicConfig(configPath, false)
	assert.NoError(t, err)

	cfg := dc.Get()
	assert.Equal(t, []string{"key1"}, cfg.APIKeys)
	assert.Equal(t, 1000, cfg.RateLimitQPS)

	// Update Config file
	newContent := `
{
	"http_port": "8080",
	"grpc_port": "50051",
	"cache_addrs": "localhost:6379",
	"etcd_addrs": "localhost:2379",
	"memcache_addrs": "localhost:11211",
	"cache_type": "redis",
	"cache_ttl": 60,
	"cache_cleanup_interval": 10,
	"service_discovery_type": "etcd",
	"service_discovery_addrs": "localhost:2379",
	"rate_limit_qps": 2000,
	"rate_limit_burst": 2000,
	"load_balancer": "round-robin",
	"api_keys": ["key2", "key3"]
}`
	err = os.WriteFile(configPath, []byte(newContent), 0644)
	assert.NoError(t, err)

	// File watching is disabled for this instance, so apply the new file explicitly
	newCfg, err := Load(configPath)
	assert.NoError(t, err)
	assert.NoError(t, dc.HotUpdate(newCfg))

	cfg = dc.Get()
	assert.Equal(t, []string{"key2", "key3"}, cfg.APIKeys)
	assert.Equal(t, 2000, cfg.RateLimitQPS)
}

func TestRateLimitEndpointAlwaysRequiresAuth(t *testing.T) {
	cfg := DefaultConfig()
	_, ok := cfg.GetAuthAPIs()["/rate-limit"]
	assert.True(t, ok, "default auth_apis must protect /rate-limit")

	// An explicit auth_apis list that omits /rate-limit must not expose it.
	cfg.AuthAPIs = []string{"/api/v1/manage/get-config"}
	apis := cfg.GetAuthAPIs()
	_, ok = apis["/rate-limit"]
	assert.True(t, ok, "/rate-limit must stay protected when auth_apis is overridden")
	_, ok = apis["/api/v1/manage/get-config"]
	assert.True(t, ok)
}

func TestAuthAPIsOverrideKeepsDefaultEndpoints(t *testing.T) {
	cfg := DefaultConfig()
	// An override that lists none of the built-in endpoints must not expose
	// any of them, and the extra endpoint must be protected as well.
	cfg.AuthAPIs = []string{"/api/v1/public/get-data"}
	apis := cfg.GetAuthAPIs()
	for _, api := range getDefaultAuthAPIs() {
		_, ok := apis[api]
		assert.True(t, ok, "%s must stay protected when auth_apis is overridden", api)
	}
	for _, api := range []string{
		"/api/v1/manage/get-config",
		"/api/v1/manage/update-hot-config",
		"/gocaptcha.GoCaptchaService/GetStatusInfo",
		"/gocaptcha.GoCaptchaService/DelStatusInfo",
	} {
		_, ok := apis[api]
		assert.True(t, ok, api)
	}
	_, ok := apis["/api/v1/public/get-data"]
	assert.True(t, ok)
	assert.Len(t, apis, len(getDefaultAuthAPIs())+1)
}

func TestIsValidAPIKey(t *testing.T) {
	cfg := Config{APIKeys: []string{"key1", "a-much-longer-key-2"}}
	assert.True(t, cfg.HasAPIKeys())
	assert.True(t, cfg.IsValidAPIKey("key1"))
	assert.True(t, cfg.IsValidAPIKey("a-much-longer-key-2"))
	assert.False(t, cfg.IsValidAPIKey(""))
	assert.False(t, cfg.IsValidAPIKey("key"))
	assert.False(t, cfg.IsValidAPIKey("key10"))
	assert.False(t, cfg.IsValidAPIKey("KEY1"))

	empty := Config{}
	assert.False(t, empty.HasAPIKeys())
	assert.False(t, empty.IsValidAPIKey("key1"))

	// An empty configured key must never match.
	withEmpty := Config{APIKeys: []string{""}}
	assert.False(t, withEmpty.IsValidAPIKey(""))
}

func TestValidatePerIPRateLimit(t *testing.T) {
	cfg := DefaultConfig()
	assert.NoError(t, Validate(cfg), "disabled by default")

	cfg.PerIPRateLimitQPS = 5
	assert.Error(t, Validate(cfg), "burst is required when enabled")

	cfg.PerIPRateLimitBurst = 10
	assert.NoError(t, Validate(cfg))

	cfg.PerIPRateLimitQPS = -1
	assert.Error(t, Validate(cfg))
	cfg.PerIPRateLimitQPS = 5

	cfg.TrustedProxies = []string{"10.0.0.0/8", "192.168.1.1", "::1"}
	assert.NoError(t, Validate(cfg))
	cfg.TrustedProxies = []string{"10.0.0.0/33"}
	assert.Error(t, Validate(cfg))
	cfg.TrustedProxies = []string{"proxy.local"}
	assert.Error(t, Validate(cfg))
}

func TestMergeWithFlagsLogLevel(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LogLevel = "info"
	assert.Equal(t, "debug", MergeWithFlags(cfg, map[string]interface{}{"log-level": "debug"}).LogLevel)
	assert.Equal(t, "info", MergeWithFlags(cfg, map[string]interface{}{"log-level": ""}).LogLevel)
}
