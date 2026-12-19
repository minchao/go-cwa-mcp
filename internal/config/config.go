package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"

	DefaultAddr            = "127.0.0.1:8080"
	DefaultTimeout         = 15 * time.Second
	DefaultCacheMaxBytes   = 64 * 1024 * 1024 // 64 MiB
	DefaultMaxConcurrency  = 8
	DefaultLogLevel        = "info"
	DefaultShutdownTimeout = 10 * time.Second

	// ClientTimeoutLimit is the approximate tool-call deadline enforced by common MCP
	// clients such as Claude Desktop (~60s, non-configurable) and some Cursor setups.
	ClientTimeoutLimit = 60 * time.Second

	LogFormatText = "text"
	LogFormatJSON = "json"
)

// AllToolsets lists every supported toolset name in canonical order.
var AllToolsets = []string{
	"forecast",
	"observation",
	"station",
	"warning",
	"typhoon",
	"earthquake",
	"marine",
	"environment",
	"health",
	"astronomy",
	"climate",
	"raw",
}

// DefaultToolsets lists the core toolsets enabled when --toolsets=default.
var DefaultToolsets = []string{
	"forecast",
	"observation",
	"station",
	"warning",
	"typhoon",
	"earthquake",
}

// Config holds runtime configuration for the go-cwa-mcp server.
type Config struct {
	APIKey               string
	BaseURL              string
	StrictAuth           bool
	Transport            string
	Addr                 string
	AuthToken            string
	AllowUnauthenticated bool
	Toolsets             map[string]bool
	Timeout              time.Duration
	CacheEnabled         bool
	CacheMaxBytes        int64
	MaxConcurrency       int
	LogLevel             slog.Level
	LogFormat            string

	// DisableLocalhostProtection turns off the SDK's DNS rebinding check, which rejects requests
	// that arrive on a loopback address with a non-localhost Host header. Only needed when a
	// same-pod sidecar (auth proxy, service mesh) forwards traffic to 127.0.0.1.
	DisableLocalhostProtection bool
	// ShutdownDelay keeps serving after SIGTERM while /readyz reports 503, so Kubernetes can
	// remove the pod from Service endpoints before the listener closes.
	ShutdownDelay time.Duration
	// ShutdownTimeout bounds how long in-flight requests may take to finish after the delay.
	ShutdownTimeout time.Duration
}

// ToolTimeout returns the overall time budget for a single MCP tool call (1.5x the
// per-request upstream timeout).
func (c *Config) ToolTimeout() time.Duration {
	return c.Timeout + c.Timeout/2
}

// TimeoutWarning returns a startup warning if the configured timeout allows a tool call
// to reach or exceed ClientTimeoutLimit (~60s), or an empty string otherwise.
func (c *Config) TimeoutWarning() string {
	total := c.ToolTimeout()
	if total >= ClientTimeoutLimit {
		return fmt.Sprintf(
			"CWA_MCP_TIMEOUT=%s allows up to %s per tool call (1.5x), which may exceed MCP client timeouts (~%s in Claude Desktop and some Cursor setups); consider keeping --timeout below 40s",
			c.Timeout, total, ClientTimeoutLimit,
		)
	}
	return ""
}

// Load parses configuration from environment variables and CLI flags.
// CLI flags override environment variables; secrets (CWA_API_KEY, CWA_MCP_AUTH_TOKEN)
// are read strictly from environment variables.
// When -h or --help is passed, usage is written to os.Stderr and flag.ErrHelp is returned.
func Load(args []string, getenv func(string) string) (*Config, error) {
	return LoadWithUsage(args, getenv, os.Stderr)
}

