package config

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
	"github.com/wenlng/go-captcha-service/internal/helper"
)

// ServiceDiscovery .
const (
	DiscoveryTypeEtcd      string = "etcd"
	DiscoveryTypeZookeeper        = "zookeeper"
	DiscoveryTypeConsul           = "consul"
	DiscoveryTypeNacos            = "nacos"
)

// Config defines the configuration structure for the application
type Config struct {
	ServiceNode int64 `json:"service_node"`

	ConfigVersion  int64  `json:"config_version"`
	ServiceName    string `json:"service_name"`
	HTTPHost       string `json:"http_host"`
	HTTPPort       string `json:"http_port"`
	GRPCHost       string `json:"grpc_host"`
	GRPCPort       string `json:"grpc_port"`
	CacheAddrs     string `json:"cache_addrs"`
	CacheUsername  string `json:"cache_username"`
	CachePassword  string `json:"cache_password"`
	CacheDB        string `json:"cache_db"`
	CacheType      string `json:"cache_type"` // redis, memory, etcd, memcache
	CacheTTL       int    `json:"cache_ttl"`  // seconds
	CacheKeyPrefix string `json:"cache_key_prefix"`
	RateLimitQPS   int    `json:"rate_limit_qps"`
	RateLimitBurst int    `json:"rate_limit_burst"`
	// PerIPRateLimitQPS limits HTTP requests per client IP (0 disables it).
	PerIPRateLimitQPS   float64 `json:"per_ip_rate_limit_qps"`
	PerIPRateLimitBurst int     `json:"per_ip_rate_limit_burst"`
	// GRPCPerIPRateLimitQPS limits gRPC calls per peer IP (0 disables it).
	// gRPC callers are usually backends, so this is separate from the HTTP
	// limit and off by default.
	GRPCPerIPRateLimitQPS   float64 `json:"grpc_per_ip_rate_limit_qps"`
	GRPCPerIPRateLimitBurst int     `json:"grpc_per_ip_rate_limit_burst"`
	// TrustedProxies lists reverse proxies (IPs or CIDRs) whose
	// X-Forwarded-For header is used to determine the client IP.
	TrustedProxies []string `json:"trusted_proxies"`
	// BindCaptchaToClientIP makes a captcha verifiable only from the client
	// IP that requested it.
	BindCaptchaToClientIP bool `json:"bind_captcha_to_client_ip"`
	EnableCors            bool `json:"enable_cors"`
	// CorsAllowedOrigins lists the only origins that may call the API
	// cross-origin; listed origins are also allowed credentials. When empty
	// (or ["*"]), any origin is allowed without credentials
	// ("Access-Control-Allow-Origin: *").
	CorsAllowedOrigins []string `json:"cors_allowed_origins"`
	APIKeys            []string `json:"api_keys"`
	AuthAPIs           []string `json:"auth_apis"`
	LogLevel           string   `json:"log_level"` // error, debug, info, none

	EnableDynamicConfig         bool   `json:"enable_dynamic_config"`
	DynamicConfigType           string `json:"dynamic_config_type"` // etcd, zookeeper, consul, nacos
	DynamicConfigAddrs          string `json:"dynamic_config_addrs"`
	DynamicConfigTTL            int    `json:"dynamic_config_ttl"`
	DynamicConfigKeepAlive      int    `json:"dynamic_config_keep_alive"`
	DynamicConfigMaxRetries     int    `json:"dynamic_config_max_retries"`
	DynamicConfigBaseRetryDelay int    `json:"dynamic_config_base_retry_delay"`
	DynamicConfigUsername       string `json:"dynamic_config_username"`
	DynamicConfigPassword       string `json:"dynamic_config_password"`
	DynamicConfigTlsServerName  string `json:"dynamic_config_tls_server_name"`
	DynamicConfigTlsAddress     string `json:"dynamic_config_tls_address"`
	DynamicConfigTlsCertFile    string `json:"dynamic_config_tls_cert_file"`
	DynamicConfigTlsKeyFile     string `json:"dynamic_config_tls_key_file"`
	DynamicConfigTlsCaFile      string `json:"dynamic_config_tls_ca_file"`

	EnableServiceDiscovery         bool   `json:"enable_service_discovery"`
	ServiceDiscoveryType           string `json:"service_discovery_type"` // etcd, zookeeper, consul, nacos
	ServiceDiscoveryAddrs          string `json:"service_discovery_addrs"`
	ServiceDiscoveryTTL            int    `json:"service_discovery_ttl"`
	ServiceDiscoveryKeepAlive      int    `json:"service_discovery_keep_alive"`
	ServiceDiscoveryMaxRetries     int    `json:"service_discovery_max_retries"`
	ServiceDiscoveryBaseRetryDelay int    `json:"service_discovery_base_retry_delay"`
	ServiceDiscoveryUsername       string `json:"service_discovery_username"`
	ServiceDiscoveryPassword       string `json:"service_discovery_password"`
	ServiceDiscoveryTlsServerName  string `json:"service_discovery_tls_server_name"`
	ServiceDiscoveryTlsAddress     string `json:"service_discovery_tls_address"`
	ServiceDiscoveryTlsCertFile    string `json:"service_discovery_tls_cert_file"`
	ServiceDiscoveryTlsKeyFile     string `json:"service_discovery_tls_key_file"`
	ServiceDiscoveryTlsCaFile      string `json:"service_discovery_tls_ca_file"`
}

