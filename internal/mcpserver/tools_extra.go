package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

type healthWeatherInput struct {
	IndexType string   `json:"index_type" jsonschema:"Health weather index: cold_5d (F-A0085-002), cold_72h (F-A0085-003), temp_diff_5d (F-A0085-004), temp_diff_72h (F-A0085-005), or heat_5d (M-A0085-001)"`
	Counties  []string `json:"counties,omitempty" jsonschema:"Filter by Taiwan county/city names"`
	Towns     []string `json:"towns,omitempty" jsonschema:"Filter by township names"`
	TimeFrom  string   `json:"time_from,omitempty" jsonschema:"Start Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	TimeTo    string   `json:"time_to,omitempty" jsonschema:"End Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
}

type astronomyTimesInput struct {
	Body     string   `json:"body,omitempty" jsonschema:"Celestial body: sun (default, A-B0062-001 sunrise/sunset) or moon (A-B0063-001 moonrise/moonset)"`
	Counties []string `json:"counties,omitempty" jsonschema:"Filter by Taiwan county/city names"`
	Dates    []string `json:"dates,omitempty" jsonschema:"Specific dates in yyyy-MM-dd format"`
	TimeFrom string   `json:"time_from,omitempty" jsonschema:"Start date in yyyy-MM-dd format (max 180-day window)"`
	TimeTo   string   `json:"time_to,omitempty" jsonschema:"End date in yyyy-MM-dd format (max 180-day window)"`
}

type climateObsInput struct {
	Dataset      string   `json:"dataset,omitempty" jsonschema:"Climate observation dataset: 30d_obs (default, C-B0024-001) or daily_rainfall (C-B0025-001)"`
	StationIDs   []string `json:"station_ids,omitempty" jsonschema:"Filter by CWA station IDs"`
	StationNames []string `json:"station_names,omitempty" jsonschema:"Filter by station names"`
	DataType     string   `json:"data_type,omitempty" jsonschema:"Optional data type filter: stationObsTimes or stationObsStatistics"`
	TimeFrom     string   `json:"time_from,omitempty" jsonschema:"Start date/timestamp (Asia/Taipei)"`
	TimeTo       string   `json:"time_to,omitempty" jsonschema:"End date/timestamp (Asia/Taipei)"`
	Limit        int      `json:"limit,omitempty" jsonschema:"Maximum recent observation rows per station (default 20, max 100)"`
}

type climateMonthlyAvgInput struct {
	StationIDs []string `json:"station_ids,omitempty" jsonschema:"Filter by CWA station IDs (use cwa_search_stations to find IDs)"`
	Months     []string `json:"months,omitempty" jsonschema:"Filter by month numbers, e.g. 1, 7, 12"`
	Elements   []string `json:"elements,omitempty" jsonschema:"Filter by climate elements, e.g. AirTemperature, Precipitation, RelativeHumidity"`
	Limit      int      `json:"limit,omitempty" jsonschema:"Maximum stations to return (default 10, max 100)"`
}

type datastoreQueryInput struct {
	DataID   string            `json:"data_id" jsonschema:"Known CWA datastore dataset ID from cwa://datasets/catalog (82 supported datasets, e.g. F-C0032-001)"`
	Params   map[string]string `json:"params,omitempty" jsonschema:"Query parameters forwarded to /api/v1/rest/datastore/{data_id} (Authorization is stripped)"`
	MaxBytes int               `json:"max_bytes,omitempty" jsonschema:"Maximum response size in bytes before returning an error (default 65536, max 262144)"`
}

func registerHealthTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_health_weather",
		Description: "Get Taiwan township health weather indices and warnings: cold injury, temperature difference, or heat injury (F-A0085-002..005, M-A0085-001).",
		InputSchema: mustSchemaFor[healthWeatherInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "index_type", "cold_5d", "cold_72h", "temp_diff_5d", "temp_diff_72h", "heat_5d")
		}),
		Annotations: readOnlyAnnotations("Taiwan Health Weather Indices"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in healthWeatherInput) (*mcp.CallToolResult, cwaadapter.HealthWeatherOutput, error) {
		out, err := adapter.GetHealthWeather(ctx, cwaadapter.HealthWeatherParams{
			IndexType: in.IndexType,
			Counties:  in.Counties,
			Towns:     in.Towns,
			TimeFrom:  in.TimeFrom,
			TimeTo:    in.TimeTo,
		})
		return nil, out, err
	})
}

func registerAstronomyTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_astronomy_times",
		Description: "Get daily sunrise/sunset (A-B0062-001) or moonrise/moonset (A-B0063-001) times by Taiwan county/city.",
		InputSchema: mustSchemaFor[astronomyTimesInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "body", "sun", "moon")
			setDefault(sc, "body", "sun")
		}),
		Annotations: readOnlyAnnotations("Taiwan Sunrise/Sunset & Moonrise/Moonset Times"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in astronomyTimesInput) (*mcp.CallToolResult, cwaadapter.AstronomyTimesOutput, error) {
		out, err := adapter.GetAstronomyTimes(ctx, cwaadapter.AstronomyTimesParams{
			Body:     in.Body,
			Counties: in.Counties,
			Dates:    in.Dates,
			TimeFrom: in.TimeFrom,
			TimeTo:   in.TimeTo,
		})
		return nil, out, err
	})
}

func registerClimateTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_climate_obs",
		Description: "Get 30-day surface station observations (C-B0024-001) or daily rainfall climate records (C-B0025-001).",
		InputSchema: mustSchemaFor[climateObsInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "dataset", "30d_obs", "daily_rainfall")
			setDefault(sc, "dataset", "30d_obs")
			setEnum(sc, "data_type", "stationObsTimes", "stationObsStatistics")
			setIntRange(sc, "limit", 1, 100, 20)
		}),
		Annotations: readOnlyAnnotations("Taiwan Climate Surface Observations & Daily Rainfall"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in climateObsInput) (*mcp.CallToolResult, cwaadapter.ClimateObsOutput, error) {
		out, err := adapter.GetClimateObs(ctx, cwaadapter.ClimateObsParams{
			Dataset:      in.Dataset,
			StationIDs:   in.StationIDs,
			StationNames: in.StationNames,
			DataType:     in.DataType,
			TimeFrom:     in.TimeFrom,
			TimeTo:       in.TimeTo,
			Limit:        in.Limit,
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_climate_monthly_avg",
		Description: "Get multi-year monthly climate normals (C-B0027-001) by station ID.",
		InputSchema: mustSchemaFor[climateMonthlyAvgInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 100, 10)
		}),
		Annotations: readOnlyAnnotations("Taiwan Monthly Climate Normals"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in climateMonthlyAvgInput) (*mcp.CallToolResult, cwaadapter.ClimateMonthlyAvgOutput, error) {
		out, err := adapter.GetClimateMonthlyAverage(ctx, cwaadapter.ClimateMonthlyAvgParams{
			StationIDs: in.StationIDs,
			Months:     in.Months,
			Elements:   in.Elements,
			Limit:      in.Limit,
		})
		return nil, out, err
	})
}

func registerRawTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_query_datastore",
		Description: "Escape-hatch tool to query any of the 82 known CWA /api/v1/rest/datastore/{data_id} endpoints with strict response size cap.",
		InputSchema: mustSchemaFor[datastoreQueryInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "max_bytes", 1, 262144, 65536)
		}),
		Annotations: readOnlyAnnotations("Raw CWA Datastore Query"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in datastoreQueryInput) (*mcp.CallToolResult, cwaadapter.DatastoreQueryOutput, error) {
		out, err := adapter.QueryDatastore(ctx, cwaadapter.DatastoreQueryParams{
			DataID:   in.DataID,
			Params:   in.Params,
			MaxBytes: in.MaxBytes,
		})
		return nil, out, err
	})
}
