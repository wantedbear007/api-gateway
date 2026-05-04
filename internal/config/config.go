package config

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
	"github.com/yourorg/api-gateway/internal/logger"
	"go.uber.org/zap"
)

// -----------------------------------------------------------------
// Domain types
// -----------------------------------------------------------------

type Config struct {
	Server         ServerConfig        `mapstructure:"server"`
	Redirect       RedirectConfig      `mapstructure:"redirect"`
	RateLimit      RateLimitConfig     `mapstructure:"rate_limit"`
	Auth           AuthConfig          `mapstructure:"auth"`
	Cache          CacheConfig         `mapstructure:"cache"`
	IPBlock        IPBlockConfig       `mapstructure:"ip_block"`
	CircuitBreaker CircuitBreakerConfig `mapstructure:"circuit_breaker"`
	Upstreams      []UpstreamConfig    `mapstructure:"upstreams"`
	Routes         []RouteConfig       `mapstructure:"routes"`
	Metrics        MetricsConfig       `mapstructure:"metrics"`
	Logging        LoggingConfig       `mapstructure:"logging"`
	Health         HealthConfig        `mapstructure:"health"`
}

type ServerConfig struct {
	Host         string        `mapstructure:"host"`
	Port         int           `mapstructure:"port"`
	TLS          TLSConfig     `mapstructure:"tls"`
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
	WriteTimeout time.Duration `mapstructure:"write_timeout"`
	IdleTimeout  time.Duration `mapstructure:"idle_timeout"`
	MaxBodySize  int           `mapstructure:"max_body_size"`
}

type TLSConfig struct {
	Enabled  bool   `mapstructure:"enabled"`
	CertFile string `mapstructure:"cert_file"`
	KeyFile  string `mapstructure:"key_file"`
}

type RedirectConfig struct {
	HTTPToHTTPS bool `mapstructure:"http_to_https"`
	HTTPPort    int  `mapstructure:"http_port"`
	HTTPSPort   int  `mapstructure:"https_port"`
}

type RateLimitConfig struct {
	Enabled    bool                   `mapstructure:"enabled"`
	DefaultRPS int                    `mapstructure:"default_rps"`
	Burst      int                    `mapstructure:"burst"`
	Window     time.Duration          `mapstructure:"window"`
	Strategies []RateLimitStrategy    `mapstructure:"strategies"`
}

type RateLimitStrategy struct {
	Type  string `mapstructure:"type"` // ip | api_key | user
	RPS   int    `mapstructure:"rps"`
	Burst int    `mapstructure:"burst"`
}

type AuthConfig struct {
	Enabled bool      `mapstructure:"enabled"`
	JWT     JWTConfig `mapstructure:"jwt"`
	APIKey  APIKeyConfig `mapstructure:"api_key"`
}

type JWTConfig struct {
	Enabled             bool          `mapstructure:"enabled"`
	JWKSUrl             string        `mapstructure:"jwks_url"`
	JWKSRefreshInterval time.Duration `mapstructure:"jwks_refresh_interval"`
	Issuer              string        `mapstructure:"issuer"`
	Audience            string        `mapstructure:"audience"`
}

type APIKeyConfig struct {
	Enabled bool   `mapstructure:"enabled"`
	Header  string `mapstructure:"header"`
}

type CacheConfig struct {
	Enabled    bool          `mapstructure:"enabled"`
	DefaultTTL time.Duration `mapstructure:"default_ttl"`
	MaxSize    int           `mapstructure:"max_size"`
	Redis      RedisConfig   `mapstructure:"redis"`
}