// GetAuthAPIs returns the set of HTTP paths and gRPC methods that require an
// API key.
//
// Every built-in protected endpoint (see getDefaultAuthAPIs: /rate-limit, all
// /api/v1/manage/* endpoints and the gRPC GetStatusInfo/DelStatusInfo methods)
// is always included, even when auth_apis is overridden in the configuration.
// These endpoints read or change service-wide state and must never be exposed
// anonymously because an operator listed only some of them. auth_apis can
// therefore only add endpoints to the protected set, never remove one.
func (cfg *Config) GetAuthAPIs() map[string]struct{} {
	apisMap := make(map[string]struct{})

	for _, key := range getDefaultAuthAPIs() {
		apisMap[key] = struct{}{}
	}
	for _, key := range cfg.AuthAPIs {
		apisMap[key] = struct{}{}
	}

	return apisMap
}

// HasAPIKeys reports whether at least one API key is configured.
func (cfg *Config) HasAPIKeys() bool {
	return len(cfg.APIKeys) > 0
}

// IsValidAPIKey reports whether key matches one of the configured API keys.
//
// The comparison is done in constant time with respect to the key contents:
// both the candidate and every configured key are hashed with SHA-256 so that
// the compared values always have the same length, the digests are compared
// with subtle.ConstantTimeCompare, and all configured keys are checked without
// an early exit. Only the number of configured keys influences the timing.
// An empty candidate never matches.
func (cfg *Config) IsValidAPIKey(key string) bool {
	if key == "" {
		return false
	}

	candidate := sha256.Sum256([]byte(key))
	match := 0
	for _, configured := range cfg.APIKeys {
		if configured == "" {
			continue
		}
		digest := sha256.Sum256([]byte(configured))
		match |= subtle.ConstantTimeCompare(candidate[:], digest[:])
	}

	return match == 1
}

// DynamicConfig .
type DynamicConfig struct {
	Config       Config
	mu           sync.RWMutex
	hotCbsHooks  map[string]HandleHotCallbackFunc
	outputLogCbs helper.OutputLogCallback
}

// HotCallbackType ..
type HotCallbackType int

const (
	HotCallbackTypeLocalConfigFile HotCallbackType = 1
	HotCallbackTypeRemoteConfig                    = 2
)

// HandleHotCallbackFunc ..
type HandleHotCallbackFunc = func(*DynamicConfig, HotCallbackType)

