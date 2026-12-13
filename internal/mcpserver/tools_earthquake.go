package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

type earthquakesInput struct {
	Scope    string   `json:"scope,omitempty" jsonschema:"Report scope: significant (default, E-A0015) or small_area (E-A0016)"`
	Lang     string   `json:"lang,omitempty" jsonschema:"Report language: zh (default, Traditional Chinese) or en (English)"`
	Areas    []string `json:"areas,omitempty" jsonschema:"Filter by affected Taiwan county/city names, e.g. 花蓮縣, 臺東縣 (ambiguous names such as 新竹 are rejected)"`
	TimeFrom string   `json:"time_from,omitempty" jsonschema:"Filter earthquakes from Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	TimeTo   string   `json:"time_to,omitempty" jsonschema:"Filter earthquakes until Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	Limit    int      `json:"limit,omitempty" jsonschema:"Maximum number of recent earthquakes to return (default 10, max 100)"`
}

type tsunamiInfoInput struct {
	Areas    []string `json:"areas,omitempty" jsonschema:"Filter by affected area names (passed to CWA after 台 -> 臺 normalization)"`
	TimeFrom string   `json:"time_from,omitempty" jsonschema:"Filter reports from Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	TimeTo   string   `json:"time_to,omitempty" jsonschema:"Filter reports until Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	Limit    int      `json:"limit,omitempty" jsonschema:"Maximum number of recent tsunami reports to return (default 10, max 100)"`
}

func registerEarthquakeTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_earthquakes",
		Description: "Get recent Taiwan felt earthquake reports (significant E-A0015 or small_area E-A0016, in zh or en), sorted newest first.",
		InputSchema: mustSchemaFor[earthquakesInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "scope", "significant", "small_area")
			setDefault(sc, "scope", "significant")
			setEnum(sc, "lang", "zh", "en")
			setDefault(sc, "lang", "zh")
			setIntRange(sc, "limit", 1, 100, 10)
		}),
		Annotations: readOnlyAnnotations("Taiwan Felt Earthquake Reports"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in earthquakesInput) (*mcp.CallToolResult, cwaadapter.EarthquakesOutput, error) {
		out, err := adapter.GetEarthquakes(ctx, cwaadapter.EarthquakesParams{
			Scope:    in.Scope,
			Lang:     in.Lang,
			Areas:    in.Areas,
			TimeFrom: in.TimeFrom,
			TimeTo:   in.TimeTo,
			Limit:    in.Limit,
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_tsunami_info",
		Description: "Get Taiwan tsunami information reports (E-A0014-001), sorted newest first.",
		InputSchema: mustSchemaFor[tsunamiInfoInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 100, 10)
		}),
		Annotations: readOnlyAnnotations("Taiwan Tsunami Information"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in tsunamiInfoInput) (*mcp.CallToolResult, cwaadapter.TsunamiInfoOutput, error) {
		out, err := adapter.GetTsunamiInfo(ctx, cwaadapter.TsunamiInfoParams{
			Areas:    in.Areas,
			TimeFrom: in.TimeFrom,
			TimeTo:   in.TimeTo,
			Limit:    in.Limit,
		})
		return nil, out, err
	})
}
