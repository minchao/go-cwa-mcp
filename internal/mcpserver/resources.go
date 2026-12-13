package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

const (
	ResourceCountiesURI       = "cwa://locations/counties"
	ResourceDatasetCatalogURI = "cwa://datasets/catalog"
	ResourceMannedStationsURI = "cwa://stations/manned"
)

func registerResources(s *mcp.Server, adapter *cwaadapter.Client) {
	s.AddResource(&mcp.Resource{
		URI:         ResourceCountiesURI,
		Name:        "taiwan-counties",
		Title:       "Taiwan 22 Counties & Township Forecast Dataset IDs",
		Description: "Canonical Traditional Chinese names (using 臺) for all 22 Taiwan counties/cities and their F-D0047 3-day/7-day dataset IDs.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return jsonResourceResult(req.Params.URI, map[string]any{
			"note":     "CWA Open Data API requires canonical Traditional Chinese 臺 (e.g. 臺北市, 臺中市, 臺南市, 臺東縣). Tools automatically normalize 台 to 臺.",
			"count":    len(cwaadapter.TaiwanCounties),
			"counties": cwaadapter.TaiwanCounties,
		})
	})

	s.AddResource(&mcp.Resource{
		URI:         ResourceDatasetCatalogURI,
		Name:        "cwa-datasets-catalog",
		Title:       "CWA Open Data Catalog (82 Endpoints)",
		Description: "Complete catalog of all 82 CWA Open Data API datasets implemented by minchao/go-cwa and their mapped MCP tools.",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		catalog := cwaadapter.DatasetCatalog()
		return jsonResourceResult(req.Params.URI, map[string]any{
			"count":    len(catalog),
			"datasets": catalog,
		})
	})

	// Lazy-loaded on read (never fetched during server startup) and filtered to active stations only.
	s.AddResource(&mcp.Resource{
		URI:         ResourceMannedStationsURI,
		Name:        "cwa-manned-stations",
		Title:       "Active CWA Manned Weather Stations",
		Description: "List of currently active CWA manned weather stations (C-B0074-001, 現存測站) with station IDs, names, and counties. Lazy-loaded on read.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		stations, err := adapter.GetActiveMannedStations(ctx)
		if err != nil {
			return nil, fmt.Errorf("load active manned stations: %w", err)
		}
		return jsonResourceResult(req.Params.URI, map[string]any{
			"dataset_id": "C-B0074-001",
			"status":     "現存測站",
			"count":      len(stations),
			"stations":   stations,
		})
	})
}

func jsonResourceResult(uri string, payload any) (*mcp.ReadResourceResult, error) {
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal resource %s: %w", uri, err)
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      uri,
				MIMEType: "application/json",
				Text:     string(data),
			},
		},
	}, nil
}
