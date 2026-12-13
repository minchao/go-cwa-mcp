package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

type stationWeatherInput struct {
	Source       string   `json:"source,omitempty" jsonschema:"Observation network: auto (default, O-A0001-001 automatic stations) or synoptic (O-A0003-001 10-min synoptic stations)"`
	County       string   `json:"county,omitempty" jsonschema:"Filter stations by Taiwan county/city name, e.g. 臺北市"`
	Town         string   `json:"town,omitempty" jsonschema:"Filter stations by township/district name, e.g. 信義區"`
	StationNames []string `json:"station_names,omitempty" jsonschema:"Filter by station names (partial match supported)"`
	StationIDs   []string `json:"station_ids,omitempty" jsonschema:"Filter by exact CWA station IDs"`
	Limit        int      `json:"limit,omitempty" jsonschema:"Maximum number of stations to return (default 20, max 100)"`
}

type stationRainfallInput struct {
	County       string   `json:"county,omitempty" jsonschema:"Filter rainfall stations by Taiwan county/city name, e.g. 新北市"`
	Town         string   `json:"town,omitempty" jsonschema:"Filter rainfall stations by township/district name"`
	StationNames []string `json:"station_names,omitempty" jsonschema:"Filter by station names (partial match supported)"`
	StationIDs   []string `json:"station_ids,omitempty" jsonschema:"Filter by exact CWA rainfall station IDs"`
	Limit        int      `json:"limit,omitempty" jsonschema:"Maximum number of stations to return (default 20, max 100)"`
}

type tideForecastInput struct {
	Locations []string `json:"locations,omitempty" jsonschema:"Tide forecast location names in County+Township format, e.g. 宜蘭縣南澳鄉, 臺東縣成功鎮 (normalizes 台 to 臺)"`
	Dates     []string `json:"dates,omitempty" jsonschema:"Specific dates in yyyy-MM-dd format"`
	TimeFrom  string   `json:"time_from,omitempty" jsonschema:"Start Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	TimeTo    string   `json:"time_to,omitempty" jsonschema:"End Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	Limit     int      `json:"limit,omitempty" jsonschema:"Maximum days per location (default 7, max 31)"`
}

