package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

type forecast36hInput struct {
	Counties []string `json:"counties,omitempty" jsonschema:"Taiwan county/city names, e.g. 臺北市, 宜蘭縣 (auto-normalizes 台 to 臺 and old county names; omit for all 22 counties)"`
	Elements []string `json:"elements,omitempty" jsonschema:"Weather elements to include: Wx (weather), PoP (precipitation probability), MinT (min temp), MaxT (max temp), CI (comfort index)"`
	TimeFrom string   `json:"time_from,omitempty" jsonschema:"Filter periods starting from this Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	TimeTo   string   `json:"time_to,omitempty" jsonschema:"Filter periods ending by this Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
}

type townshipForecastInput struct {
	Counties []string `json:"counties,omitempty" jsonschema:"Taiwan county/city names (1 county -> single dataset, 2-5 counties -> F-D0047-093 township level, >5 counties or omitted -> F-D0047-089/091 nationwide county summary)"`
	Towns    []string `json:"towns,omitempty" jsonschema:"Optional township/district names, e.g. 大安區, 阿里山鄉, 板橋 (suffix optional) or 臺北市大安區. May be used without counties: the counties are inferred; names shared by several counties (e.g. 東區) need counties or a county prefix"`
	Range    string   `json:"range,omitempty" jsonschema:"Forecast horizon: 3d (default, 3-hour intervals) or 7d (1-week forecast)"`
	Elements []string `json:"elements,omitempty" jsonschema:"Optional Traditional Chinese weather elements (defaults automatically match 3d vs 7d element names)"`
	TimeFrom string   `json:"time_from,omitempty" jsonschema:"Filter periods starting from this Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	TimeTo   string   `json:"time_to,omitempty" jsonschema:"Filter periods ending by this Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
}

func registerForecastTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_36h_forecast",
		Description: "Get Taiwan 36-hour general weather forecast (F-C0032-001) by county/city.",
		InputSchema: mustSchemaFor[forecast36hInput](func(sc *jsonschema.Schema) {
			setItemsEnum(sc, "elements", "Wx", "PoP", "MinT", "MaxT", "CI")
		}),
		Annotations: readOnlyAnnotations("36-Hour Taiwan Weather Forecast"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in forecast36hInput) (*mcp.CallToolResult, cwaadapter.Forecast36hOutput, error) {
		out, err := adapter.Get36HourForecast(ctx, cwaadapter.Forecast36hParams{
			Counties: in.Counties,
			Elements: in.Elements,
			TimeFrom: in.TimeFrom,
			TimeTo:   in.TimeTo,
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_township_forecast",
		Description: "Get 3-day or 7-day township/district weather forecasts (F-D0047-001..091 and F-D0047-093) for Taiwan counties or townships (counties are inferred from towns when omitted; uses F-D0047-089/091 county summary when >5 counties, or neither counties nor towns, are specified).",
		InputSchema: mustSchemaFor[townshipForecastInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "range", "3d", "7d")
			setDefault(sc, "range", "3d")
		}),
		Annotations: readOnlyAnnotations("Taiwan Township Weather Forecast (3-Day / 7-Day)"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in townshipForecastInput) (*mcp.CallToolResult, cwaadapter.TownshipForecastOutput, error) {
		out, err := adapter.GetTownshipForecast(ctx, cwaadapter.TownshipForecastParams{
			Counties: in.Counties,
			Towns:    in.Towns,
			Range:    in.Range,
			Elements: in.Elements,
			TimeFrom: in.TimeFrom,
			TimeTo:   in.TimeTo,
		})
		return nil, out, err
	})
}