// NewDynamicConfig .
func NewDynamicConfig(file string, isWatchFile bool) (*DynamicConfig, error) {
	cfg := DefaultConfig()
	var err error
	if file != "" {
		cfg, err = Load(file)
		if err != nil {
			return nil, err
		}
	}

	dc := &DynamicConfig{Config: cfg, hotCbsHooks: make(map[string]HandleHotCallbackFunc)}

	if isWatchFile {
		go dc.watchFile(file)
	}

	return dc, nil
}

// DefaultDynamicConfig .
func DefaultDynamicConfig() *DynamicConfig {
	cfg := DefaultConfig()
	return &DynamicConfig{Config: cfg, hotCbsHooks: make(map[string]HandleHotCallbackFunc)}
}

// SetOutputLogCallback Set the log out hook function
func (dc *DynamicConfig) SetOutputLogCallback(outputLogCbs helper.OutputLogCallback) {
	dc.outputLogCbs = outputLogCbs
}

// outLog ..
func (dc *DynamicConfig) outLog(logType helper.OutputLogType, message string) {
	if dc.outputLogCbs != nil {
		dc.outputLogCbs(logType, message)
	}
}

// Get retrieves the current configuration
func (dc *DynamicConfig) Get() Config {
	dc.mu.RLock()
	defer dc.mu.RUnlock()
	return dc.Config
}

// MarshalConfig ..
func (dc *DynamicConfig) MarshalConfig() (string, error) {
	dc.mu.RLock()
	cByte, err := json.Marshal(dc.Config)
	if err != nil {
		return "", err
	}
	dc.mu.RUnlock()

	return string(cByte), nil
}

// UnMarshalConfig ..
func (dc *DynamicConfig) UnMarshalConfig(str string) error {
	var config Config
	err := json.Unmarshal([]byte(str), &config)
	if err != nil {
		return err
	}

	dc.mu.Lock()
	dc.Config = config
	dc.mu.Unlock()

	return nil
}

// Update updates the configuration
func (dc *DynamicConfig) Update(cfg Config) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	dc.mu.Lock()
	defer dc.mu.Unlock()
	dc.Config = cfg
	return nil
}

// RegisterHotCallback callback when updating configuration
func (dc *DynamicConfig) RegisterHotCallback(key string, callback HandleHotCallbackFunc) {
	if _, ok := dc.hotCbsHooks[key]; !ok {
		dc.hotCbsHooks[key] = callback
	}
}

// UnRegisterHotCallback callback when updating configuration
func (dc *DynamicConfig) UnRegisterHotCallback(key string) {
	if _, ok := dc.hotCbsHooks[key]; !ok {
		delete(dc.hotCbsHooks, key)
	}
}

// HandleHotCallback .
func (dc *DynamicConfig) HandleHotCallback(hotType HotCallbackType) {
	for _, fnc := range dc.hotCbsHooks {
		if fnc != nil {
			fnc(dc, hotType)
		}
	}
}

// HotUpdate ..
func (dc *DynamicConfig) HotUpdate(cfg Config) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	dc.mu.Lock()
	defer dc.mu.Unlock()

	// Update config fields
	dc.Config.ConfigVersion = cfg.ConfigVersion
	dc.Config.APIKeys = cfg.APIKeys
	dc.Config.AuthAPIs = cfg.AuthAPIs
	dc.Config.LogLevel = cfg.LogLevel
	dc.Config.CacheAddrs = cfg.CacheAddrs
	dc.Config.CacheUsername = cfg.CacheUsername
	dc.Config.CachePassword = cfg.CachePassword
	dc.Config.CacheDB = cfg.CacheDB
	dc.Config.CacheType = cfg.CacheType
	dc.Config.CacheTTL = cfg.CacheTTL
	dc.Config.CacheKeyPrefix = cfg.CacheKeyPrefix
	dc.Config.CorsAllowedOrigins = cfg.CorsAllowedOrigins

	if cfg.RateLimitQPS > 0 {
		dc.Config.RateLimitQPS = cfg.RateLimitQPS
	}
	if cfg.RateLimitBurst > 0 {
		dc.Config.RateLimitBurst = cfg.RateLimitBurst
	}
	dc.Config.PerIPRateLimitQPS = cfg.PerIPRateLimitQPS
	dc.Config.PerIPRateLimitBurst = cfg.PerIPRateLimitBurst
	dc.Config.GRPCPerIPRateLimitQPS = cfg.GRPCPerIPRateLimitQPS
	dc.Config.GRPCPerIPRateLimitBurst = cfg.GRPCPerIPRateLimitBurst
	dc.Config.TrustedProxies = cfg.TrustedProxies
	dc.Config.BindCaptchaToClientIP = cfg.BindCaptchaToClientIP

	return nil
}

