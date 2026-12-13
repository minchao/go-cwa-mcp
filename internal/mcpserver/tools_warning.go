package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

type weatherWarningsInput struct {
	Counties       []string `json:"counties,omitempty" jsonschema:"Filter by Taiwan county/city names (automatically maps warning zones like 基隆北海岸, 恆春半島, 蘭嶼綠島)"`
	Phenomena      []string `json:"phenomena,omitempty" jsonschema:"Optional warning phenomena filter, e.g. 大雨, 豪雨, 陸上強風, 低溫, 濃霧"`
	IncludeDetails *bool    `json:"include_details,omitempty" jsonschema:"Include full warning bulletin text from W-C0033-002 (default true)"`
}

type weatherAdvisoriesInput struct {
	Type           string   `json:"type" jsonschema:"CAP advisory type: heavy_rain (W-C0033-003), low_temp (W-C0033-004), high_temp (W-C0033-005), strong_wind (W-C0033-006), or dense_fog (W-C0033-010)"`
	Counties       []string `json:"counties,omitempty" jsonschema:"Filter by Taiwan county/city names"`
	Towns          []string `json:"towns,omitempty" jsonschema:"Filter by township names (not supported for dense_fog)"`
	IncludeExpired bool     `json:"include_expired,omitempty" jsonschema:"Include expired advisories (default false, active advisories only)"`
}

func registerWarningTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_weather_warnings",
		Description: "Get current Taiwan weather warnings by county (W-C0033-001) and detailed warning bulletins with affected areas (W-C0033-002).",
		Annotations: readOnlyAnnotations("Taiwan Weather Warnings & Bulletins"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in weatherWarningsInput) (*mcp.CallToolResult, cwaadapter.WeatherWarningsOutput, error) {
		out, err := adapter.GetWeatherWarnings(ctx, cwaadapter.WeatherWarningsParams{
			Counties:       in.Counties,
			Phenomena:      in.Phenomena,
			IncludeDetails: in.IncludeDetails,
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_weather_advisories",
		Description: "Get specific CAP-format weather advisories: heavy_rain, low_temp, high_temp, strong_wind, or dense_fog (W-C0033-003..010).",
		InputSchema: mustSchemaFor[weatherAdvisoriesInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "type", "heavy_rain", "low_temp", "high_temp", "strong_wind", "dense_fog")
		}),
		Annotations: readOnlyAnnotations("Taiwan CAP Weather Advisories"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in weatherAdvisoriesInput) (*mcp.CallToolResult, cwaadapter.WeatherAdvisoriesOutput, error) {
		out, err := adapter.GetWeatherAdvisories(ctx, cwaadapter.WeatherAdvisoriesParams{
			Type:           in.Type,
			Counties:       in.Counties,
			Towns:          in.Towns,
			IncludeExpired: in.IncludeExpired,
		})
		return nil, out, err
	})
}
