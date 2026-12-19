package config

import (
	"bytes"
	"errors"
	"flag"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(nil, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.Transport != TransportStdio {
		t.Errorf("Transport = %q, want %q", cfg.Transport, TransportStdio)
	}
	if cfg.Addr != DefaultAddr {
		t.Errorf("Addr = %q, want %q", cfg.Addr, DefaultAddr)
	}
	if cfg.AllowUnauthenticated {
		t.Errorf("AllowUnauthenticated = true, want false")
	}
	if cfg.Timeout != DefaultTimeout {
		t.Errorf("Timeout = %v, want %v", cfg.Timeout, DefaultTimeout)
	}
	if !cfg.CacheEnabled {
		t.Errorf("CacheEnabled = false, want true")
	}
	if cfg.CacheMaxBytes != DefaultCacheMaxBytes {
		t.Errorf("CacheMaxBytes = %d, want %d", cfg.CacheMaxBytes, DefaultCacheMaxBytes)
	}
	if cfg.MaxConcurrency != DefaultMaxConcurrency {
		t.Errorf("MaxConcurrency = %d, want %d", cfg.MaxConcurrency, DefaultMaxConcurrency)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelInfo)
	}
	if len(cfg.Toolsets) != len(DefaultToolsets) {
		t.Errorf("len(Toolsets) = %d, want %d", len(cfg.Toolsets), len(DefaultToolsets))
	}
}

func TestLoadEnvAndFlagsOverride(t *testing.T) {
	env := map[string]string{
		"CWA_API_KEY":             "CWA-SECRET-KEY",
		"CWA_MCP_TRANSPORT":       "http",
		"CWA_MCP_ADDR":            "0.0.0.0:9090",
		"CWA_MCP_AUTH_TOKEN":      "bearer-123",
		"CWA_MCP_TOOLSETS":        "all",
		"CWA_MCP_TIMEOUT":         "20s",
		"CWA_MCP_CACHE":           "false",
		"CWA_MCP_CACHE_MAX_BYTES": "32MiB",
		"CWA_MCP_MAX_CONCURRENCY": "16",
		"CWA_MCP_LOG_LEVEL":       "debug",
	}
	getenv := func(k string) string { return env[k] }

	cfg, err := Load([]string{"--addr=127.0.0.1:8888", "--toolsets=forecast,marine", "--cache-max-bytes=16MiB"}, getenv)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.APIKey != "CWA-SECRET-KEY" {
		t.Errorf("APIKey = %q, want CWA-SECRET-KEY", cfg.APIKey)
	}
	if cfg.AuthToken != "bearer-123" {
		t.Errorf("AuthToken = %q, want bearer-123", cfg.AuthToken)
	}
	if cfg.Transport != TransportHTTP {
		t.Errorf("Transport = %q, want http", cfg.Transport)
	}
	if cfg.Addr != "127.0.0.1:8888" {
		t.Errorf("Addr = %q, want flag override 127.0.0.1:8888", cfg.Addr)
	}
	if cfg.Timeout != 20*time.Second {
		t.Errorf("Timeout = %v, want 20s", cfg.Timeout)
	}
	if cfg.CacheEnabled {
		t.Errorf("CacheEnabled = true, want false")
	}
	if cfg.CacheMaxBytes != 16*1024*1024 {
		t.Errorf("CacheMaxBytes = %d, want %d", cfg.CacheMaxBytes, 16*1024*1024)
	}
	if cfg.MaxConcurrency != 16 {
		t.Errorf("MaxConcurrency = %d, want 16", cfg.MaxConcurrency)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want debug", cfg.LogLevel)
	}
	if len(cfg.Toolsets) != 2 || !cfg.Toolsets["forecast"] || !cfg.Toolsets["marine"] {
		t.Errorf("Toolsets = %v, want forecast and marine only", cfg.Toolsets)
	}
}

func TestLoadHTTPNonLoopbackAuthGuard(t *testing.T) {
	// Non-loopback without token and without --allow-unauthenticated must fail.
	for _, addr := range []string{"0.0.0.0:8080", ":8080", "[::]:8080", "192.168.1.10:8080"} {
		t.Run("reject_"+addr, func(t *testing.T) {
			_, err := Load([]string{"--transport=http", "--addr=" + addr}, func(string) string { return "" })
			if err == nil {
				t.Fatalf("expected error for non-loopback addr %q without auth token", addr)
			}
		})
	}

	// Loopback addresses work without auth token.
	for _, addr := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		t.Run("allow_loopback_"+addr, func(t *testing.T) {
			if _, err := Load([]string{"--transport=http", "--addr=" + addr}, func(string) string { return "" }); err != nil {
				t.Fatalf("unexpected error for loopback addr %q: %v", addr, err)
			}
		})
	}

	// Non-loopback works with CWA_MCP_AUTH_TOKEN.
	if _, err := Load([]string{"--transport=http", "--addr=0.0.0.0:8080"}, func(k string) string {
		if k == "CWA_MCP_AUTH_TOKEN" {
			return "secret"
		}
		return ""
	}); err != nil {
		t.Fatalf("unexpected error with auth token: %v", err)
	}

	// Non-loopback works with explicit --allow-unauthenticated.
	if _, err := Load([]string{"--transport=http", "--addr=0.0.0.0:8080", "--allow-unauthenticated"}, func(string) string { return "" }); err != nil {
		t.Fatalf("unexpected error with --allow-unauthenticated: %v", err)
	}
}

func TestLoadValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{
			name: "strict auth without API key",
			args: []string{"--strict-auth"},
		},
		{
			name: "invalid transport",
			args: []string{"--transport=sse"},
		},
		{
			name: "unknown toolset",
			args: []string{"--toolsets=forecast,unknown"},
		},
		{
			name: "invalid log level",
			args: []string{"--log-level=trace"},
		},
		{
			name: "non-positive timeout",
			args: []string{"--timeout=0s"},
		},
		{
			name: "invalid bool env CWA_MCP_STRICT_AUTH=yes",
			env:  map[string]string{"CWA_MCP_STRICT_AUTH": "yes"},
		},
		{
			name: "invalid bool env CWA_MCP_CACHE=on",
			env:  map[string]string{"CWA_MCP_CACHE": "on"},
		},
		{
			name: "invalid duration env missing unit CWA_MCP_TIMEOUT=30",
			env:  map[string]string{"CWA_MCP_TIMEOUT": "30"},
		},
		{
			name: "invalid int env CWA_MCP_MAX_CONCURRENCY=abc",
			env:  map[string]string{"CWA_MCP_MAX_CONCURRENCY": "abc"},
		},
		{
			name: "non-positive max concurrency",
			args: []string{"--max-concurrency=0"},
		},
		{
			name: "invalid byte size env CWA_MCP_CACHE_MAX_BYTES=64XB",
			env:  map[string]string{"CWA_MCP_CACHE_MAX_BYTES": "64XB"},
		},
		{
			name: "invalid byte size flag",
			args: []string{"--cache-max-bytes=0"},
		},
		{
			name: "removed --stateless flag rejected",
			args: []string{"--stateless=false"},
		},
		{
			name: "removed --session-timeout flag rejected",
			args: []string{"--session-timeout=5m"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(tc.args, func(k string) string { return tc.env[k] })
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestParseByteSize(t *testing.T) {
	cases := map[string]int64{
		"1024":   1024,
		"1024B":  1024,
		"512KiB": 512 * 1024,
		"64MiB":  64 * 1024 * 1024,
		"32MB":   32 * 1000 * 1000,
		"1GiB":   1024 * 1024 * 1024,
	}
	for in, want := range cases {
		got, err := ParseByteSize(in)
		if err != nil {
			t.Errorf("ParseByteSize(%q) unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseByteSize(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseToolsetsAll(t *testing.T) {
	ts, err := ParseToolsets("all")
	if err != nil {
		t.Fatalf("ParseToolsets(all) error: %v", err)
	}
	if len(ts) != len(AllToolsets) {
		t.Errorf("len(ts) = %d, want %d", len(ts), len(AllToolsets))
	}
}

func TestLoadHelp(t *testing.T) {
	for _, flagArg := range []string{"--help", "-h"} {
		t.Run(flagArg, func(t *testing.T) {
			var buf bytes.Buffer
			cfg, err := LoadWithUsage([]string{flagArg}, func(string) string { return "" }, &buf)
			if !errors.Is(err, flag.ErrHelp) {
				t.Fatalf("LoadWithUsage(%s) err = %v, want flag.ErrHelp", flagArg, err)
			}
			if cfg != nil {
				t.Fatalf("LoadWithUsage(%s) cfg = %+v, want nil", flagArg, cfg)
			}
			out := buf.String()
			for _, want := range []string{"Usage: cwa-mcp", "-transport", "-timeout", "CWA_API_KEY", "CWA_MCP_AUTH_TOKEN"} {
				if !strings.Contains(out, want) {
					t.Errorf("help output missing %q:\n%s", want, out)
				}
			}
		})
	}

	t.Run("help works despite invalid env var", func(t *testing.T) {
		var buf bytes.Buffer
		_, err := LoadWithUsage([]string{"--help"}, func(k string) string {
			if k == "CWA_MCP_TIMEOUT" {
				return "invalid"
			}
			return ""
		}, &buf)
		if !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("err = %v, want flag.ErrHelp", err)
		}
		if !strings.Contains(buf.String(), "Usage: cwa-mcp") {
			t.Errorf("expected usage output despite invalid env, got:\n%s", buf.String())
		}
	})
}

func TestLoadUnknownFlagHintsHelp(t *testing.T) {
	var buf bytes.Buffer
	_, err := LoadWithUsage([]string{"--does-not-exist"}, func(string) string { return "" }, &buf)
	if err == nil {
		t.Fatal("expected error for unknown flag")
	}
	if !strings.Contains(err.Error(), "--help") {
		t.Errorf("error %q should hint --help", err.Error())
	}
	if buf.Len() != 0 {
		t.Errorf("unexpected usage output on flag error: %s", buf.String())
	}
}

func TestTimeoutWarning(t *testing.T) {
	cfgDefault, err := Load(nil, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if got := cfgDefault.ToolTimeout(); got != 22500*time.Millisecond {
		t.Errorf("default ToolTimeout() = %v, want 22.5s", got)
	}
	if warn := cfgDefault.TimeoutWarning(); warn != "" {
		t.Errorf("default TimeoutWarning() = %q, want empty", warn)
	}

	cfgSafe, err := Load([]string{"--timeout=30s"}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Load(30s) error: %v", err)
	}
	if warn := cfgSafe.TimeoutWarning(); warn != "" {
		t.Errorf("30s TimeoutWarning() = %q, want empty (45s < 60s)", warn)
	}

	cfgHigh, err := Load([]string{"--timeout=40s"}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Load(40s) error: %v", err)
	}
	if got := cfgHigh.ToolTimeout(); got != 60*time.Second {
		t.Errorf("40s ToolTimeout() = %v, want 60s", got)
	}
	warn := cfgHigh.TimeoutWarning()
	if warn == "" || !strings.Contains(warn, "40s") || !strings.Contains(warn, "1m0s") {
		t.Errorf("40s TimeoutWarning() = %q, want warning mentioning 40s and 1m0s", warn)
	}
}