// watchFile monitors the Config file for changes
func (dc *DynamicConfig) watchFile(file string) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		dc.outLog(helper.OutputLogTypeError, fmt.Sprintf("[Config] Failed to create watcher, err: %v", err))
		return
	}
	defer watcher.Close()

	absPath, err := filepath.Abs(file)
	if err != nil {
		dc.outLog(helper.OutputLogTypeError, fmt.Sprintf("[Config] Failed to get absolute path, err: %v", err))
		return
	}
	dir := filepath.Dir(absPath)

	if err := watcher.Add(dir); err != nil {
		dc.outLog(helper.OutputLogTypeError, fmt.Sprintf("[Config] Failed to watch directory, err: %v", err))
		return
	}

	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if event.Name == absPath && (event.Op&fsnotify.Write == fsnotify.Write) {
				cfg, err := Load(file)
				if err != nil {
					dc.outLog(helper.OutputLogTypeError, fmt.Sprintf("[Config] Failed to reload Config, err: %v", err))
					continue
				}
				if err = dc.HotUpdate(cfg); err != nil {
					dc.outLog(helper.OutputLogTypeError, fmt.Sprintf("[Config] Failed to update Config, err: %v", err))
					continue
				}

				dc.HandleHotCallback(HotCallbackTypeLocalConfigFile)
				dc.outLog(helper.OutputLogTypeInfo, "[Config] Configuration reloaded successfully")
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			dc.outLog(helper.OutputLogTypeError, fmt.Sprintf("[Config] Failed to watcher, err: %v", err))
		}
	}
}

// Load reads the configuration from a file
func Load(file string) (Config, error) {
	var config Config
	data, err := os.ReadFile(file)
	if err != nil {
		return config, fmt.Errorf("failed to read Config file: %v", err)
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, fmt.Errorf("failed to parse Config file: %v", err)
	}
	return config, nil
}

// maxMemcacheTTL is the largest relative expiration (30 days, in seconds) that
// Memcached accepts; larger values are interpreted as absolute Unix timestamps.
const maxMemcacheTTL = 60 * 60 * 24 * 30