type RedisConfig struct {
	Enabled  bool   `mapstructure:"enabled"`
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

type IPBlockConfig struct {
	Enabled   bool     `mapstructure:"enabled"`
	DenyList  []string `mapstructure:"deny_list"`
	DenyCIDRs []string `mapstructure:"deny_cidrs"`
	AllowList []string `mapstructure:"allow_list"`
}

type CircuitBreakerConfig struct {
	Enabled        bool          `mapstructure:"enabled"`
	Threshold      int           `mapstructure:"threshold"`
	Timeout        time.Duration `mapstructure:"timeout"`
	MaxConcurrent  int           `mapstructure:"max_concurrent"`
}

type UpstreamConfig struct {
	Name         string        `mapstructure:"name"`
	Targets      []TargetConfig `mapstructure:"targets"`
	HealthCheck  HealthCheckConfig `mapstructure:"health_check"`
	LoadBalancer string        `mapstructure:"load_balancer"` // round_robin | weighted
	Retry        RetryConfig   `mapstructure:"retry"`
}

type TargetConfig struct {
	URL    string `mapstructure:"url"`
	Weight int    `mapstructure:"weight"`
}

type HealthCheckConfig struct {
	Enabled   bool          `mapstructure:"enabled"`
	Path      string        `mapstructure:"path"`
	Interval  time.Duration `mapstructure:"interval"`
	Timeout   time.Duration `mapstructure:"timeout"`
	Threshold int           `mapstructure:"threshold"`
}

type RetryConfig struct {
	Attempts int           `mapstructure:"attempts"`
	Delay    time.Duration `mapstructure:"delay"`
	MaxDelay time.Duration `mapstructure:"max_delay"`
}

type RouteConfig struct {
	Path              string               `mapstructure:"path"`
	Upstream          string               `mapstructure:"upstream"`
	Methods           []string             `mapstructure:"methods"`
	AuthRequired      bool                 `mapstructure:"auth_required"`
	CacheEnabled      bool                 `mapstructure:"cache_enabled"`
	CacheTTL          time.Duration        `mapstructure:"cache_ttl"`
	RateLimitOverride *RateLimitOverride   `mapstructure:"rate_limit_override"`
}

type RateLimitOverride struct {
	RPS   int `mapstructure:"rps"`
	Burst int `mapstructure:"burst"`
}

type MetricsConfig struct {
	Enabled   bool   `mapstructure:"enabled"`
	Path      string `mapstructure:"path"`
	Namespace string `mapstructure:"namespace"`
}

type LoggingConfig struct {
	Level    string `mapstructure:"level"`
	Format   string `mapstructure:"format"`
	Output   string `mapstructure:"output"`
	FilePath string `mapstructure:"file_path"`
}

type HealthConfig struct {
	PathLive   string `mapstructure:"path_live"`
	PathReady  string `mapstructure:"path_ready"`
	PathHealth string `mapstructure:"path_health"`
}

// -----------------------------------------------------------------
// Loader
// -----------------------------------------------------------------

type Loader struct {
	mu       sync.RWMutex
	current  *Config
	onChange []func(*Config)
}

func NewLoader(cfgPath string) (*Loader, error) {
	v := viper.New()
	v.SetConfigFile(cfgPath)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg, err := decode(v)
	if err != nil {
		return nil, err
	}

	l := &Loader{current: cfg}

	// Hot reload
	v.WatchConfig()
	v.OnConfigChange(func(e fsnotify.Event) {
		logger.L().Info("config file changed", zap.String("file", e.Name))
		newCfg, err := decode(v)
		if err != nil {
			logger.L().Error("hot reload failed", zap.Error(err))
			return
		}
		l.mu.Lock()
		l.current = newCfg
		handlers := l.onChange
		l.mu.Unlock()

		for _, h := range handlers {
			h(newCfg)
		}
	})

	return l, nil
}

// Get returns a pointer to the current immutable config snapshot.
func (l *Loader) Get() *Config {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.current
}

// OnChange registers a callback invoked on hot reload.
func (l *Loader) OnChange(fn func(*Config)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.onChange = append(l.onChange, fn)
}

func decode(v *viper.Viper) (*Config, error) {
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	return &cfg, nil
}