// LoadWithUsage behaves like Load, writing flag usage to usageOut when -h or --help is requested.
func LoadWithUsage(args []string, getenv func(string) string, usageOut io.Writer) (*Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	var envErr error
	recordEnvErr := func(err error) {
		if envErr == nil && err != nil {
			envErr = err
		}
	}

	strictAuth, err := envBool(getenv, "CWA_MCP_STRICT_AUTH", false)
	recordEnvErr(err)
	allowUnauth, err := envBool(getenv, "CWA_MCP_ALLOW_UNAUTHENTICATED", false)
	recordEnvErr(err)
	timeout, err := envDuration(getenv, "CWA_MCP_TIMEOUT", DefaultTimeout)
	recordEnvErr(err)
	cacheEnabled, err := envBool(getenv, "CWA_MCP_CACHE", true)
	recordEnvErr(err)
	cacheMaxBytesStr := envString(getenv, "CWA_MCP_CACHE_MAX_BYTES", "")
	cacheMaxBytes := int64(DefaultCacheMaxBytes)
	if cacheMaxBytesStr != "" {
		parsed, parseErr := ParseByteSize(cacheMaxBytesStr)
		if parseErr != nil {
			recordEnvErr(fmt.Errorf("invalid CWA_MCP_CACHE_MAX_BYTES %q: %w", cacheMaxBytesStr, parseErr))
		} else {
			cacheMaxBytes = parsed
		}
	}
	maxConcurrency, err := envInt(getenv, "CWA_MCP_MAX_CONCURRENCY", DefaultMaxConcurrency)
	recordEnvErr(err)
	disableLocalhostProtection, err := envBool(getenv, "CWA_MCP_DISABLE_LOCALHOST_PROTECTION", false)
	recordEnvErr(err)
	shutdownDelay, err := envDuration(getenv, "CWA_MCP_SHUTDOWN_DELAY", 0)
	recordEnvErr(err)
	shutdownTimeout, err := envDuration(getenv, "CWA_MCP_SHUTDOWN_TIMEOUT", DefaultShutdownTimeout)
	recordEnvErr(err)

	cfg := &Config{
		APIKey:               strings.TrimSpace(getenv("CWA_API_KEY")),
		BaseURL:              strings.TrimSpace(getenv("CWA_BASE_URL")),
		StrictAuth:           strictAuth,
		Transport:            envString(getenv, "CWA_MCP_TRANSPORT", TransportStdio),
		Addr:                 envString(getenv, "CWA_MCP_ADDR", DefaultAddr),
		AuthToken:            strings.TrimSpace(getenv("CWA_MCP_AUTH_TOKEN")),
		AllowUnauthenticated: allowUnauth,
		Timeout:              timeout,
		CacheEnabled:         cacheEnabled,
		CacheMaxBytes:        cacheMaxBytes,
		MaxConcurrency:       maxConcurrency,
		LogFormat:            envString(getenv, "CWA_MCP_LOG_FORMAT", LogFormatText),

		DisableLocalhostProtection: disableLocalhostProtection,
		ShutdownDelay:              shutdownDelay,
		ShutdownTimeout:            shutdownTimeout,
	}

	toolsetsSpec := envString(getenv, "CWA_MCP_TOOLSETS", "default")
	logLevelStr := envString(getenv, "CWA_MCP_LOG_LEVEL", DefaultLogLevel)
	cacheMaxBytesFlag := ""

	fs := flag.NewFlagSet("cwa-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	fs.BoolVar(&cfg.StrictAuth, "strict-auth", cfg.StrictAuth, "Exit immediately if CWA_API_KEY is not set")
	fs.StringVar(&cfg.Transport, "transport", cfg.Transport, "MCP transport: stdio or http")
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address when transport=http")
	fs.BoolVar(&cfg.AllowUnauthenticated, "allow-unauthenticated", cfg.AllowUnauthenticated, "Allow HTTP mode to listen on non-loopback address without CWA_MCP_AUTH_TOKEN")
	fs.StringVar(&toolsetsSpec, "toolsets", toolsetsSpec, "Enabled toolsets: default, all, or comma-separated names")
	fs.DurationVar(&cfg.Timeout, "timeout", cfg.Timeout, "Timeout for each upstream CWA API HTTP request")
	fs.BoolVar(&cfg.CacheEnabled, "cache", cfg.CacheEnabled, "Enable bounded in-memory TTL cache")
	fs.StringVar(&cacheMaxBytesFlag, "cache-max-bytes", cacheMaxBytesFlag, "Maximum memory budget for the in-memory LRU cache (e.g. 64MiB, 32MB, 67108864)")
	fs.IntVar(&cfg.MaxConcurrency, "max-concurrency", cfg.MaxConcurrency, "Maximum concurrent outbound requests to the CWA API")
	fs.StringVar(&logLevelStr, "log-level", logLevelStr, "Log level: debug, info, warn, error")
	fs.StringVar(&cfg.LogFormat, "log-format", cfg.LogFormat, "Log format: text or json")
	fs.BoolVar(&cfg.DisableLocalhostProtection, "disable-localhost-protection", cfg.DisableLocalhostProtection, "Disable DNS rebinding protection for requests arriving on loopback (only for same-pod sidecar proxies)")
	fs.DurationVar(&cfg.ShutdownDelay, "shutdown-delay", cfg.ShutdownDelay, "HTTP mode: keep serving this long after SIGTERM while /readyz returns 503")
	fs.DurationVar(&cfg.ShutdownTimeout, "shutdown-timeout", cfg.ShutdownTimeout, "HTTP mode: maximum time to wait for in-flight requests during shutdown")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if usageOut != nil {
				writeUsage(usageOut, fs)
			}
			return nil, flag.ErrHelp
		}
		return nil, fmt.Errorf("%w (run with --help for usage)", err)
	}

	if envErr != nil {
		return nil, envErr
	}

	if strings.TrimSpace(cacheMaxBytesFlag) != "" {
		parsed, err := ParseByteSize(cacheMaxBytesFlag)
		if err != nil {
			return nil, fmt.Errorf("invalid --cache-max-bytes %q: %w", cacheMaxBytesFlag, err)
		}
		cfg.CacheMaxBytes = parsed
	}

	cfg.Transport = strings.ToLower(strings.TrimSpace(cfg.Transport))
	if cfg.Transport != TransportStdio && cfg.Transport != TransportHTTP {
		return nil, fmt.Errorf("invalid transport %q: must be %q or %q", cfg.Transport, TransportStdio, TransportHTTP)
	}

	if cfg.Timeout <= 0 {
		return nil, errors.New("timeout must be positive")
	}

	if cfg.CacheMaxBytes <= 0 {
		return nil, errors.New("cache-max-bytes must be positive")
	}

	if cfg.MaxConcurrency <= 0 {
		return nil, errors.New("max-concurrency must be positive")
	}

	cfg.LogFormat = strings.ToLower(strings.TrimSpace(cfg.LogFormat))
	if cfg.LogFormat != LogFormatText && cfg.LogFormat != LogFormatJSON {
		return nil, fmt.Errorf("invalid log-format %q: must be %q or %q", cfg.LogFormat, LogFormatText, LogFormatJSON)
	}

	if cfg.ShutdownDelay < 0 {
		return nil, errors.New("shutdown-delay must not be negative")
	}
	if cfg.ShutdownTimeout <= 0 {
		return nil, errors.New("shutdown-timeout must be positive")
	}

	toolsets, err := ParseToolsets(toolsetsSpec)
	if err != nil {
		return nil, err
	}
	cfg.Toolsets = toolsets

	level, err := parseLogLevel(logLevelStr)
	if err != nil {
		return nil, err
	}
	cfg.LogLevel = level

	if cfg.StrictAuth && cfg.APIKey == "" {
		return nil, errors.New("CWA_API_KEY is required when strict-auth is enabled (register at https://opendata.cwa.gov.tw/)")
	}

	if cfg.Transport == TransportHTTP {
		isLoopback, err := isLoopbackAddr(cfg.Addr)
		if err != nil {
			return nil, fmt.Errorf("invalid addr %q: %w", cfg.Addr, err)
		}
		if !isLoopback && cfg.AuthToken == "" && !cfg.AllowUnauthenticated {
			return nil, fmt.Errorf("refusing to listen on non-loopback address %q without CWA_MCP_AUTH_TOKEN; set CWA_MCP_AUTH_TOKEN or explicitly pass --allow-unauthenticated", cfg.Addr)
		}
	}

	return cfg, nil
}