// Validate checks the configuration for validity
func Validate(config Config) error {
	if !isValidPort(config.HTTPPort) {
		return fmt.Errorf("invalid http_port: %s", config.HTTPPort)
	}
	if !isValidPort(config.GRPCPort) {
		return fmt.Errorf("invalid grpc_port: %s", config.GRPCPort)
	}

	validCacheTypes := map[string]bool{
		"redis":    true,
		"memory":   true,
		"etcd":     true,
		"memcache": true,
	}
	if !validCacheTypes[config.CacheType] {
		return fmt.Errorf("invalid cache_type: %s, must be redis, memory, etcd, or memcache", config.CacheType)
	}

	if config.CacheType != "" && config.CacheType != "memory" {
		if !isValidAddrs(config.CacheAddrs) {
			return fmt.Errorf("invalid cache_addrs: %s", config.CacheAddrs)
		}
	}

	if config.CacheTTL <= 0 {
		return fmt.Errorf("cache_ttl must be positive: %d", config.CacheTTL)
	}
	// Memcached treats an expiration above 30 days as an absolute Unix
	// timestamp, so a larger relative TTL would make every entry expire at once.
	if config.CacheType == "memcache" && config.CacheTTL > maxMemcacheTTL {
		return fmt.Errorf("cache_ttl must not exceed %d seconds (30 days) for memcache: %d", maxMemcacheTTL, config.CacheTTL)
	}

	validDiscoveryTypes := map[string]bool{
		"etcd":      true,
		"zookeeper": true,
		"consul":    true,
		"nacos":     true,
	}
	if config.ServiceDiscoveryType != "" && !validDiscoveryTypes[config.ServiceDiscoveryType] {
		return fmt.Errorf("invalid service_discovery_type: %s, must be etcd, zookeeper, consul, or nacos", config.ServiceDiscoveryType)
	}
	if config.ServiceDiscoveryType != "" && !isValidAddrs(config.ServiceDiscoveryAddrs) {
		return fmt.Errorf("invalid service_discovery_addrs: %s", config.ServiceDiscoveryAddrs)
	}

	if config.DynamicConfigType != "" && !validDiscoveryTypes[config.DynamicConfigType] {
		return fmt.Errorf("invalid dynamic_config_type: %s, must be etcd, zookeeper, consul, or nacos", config.DynamicConfigType)
	}
	if config.DynamicConfigType != "" && !isValidAddrs(config.DynamicConfigAddrs) {
		return fmt.Errorf("invalid dynamic_config_addrs: %s", config.DynamicConfigAddrs)
	}

	if config.RateLimitQPS <= 0 {
		return fmt.Errorf("rate_limit_qps must be positive: %d", config.RateLimitQPS)
	}
	if config.RateLimitBurst <= 0 {
		return fmt.Errorf("rate_limit_burst must be positive: %d", config.RateLimitBurst)
	}
	if config.PerIPRateLimitQPS < 0 {
		return fmt.Errorf("per_ip_rate_limit_qps must not be negative: %v", config.PerIPRateLimitQPS)
	}
	if config.PerIPRateLimitQPS > 0 && config.PerIPRateLimitBurst <= 0 {
		return fmt.Errorf("per_ip_rate_limit_burst must be positive when per_ip_rate_limit_qps is set: %d", config.PerIPRateLimitBurst)
	}
	if config.GRPCPerIPRateLimitQPS < 0 {
		return fmt.Errorf("grpc_per_ip_rate_limit_qps must not be negative: %v", config.GRPCPerIPRateLimitQPS)
	}
	if config.GRPCPerIPRateLimitQPS > 0 && config.GRPCPerIPRateLimitBurst <= 0 {
		return fmt.Errorf("grpc_per_ip_rate_limit_burst must be positive when grpc_per_ip_rate_limit_qps is set: %d", config.GRPCPerIPRateLimitBurst)
	}
	if err := validateTrustedProxies(config.TrustedProxies); err != nil {
		return err
	}

	if len(config.APIKeys) > 0 {
		for _, key := range config.APIKeys {
			if key == "" {
				return fmt.Errorf("api_keys contain empty key")
			}
		}
	}

	return nil
}

// isValidPort checks if a port number is valid
func isValidPort(port string) bool {
	p, err := strconv.Atoi(port)
	return err == nil && p > 0 && p <= 65535
}

// isValidAddrs checks if addresses are valid
func isValidAddrs(addrs string) bool {
	if addrs == "" {
		return false
	}
	addrRegex := regexp.MustCompile(`^([a-zA-Z0-9.-]+:[0-9]+)(,[a-zA-Z0-9.-]+:[0-9]+)*$`)
	return addrRegex.MatchString(addrs)
}

