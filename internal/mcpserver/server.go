package mcpserver

import (
	"context"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/config"
	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

// Options configures the MCP Server instance.
type Options struct {
	Version     string
	Toolsets    map[string]bool
	Logger      *slog.Logger
	ToolTimeout time.Duration
}

// New creates a configured MCP server backed by the given CWA adapter.
func New(adapter *cwaadapter.Client, opts Options) *mcp.Server {
	version := opts.Version
	if version == "" {
		version = "dev"
	}

	toolsets := opts.Toolsets
	if len(toolsets) == 0 {
		toolsets, _ = config.ParseToolsets("default")
	}

	serverOpts := &mcp.ServerOptions{
		Instructions: "Taiwan Central Weather Administration (CWA / 中央氣象署) Open Data MCP server. " +
			"County/city names automatically normalize 台 to 臺 (e.g. 台北市 -> 臺北市). " +
			"Use cwa_search_stations or cwa://locations/counties when you need station IDs or county names.",
		Logger: opts.Logger,
	}

	s := mcp.NewServer(&mcp.Implementation{
		Name:    "go-cwa-mcp",
		Version: version,
	}, serverOpts)

	toolTimeout := opts.ToolTimeout
	if toolTimeout <= 0 && adapter != nil {
		toolTimeout = adapter.ToolTimeout()
	}
	if toolTimeout > 0 {
		s.AddReceivingMiddleware(toolTimeoutMiddleware(toolTimeout))
	}

	if toolsets["forecast"] {
		registerForecastTools(s, adapter)
	}
	if toolsets["observation"] {
		registerObservationTools(s, adapter)
	}
	if toolsets["station"] {
		registerStationTools(s, adapter)
	}
	if toolsets["warning"] {
		registerWarningTools(s, adapter)
	}
	if toolsets["typhoon"] {
		registerTyphoonTools(s, adapter)
	}
	if toolsets["earthquake"] {
		registerEarthquakeTools(s, adapter)
	}
	if toolsets["marine"] {
		registerMarineTools(s, adapter)
	}
	if toolsets["environment"] {
		registerEnvironmentTools(s, adapter)
	}
	if toolsets["health"] {
		registerHealthTools(s, adapter)
	}
	if toolsets["astronomy"] {
		registerAstronomyTools(s, adapter)
	}
	if toolsets["climate"] {
		registerClimateTools(s, adapter)
	}
	if toolsets["raw"] {
		registerRawTools(s, adapter)
	}

	registerResources(s, adapter)
	registerPrompts(s)

	return s
}

func readOnlyAnnotations(title string) *mcp.ToolAnnotations {
	openWorld := true
	return &mcp.ToolAnnotations{
		Title:          title,
		ReadOnlyHint:   true,
		IdempotentHint: true,
		OpenWorldHint:  &openWorld,
	}
}

func toolTimeoutMiddleware(timeout time.Duration) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/call" || method == "resources/read" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
			return next(ctx, method, req)
		}
	}
}
