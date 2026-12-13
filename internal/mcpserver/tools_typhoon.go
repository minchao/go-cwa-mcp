package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

type typhoonInfoInput struct {
	IncludeTracks  *bool    `json:"include_tracks,omitempty" jsonschema:"Include tropical cyclone analysis and forecast tracks from W-C0034-005 (default true)"`
	TyphoonNames   []string `json:"typhoon_names,omitempty" jsonschema:"Optional English or Chinese typhoon names to filter warnings and tracks"`
	Dataset        []string `json:"dataset,omitempty" jsonschema:"Track datasets to include: AnalysisData, ForecastData"`
	IncludeExpired bool     `json:"include_expired,omitempty" jsonschema:"Include expired typhoon warnings from W-C0034-001 (default false, active warnings only)"`
}

func registerTyphoonTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_typhoon_info",
		Description: "Get active Taiwan typhoon warnings (W-C0034-001) and tropical cyclone analysis/forecast tracks (W-C0034-005).",
		InputSchema: mustSchemaFor[typhoonInfoInput](func(sc *jsonschema.Schema) {
			setItemsEnum(sc, "dataset", "AnalysisData", "ForecastData")
		}),
		Annotations: readOnlyAnnotations("Taiwan Typhoon Warnings & Tracks"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in typhoonInfoInput) (*mcp.CallToolResult, cwaadapter.TyphoonInfoOutput, error) {
		out, err := adapter.GetTyphoonInfo(ctx, cwaadapter.TyphoonInfoParams{
			IncludeTracks:  in.IncludeTracks,
			TyphoonNames:   in.TyphoonNames,
			Dataset:        in.Dataset,
			IncludeExpired: in.IncludeExpired,
		})
		return nil, out, err
	})
}