// MergeWithFlags merges command-line flags into the configuration
func MergeWithFlags(config Config, flags map[string]interface{}) Config {
	if v, ok := flags["http-host"].(string); ok && v != "" {
		config.HTTPHost = v
	}
	if v, ok := flags["http-port"].(string); ok && v != "" {
		config.HTTPPort = v
	}
	if v, ok := flags["service-name"].(string); ok && v != "" {
		config.ServiceName = v
	}
	if v, ok := flags["service-node"].(int64); ok && v > 0 {
		config.ServiceNode = v
	}
	if v, ok := flags["grpc-host"].(string); ok && v != "" {
		config.GRPCHost = v
	}
	if v, ok := flags["grpc-port"].(string); ok && v != "" {
		config.GRPCPort = v
	}
	if v, ok := flags["cache-addrs"].(string); ok && v != "" {
		config.CacheAddrs = v
	}
	if v, ok := flags["cache-db"].(string); ok && v != "" {
		config.CacheDB = v
	}
	if v, ok := flags["cache-username"].(string); ok && v != "" {
		config.CacheUsername = v
	}
	if v, ok := flags["cache-password"].(string); ok && v != "" {
		config.CachePassword = v
	}
	if v, ok := flags["cache-type"].(string); ok && v != "" {
		config.CacheType = v
	}
	if v, ok := flags["cache-ttl"].(int); ok && v != 0 {
		config.CacheTTL = v
	}
	if v, ok := flags["cache-key-prefix"].(string); ok && v != "" {
		config.CacheKeyPrefix = v
	}

	/////
	if v, ok := flags["enable-dynamic-config"].(string); ok && !config.EnableDynamicConfig {
		config.EnableDynamicConfig = v == "true"
	}
	if v, ok := flags["dynamic-config-type"].(string); ok && v != "" {
		config.DynamicConfigType = v
	}
	if v, ok := flags["dynamic-config-addrs"].(string); ok && v != "" {
		config.DynamicConfigAddrs = v
	}
	if v, ok := flags["dynamic-config-ttl"].(int); ok && v != 0 {
		config.DynamicConfigTTL = v
	}
	if v, ok := flags["dynamic-config-keep-alive"].(int); ok && v != 0 {
		config.DynamicConfigKeepAlive = v
	}
	if v, ok := flags["dynamic-config-max-retries"].(int); ok && v != 0 {
		config.DynamicConfigMaxRetries = v
	}
	if v, ok := flags["dynamic-config-base-retry-delay"].(int); ok && v != 0 {
		config.DynamicConfigBaseRetryDelay = v
	}
	if v, ok := flags["dynamic-config-username"].(string); ok && v != "" {
		config.DynamicConfigUsername = v
	}
	if v, ok := flags["dynamic-config-password"].(string); ok && v != "" {
		config.DynamicConfigPassword = v
	}
	if v, ok := flags["dynamic-config-tls-server-name"].(string); ok && v != "" {
		config.DynamicConfigTlsServerName = v
	}
	if v, ok := flags["dynamic-config-tls-address"].(string); ok && v != "" {
		config.DynamicConfigTlsAddress = v
	}
	if v, ok := flags["dynamic-config-tls-cert-file"].(string); ok && v != "" {
		config.DynamicConfigTlsCertFile = v
	}
	if v, ok := flags["dynamic-config-tls-key-file"].(string); ok && v != "" {
		config.DynamicConfigTlsKeyFile = v
	}
	if v, ok := flags["dynamic-config-tls-ca-file"].(string); ok && v != "" {
		config.DynamicConfigTlsCaFile = v
	}

	/////
	if v, ok := flags["enable-service-discovery"].(string); ok && !config.EnableServiceDiscovery {
		config.EnableServiceDiscovery = v == "true"
	}
	if v, ok := flags["service-discovery-type"].(string); ok && v != "" {
		config.ServiceDiscoveryType = v
	}
	if v, ok := flags["service-discovery-addrs"].(string); ok && v != "" {
		config.ServiceDiscoveryAddrs = v
	}
	if v, ok := flags["service-discovery-ttl"].(int); ok && v != 0 {
		config.ServiceDiscoveryTTL = v
	}
	if v, ok := flags["service-discovery-keep-alive"].(int); ok && v != 0 {
		config.ServiceDiscoveryKeepAlive = v
	}
	if v, ok := flags["service-discovery-max-retries"].(int); ok && v != 0 {
		config.ServiceDiscoveryMaxRetries = v
	}
	if v, ok := flags["service-discovery-base-retry-delay"].(int); ok && v != 0 {
		config.ServiceDiscoveryBaseRetryDelay = v
	}
	if v, ok := flags["service-discovery-username"].(string); ok && v != "" {
		config.ServiceDiscoveryUsername = v
	}
	if v, ok := flags["service-discovery-password"].(string); ok && v != "" {
		config.ServiceDiscoveryPassword = v
	}
	if v, ok := flags["service-discovery-tls-server-name"].(string); ok && v != "" {
		config.ServiceDiscoveryTlsServerName = v
	}
	if v, ok := flags["service-discovery-tls-address"].(string); ok && v != "" {
		config.ServiceDiscoveryTlsAddress = v
	}
	if v, ok := flags["service-discovery-tls-cert-file"].(string); ok && v != "" {
		config.ServiceDiscoveryTlsCertFile = v
	}
	if v, ok := flags["service-discovery-tls-key-file"].(string); ok && v != "" {
		config.ServiceDiscoveryTlsKeyFile = v
	}
	if v, ok := flags["service-discovery-tls-ca-file"].(string); ok && v != "" {
		config.ServiceDiscoveryTlsCaFile = v
	}

	///////
	if v, ok := flags["rate-limit-qps"].(int); ok && v != 0 {
		config.RateLimitQPS = v
	}
	if v, ok := flags["rate-limit-burst"].(int); ok && v != 0 {
		config.RateLimitBurst = v
	}
	if v, ok := flags["api-keys"].(string); ok && v != "" {
		config.APIKeys = strings.Split(v, ",")
	}
	if v, ok := flags["auth-apis"].(string); ok && v != "" {
		config.AuthAPIs = strings.Split(v, ",")
	}
	if v, ok := flags["log-level"].(string); ok && v != "" {
		config.LogLevel = v
	}

	if v, ok := flags["enable-cors"].(string); ok {
		config.EnableCors = v == "true"
	}
	return config
}

