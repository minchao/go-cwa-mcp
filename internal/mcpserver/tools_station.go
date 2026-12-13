package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

type searchStationsInput struct {
	Type           string `json:"type,omitempty" jsonschema:"Station type: all (default), manned (C-B0074-001), or unmanned (C-B0074-002)"`
	County         string `json:"county,omitempty" jsonschema:"Filter by Taiwan county/city name, e.g. 臺北市"`
	Query          string `json:"query,omitempty" jsonschema:"Search keyword matching station ID, Chinese/English station name, or address"`
	IncludeRevoked bool   `json:"include_revoked,omitempty" jsonschema:"Include revoked/historical stations (default false, active stations only)"`
	Limit          int    `json:"limit,omitempty" jsonschema:"Maximum number of stations to return (default 20, max 100)"`
}

func registerStationTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_search_stations",
		Description: "Search CWA manned (C-B0074-001) and unmanned (C-B0074-002) weather stations by county, name, or ID. Useful for resolving StationIDs.",
		InputSchema: mustSchemaFor[searchStationsInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "type", "all", "manned", "unmanned")
			setDefault(sc, "type", "all")
			setIntRange(sc, "limit", 1, 100, 20)
		}),
		Annotations: readOnlyAnnotations("Search Taiwan Weather Stations"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchStationsInput) (*mcp.CallToolResult, cwaadapter.SearchStationsOutput, error) {
		out, err := adapter.SearchStations(ctx, cwaadapter.SearchStationsParams{
			Type:           in.Type,
			County:         in.County,
			Query:          in.Query,
			IncludeRevoked: in.IncludeRevoked,
			Limit:          in.Limit,
		})
		return nil, out, err
	})
}