func writeUsage(w io.Writer, fs *flag.FlagSet) {
	_, _ = fmt.Fprintln(w, "Usage: cwa-mcp [flags]")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "Taiwan Central Weather Administration (CWA) Open Data MCP server.")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "Flags (override corresponding CWA_MCP_* environment variables):")
	fs.SetOutput(w)
	fs.PrintDefaults()
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "Environment-only variables:")
	_, _ = fmt.Fprintln(w, "  CWA_API_KEY         CWA Open Data authorization key (https://opendata.cwa.gov.tw/)")
	_, _ = fmt.Fprintln(w, "  CWA_MCP_AUTH_TOKEN  Bearer token required for /mcp in HTTP mode")
	_, _ = fmt.Fprintln(w, "  CWA_BASE_URL        Optional override for CWA API base URL")
}

func isLoopbackAddr(addr string) (bool, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false, err
	}
	if port == "" {
		return false, errors.New("missing port")
	}
	if host == "" {
		// ":8080" binds all interfaces, not loopback.
		return false, nil
	}
	if strings.EqualFold(host, "localhost") {
		return true, nil
	}
	// Hostnames other than "localhost" may resolve to any interface, so treat them as non-loopback.
	ip, parseErr := netip.ParseAddr(host)
	return parseErr == nil && ip.IsLoopback(), nil
}