func DefaultConfig() Config {
	return Config{
		ServiceName:            "go-captcha-service",
		ServiceNode:            1,
		HTTPHost:               "0.0.0.0",
		HTTPPort:               "8080",
		GRPCHost:               "0.0.0.0",
		GRPCPort:               "50051",
		CacheType:              "memory",
		CacheAddrs:             "",
		CacheDB:                "0",
		CacheTTL:               60,
		CacheKeyPrefix:         "GO_CAPTCHA_DATA:",
		EnableDynamicConfig:    false,
		EnableServiceDiscovery: false,
		RateLimitQPS:           1024,
		RateLimitBurst:         1024,
		EnableCors:             true,
		APIKeys:                make([]string, 0),
		AuthAPIs:               getDefaultAuthAPIs(),
		LogLevel:               "info",
	}
}

// validateTrustedProxies checks that every entry is an IP address or a CIDR.
func validateTrustedProxies(list []string) error {
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			if _, _, err := net.ParseCIDR(item); err != nil {
				return fmt.Errorf("invalid trusted_proxies entry: %q", item)
			}
		} else if net.ParseIP(item) == nil {
			return fmt.Errorf("invalid trusted_proxies entry: %q", item)
		}
	}
	return nil
}

// getDefaultAuthAPIs ..
func getDefaultAuthAPIs() []string {
	return []string{
		// http
		"/rate-limit",
		"/api/v1/manage/get-status-info",
		"/api/v1/manage/del-status-info",
		"/api/v1/manage/upload-resource",
		"/api/v1/manage/delete-resource",
		"/api/v1/manage/get-resource-list",
		"/api/v1/manage/get-config",
		"/api/v1/manage/update-hot-config",
		// grpc
		"/gocaptcha.GoCaptchaService/GetStatusInfo",
		"/gocaptcha.GoCaptchaService/DelStatusInfo",
	}
}
