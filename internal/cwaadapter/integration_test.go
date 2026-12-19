//go:build integration

package cwaadapter

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func newIntegrationClient(t *testing.T) *Client {
	t.Helper()
	apiKey := strings.TrimSpace(os.Getenv("CWA_API_KEY"))
	if apiKey == "" {
		t.Skip("CWA_API_KEY not set; skipping live CWA API integration test")
	}
	client, err := NewClient(Options{
		APIKey:       apiKey,
		Timeout:      20 * time.Second,
		CacheEnabled: true,
	})
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	return client
}

func TestIntegrationLiveCWAEndpoints(t *testing.T) {
	client := newIntegrationClient(t)
	ctx := context.Background()

	// Always-populated datasets: verify decode + non-empty results.
	t.Run("36h_forecast", func(t *testing.T) {
		out, err := client.Get36HourForecast(ctx, Forecast36hParams{Counties: []string{"臺北市"}})
		if err != nil {
			t.Fatalf("Get36HourForecast error: %v", err)
		}
		if out.Count == 0 || len(out.Locations) == 0 {
			t.Fatalf("expected non-empty 36h forecast for 臺北市, got %+v", out)
		}
	})

	t.Run("township_forecast_3d_and_7d", func(t *testing.T) {
		out3d, err := client.GetTownshipForecast(ctx, TownshipForecastParams{
			Counties: []string{"臺北市"},
			Towns:    []string{"大安區"},
			Range:    "3d",
		})
		if err != nil {
			t.Fatalf("GetTownshipForecast(3d) error: %v", err)
		}
		if out3d.Count == 0 {
			t.Fatalf("expected non-empty 3d township forecast for 臺北市大安區")
		}

		out7d, err := client.GetTownshipForecast(ctx, TownshipForecastParams{
			Counties: []string{"臺北市"},
			Towns:    []string{"大安區"},
			Range:    "7d",
		})
		if err != nil {
			t.Fatalf("GetTownshipForecast(7d) error: %v", err)
		}
		if out7d.Count == 0 {
			t.Fatalf("expected non-empty 7d township forecast for 臺北市大安區")
		}
	})

	t.Run("station_weather_auto_and_synoptic", func(t *testing.T) {
		for _, src := range []string{"auto", "synoptic"} {
			out, err := client.GetStationWeather(ctx, StationWeatherParams{
				Source: src,
				County: "臺北市",
				Limit:  5,
			})
			if err != nil {
				t.Fatalf("GetStationWeather(%s) error: %v", src, err)
			}
			if out.Returned == 0 {
				t.Fatalf("expected non-empty %s station weather in 臺北市", src)
			}
		}
	})

	t.Run("station_rainfall", func(t *testing.T) {
		out, err := client.GetStationRainfall(ctx, StationRainfallParams{
			County: "臺北市",
			Limit:  5,
		})
		if err != nil {
			t.Fatalf("GetStationRainfall error: %v", err)
		}
		if out.Returned == 0 {
			t.Fatalf("expected non-empty rainfall stations in 臺北市")
		}
	})

	t.Run("search_stations_all", func(t *testing.T) {
		out, err := client.SearchStations(ctx, SearchStationsParams{
			Type:   "all",
			County: "臺北市",
			Limit:  5,
		})
		if err != nil {
			t.Fatalf("SearchStations error: %v", err)
		}
		if out.Returned == 0 {
			t.Fatalf("expected non-empty stations in 臺北市")
		}
	})

	t.Run("tide_forecast", func(t *testing.T) {
		out, err := client.GetTideForecast(ctx, TideForecastParams{
			Locations: []string{"宜蘭縣南澳鄉"},
			Limit:     2,
		})
		if err != nil {
			t.Fatalf("GetTideForecast error: %v", err)
		}
		if out.Count == 0 {
			t.Fatalf("expected non-empty tide forecast")
		}
	})

	t.Run("marine_observations", func(t *testing.T) {
		out, err := client.GetMarineObservations(ctx, MarineObservationsParams{
			Range: "48h",
			Limit: 3,
		})
		if err != nil {
			t.Fatalf("GetMarineObservations error: %v", err)
		}
		if out.Count == 0 {
			t.Fatalf("expected non-empty marine observations")
		}
	})

	t.Run("uv_index", func(t *testing.T) {
		out, err := client.GetUVIndex(ctx, UVIndexParams{Limit: 5})
		if err != nil {
			t.Fatalf("GetUVIndex error: %v", err)
		}
		if out.Returned == 0 {
			t.Fatalf("expected non-empty UV index entries")
		}
	})

	t.Run("ozone", func(t *testing.T) {
		out, err := client.GetOzone(ctx, OzoneParams{Limit: 3})
		if err != nil {
			t.Fatalf("GetOzone error: %v", err)
		}
		if len(out.Series) == 0 {
			t.Fatalf("expected non-empty ozone series")
		}
	})

	t.Run("astronomy_sun", func(t *testing.T) {
		out, err := client.GetAstronomyTimes(ctx, AstronomyTimesParams{
			Body:     "sun",
			Counties: []string{"臺北市"},
		})
		if err != nil {
			t.Fatalf("GetAstronomyTimes error: %v", err)
		}
		if out.Count == 0 {
			t.Fatalf("expected non-empty sunrise/sunset records")
		}
	})

	t.Run("climate_obs_and_monthly_avg", func(t *testing.T) {
		obsOut, err := client.GetClimateObs(ctx, ClimateObsParams{
			Dataset:    "30d_obs",
			StationIDs: []string{"466920"},
			Limit:      3,
		})
		if err != nil {
			t.Fatalf("GetClimateObs error: %v", err)
		}
		if obsOut.Count == 0 {
			t.Fatalf("expected non-empty climate obs for 466920")
		}

		avgOut, err := client.GetClimateMonthlyAverage(ctx, ClimateMonthlyAvgParams{
			StationIDs: []string{"466920"},
			Months:     []string{"1"},
			Limit:      5,
		})
		if err != nil {
			t.Fatalf("GetClimateMonthlyAverage error: %v", err)
		}
		if avgOut.Count == 0 {
			t.Fatalf("expected non-empty climate monthly avg for 466920")
		}
	})

	t.Run("datastore_raw_query", func(t *testing.T) {
		out, err := client.QueryDatastore(ctx, DatastoreQueryParams{
			DataID: "F-C0032-001",
			Params: map[string]string{"locationName": "臺北市"},
		})
		if err != nil {
			t.Fatalf("QueryDatastore error: %v", err)
		}
		if out.TotalSize == 0 || out.Data == nil {
			t.Fatalf("expected non-empty datastore payload")
		}
	})

	// Event / seasonal datasets: verify decode succeeds without requiring active events.
	t.Run("weather_warnings", func(t *testing.T) {
		out, err := client.GetWeatherWarnings(ctx, WeatherWarningsParams{})
		if err != nil {
			t.Fatalf("GetWeatherWarnings error: %v", err)
		}
		if len(out.DatasetIDs) == 0 {
			t.Fatalf("expected dataset IDs in WeatherWarningsOutput")
		}
	})

	t.Run("weather_advisories", func(t *testing.T) {
		out, err := client.GetWeatherAdvisories(ctx, WeatherAdvisoriesParams{Type: "heavy_rain"})
		if err != nil {
			t.Fatalf("GetWeatherAdvisories error: %v", err)
		}
		if out.DatasetID == "" {
			t.Fatalf("expected DatasetID in WeatherAdvisoriesOutput")
		}
	})

	t.Run("typhoon_info", func(t *testing.T) {
		out, err := client.GetTyphoonInfo(ctx, TyphoonInfoParams{})
		if err != nil {
			t.Fatalf("GetTyphoonInfo error: %v", err)
		}
		if len(out.DatasetIDs) == 0 {
			t.Fatalf("expected DatasetIDs in TyphoonInfoOutput")
		}
	})

	t.Run("earthquakes_and_tsunami", func(t *testing.T) {
		eqOut, err := client.GetEarthquakes(ctx, EarthquakesParams{Scope: "significant", Lang: "zh", Limit: 3})
		if err != nil {
			t.Fatalf("GetEarthquakes error: %v", err)
		}
		if eqOut.DatasetID == "" {
			t.Fatalf("expected DatasetID in EarthquakesOutput")
		}

		tsOut, err := client.GetTsunamiInfo(ctx, TsunamiInfoParams{Limit: 3})
		if err != nil {
			t.Fatalf("GetTsunamiInfo error: %v", err)
		}
		if tsOut.DatasetID == "" {
			t.Fatalf("expected DatasetID in TsunamiInfoOutput")
		}
	})

	t.Run("health_weather", func(t *testing.T) {
		out, err := client.GetHealthWeather(ctx, HealthWeatherParams{
			IndexType: "cold_5d",
			Counties:  []string{"臺北市"},
		})
		if err != nil {
			t.Fatalf("GetHealthWeather error: %v", err)
		}
		if out.DatasetID == "" {
			t.Fatalf("expected DatasetID in HealthWeatherOutput")
		}
	})
}