type marineObservationsInput struct {
	Range      string   `json:"range,omitempty" jsonschema:"Observation window: 48h (default, O-B0075-001) or 30d (O-B0075-002)"`
	StationIDs []string `json:"station_ids,omitempty" jsonschema:"Buoy or tide station IDs"`
	TimeFrom   string   `json:"time_from,omitempty" jsonschema:"Start Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	TimeTo     string   `json:"time_to,omitempty" jsonschema:"End Asia/Taipei timestamp (yyyy-MM-ddThh:mm:ss)"`
	Limit      int      `json:"limit,omitempty" jsonschema:"Maximum observations per station (default 20, max 100)"`
}

type uvIndexInput struct {
	County     string   `json:"county,omitempty" jsonschema:"Filter by Taiwan county/city name (resolved via manned/unmanned station metadata)"`
	StationIDs []string `json:"station_ids,omitempty" jsonschema:"Filter by CWA station IDs"`
	Limit      int      `json:"limit,omitempty" jsonschema:"Maximum stations to return (default 30, max 100)"`
}

type ozoneInput struct {
	Elements  []string `json:"elements,omitempty" jsonschema:"Optional ozone statistical series element names"`
	DataTimes []string `json:"data_times,omitempty" jsonschema:"Optional specific dates/timestamps"`
	Limit     int      `json:"limit,omitempty" jsonschema:"Maximum points per series (default 30, max 100)"`
}

func registerObservationTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_station_weather",
		Description: "Get real-time weather station observations (temperature, humidity, wind, pressure, weather) from CWA automatic (O-A0001-001) or synoptic (O-A0003-001) stations.",
		InputSchema: mustSchemaFor[stationWeatherInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "source", "auto", "synoptic")
			setDefault(sc, "source", "auto")
			setIntRange(sc, "limit", 1, 100, 20)
		}),
		Annotations: readOnlyAnnotations("Taiwan Weather Station Observations"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in stationWeatherInput) (*mcp.CallToolResult, cwaadapter.StationWeatherOutput, error) {
		out, err := adapter.GetStationWeather(ctx, cwaadapter.StationWeatherParams{
			Source:       in.Source,
			County:       in.County,
			Town:         in.Town,
			StationNames: in.StationNames,
			StationIDs:   in.StationIDs,
			Limit:        in.Limit,
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_station_rainfall",
		Description: "Get real-time accumulated rainfall observations (10m, 1h, 3h, 6h, 12h, 24h, 2d, 3d) from CWA automatic rainfall stations (O-A0002-001).",
		InputSchema: mustSchemaFor[stationRainfallInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 100, 20)
		}),
		Annotations: readOnlyAnnotations("Taiwan Rainfall Station Observations"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in stationRainfallInput) (*mcp.CallToolResult, cwaadapter.StationRainfallOutput, error) {
		out, err := adapter.GetStationRainfall(ctx, cwaadapter.StationRainfallParams{
			County:       in.County,
			Town:         in.Town,
			StationNames: in.StationNames,
			StationIDs:   in.StationIDs,
			Limit:        in.Limit,
		})
		return nil, out, err
	})
}

func registerMarineTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_tide_forecast",
		Description: "Get 1-month Taiwan coastal tide forecasts (high/low tide times, tide heights, lunar date) sorted chronologically (F-A0021-001).",
		InputSchema: mustSchemaFor[tideForecastInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 31, 7)
		}),
		Annotations: readOnlyAnnotations("Taiwan 1-Month Tide Forecast"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in tideForecastInput) (*mcp.CallToolResult, cwaadapter.TideForecastOutput, error) {
		out, err := adapter.GetTideForecast(ctx, cwaadapter.TideForecastParams{
			Locations: in.Locations,
			Dates:     in.Dates,
			TimeFrom:  in.TimeFrom,
			TimeTo:    in.TimeTo,
			Limit:     in.Limit,
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_marine_observations",
		Description: "Get 48-hour (O-B0075-001) or 30-day (O-B0075-002) buoy and tide station marine observations (wave height, sea temp, wind, tide).",
		InputSchema: mustSchemaFor[marineObservationsInput](func(sc *jsonschema.Schema) {
			setEnum(sc, "range", "48h", "30d")
			setDefault(sc, "range", "48h")
			setIntRange(sc, "limit", 1, 100, 20)
		}),
		Annotations: readOnlyAnnotations("Taiwan Marine & Buoy Observations"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in marineObservationsInput) (*mcp.CallToolResult, cwaadapter.MarineObservationsOutput, error) {
		out, err := adapter.GetMarineObservations(ctx, cwaadapter.MarineObservationsParams{
			Range:      in.Range,
			StationIDs: in.StationIDs,
			TimeFrom:   in.TimeFrom,
			TimeTo:     in.TimeTo,
			Limit:      in.Limit,
		})
		return nil, out, err
	})
}

func registerEnvironmentTools(s *mcp.Server, adapter *cwaadapter.Client) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_uv_index",
		Description: "Get daily maximum UV index observations across Taiwan stations (O-A0005-001), enriched with station names and counties.",
		InputSchema: mustSchemaFor[uvIndexInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 100, 30)
		}),
		Annotations: readOnlyAnnotations("Taiwan Daily Maximum UV Index"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in uvIndexInput) (*mcp.CallToolResult, cwaadapter.UVIndexOutput, error) {
		out, err := adapter.GetUVIndex(ctx, cwaadapter.UVIndexParams{
			County:     in.County,
			StationIDs: in.StationIDs,
			Limit:      in.Limit,
		})
		return nil, out, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "cwa_get_ozone",
		Description: "Get total ozone observations from the Taipei station (O-A0006-002).",
		InputSchema: mustSchemaFor[ozoneInput](func(sc *jsonschema.Schema) {
			setIntRange(sc, "limit", 1, 100, 30)
		}),
		Annotations: readOnlyAnnotations("Taipei Total Ozone Observations"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ozoneInput) (*mcp.CallToolResult, cwaadapter.OzoneOutput, error) {
		out, err := adapter.GetOzone(ctx, cwaadapter.OzoneParams{
			Elements:  in.Elements,
			DataTimes: in.DataTimes,
			Limit:     in.Limit,
		})
		return nil, out, err
	})
}