// ParseByteSize parses a byte size string such as "67108864", "64MiB", "64MB", "512KiB", or "1GiB".
func ParseByteSize(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("empty byte size")
	}

	// Split numeric prefix and optional unit suffix.
	i := 0
	for i < len(s) && (s[i] >= '0' && s[i] <= '9') {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("expected positive number with optional unit (e.g. 64MiB)")
	}

	num, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil || num <= 0 {
		return 0, fmt.Errorf("size must be a positive integer")
	}

	unit := strings.ToLower(strings.TrimSpace(s[i:]))
	var mult int64
	switch unit {
	case "", "b":
		mult = 1
	case "k", "kb":
		mult = 1000
	case "kib":
		mult = 1024
	case "m", "mb":
		mult = 1000 * 1000
	case "mib":
		mult = 1024 * 1024
	case "g", "gb":
		mult = 1000 * 1000 * 1000
	case "gib":
		mult = 1024 * 1024 * 1024
	default:
		return 0, fmt.Errorf("unknown byte unit %q (supported: B, KB, KiB, MB, MiB, GB, GiB)", s[i:])
	}

	if num > (1<<63-1)/mult {
		return 0, errors.New("byte size overflows int64")
	}
	return num * mult, nil
}

// ParseToolsets resolves a toolsets specification ("default", "all", or comma-separated names).
func ParseToolsets(spec string) (map[string]bool, error) {
	valid := make(map[string]bool, len(AllToolsets))
	for _, ts := range AllToolsets {
		valid[ts] = true
	}

	spec = strings.TrimSpace(spec)
	if spec == "" || strings.EqualFold(spec, "default") {
		res := make(map[string]bool, len(DefaultToolsets))
		for _, ts := range DefaultToolsets {
			res[ts] = true
		}
		return res, nil
	}

	res := make(map[string]bool)
	for part := range strings.SplitSeq(spec, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" {
			continue
		}
		switch name {
		case "all":
			for _, ts := range AllToolsets {
				res[ts] = true
			}
		case "default":
			for _, ts := range DefaultToolsets {
				res[ts] = true
			}
		default:
			if !valid[name] {
				return nil, fmt.Errorf("unknown toolset %q (valid: %s)", name, strings.Join(AllToolsets, ", "))
			}
			res[name] = true
		}
	}

	if len(res) == 0 {
		return nil, errors.New("at least one toolset must be enabled")
	}
	return res, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid log-level %q: must be debug, info, warn, or error", raw)
	}
}

func envString(getenv func(string) string, key, def string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(getenv func(string) string, key string, def bool) (bool, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("invalid boolean value for %s %q: %w", key, v, err)
	}
	return b, nil
}

func envInt(getenv func(string) string, key string, def int) (int, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("invalid integer value for %s %q: %w", key, v, err)
	}
	return n, nil
}

func envDuration(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid duration value for %s %q: %w", key, v, err)
	}
	return d, nil
}
