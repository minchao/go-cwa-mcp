package cwaadapter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type handlerRoundTripper struct {
	handler http.Handler
}

func (rt handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func newMockClient(t *testing.T, cacheEnabled bool, handler http.HandlerFunc) *Client {
	t.Helper()
	return newMockClientWithOptions(t, Options{
		APIKey:       "test-key",
		BaseURL:      "https://cwa.test/",
		HTTPClient:   &http.Client{Transport: handlerRoundTripper{handler: handler}},
		CacheEnabled: cacheEnabled,
	})
}

func newMockClientWithOptions(t *testing.T, opts Options) *Client {
	t.Helper()
	if opts.APIKey == "" {
		opts.APIKey = "test-key"
	}
	if opts.BaseURL == "" {
		opts.BaseURL = "https://cwa.test/"
	}
	client, err := NewClient(opts)
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	return client
}

func TestResolveCountyAndAmbiguity(t *testing.T) {
	validCases := map[string]string{
		"台北市":      "臺北市",
		"台北":       "臺北市",
		"臺北市":      "臺北市",
		"taipei":   "臺北市",
		"新北":       "新北市",
		"台北縣":      "新北市",
		"臺北縣":      "新北市",
		"桃園縣":      "桃園市",
		"台中縣":      "臺中市",
		"台南縣":      "臺南市",
		"高雄縣":      "高雄市",
		"台中市":      "臺中市",
		"台南":       "臺南市",
		"台東":       "臺東縣",
		"馬祖":       "連江縣",
		"金門":       "金門縣",
		"嘉義市":      "嘉義市",
		"嘉義縣":      "嘉義縣",
		"新竹市":      "新竹市",
		"新竹縣":      "新竹縣",
		"  宜蘭縣  ":  "宜蘭縣",
		"miaoli":   "苗栗縣",
		"changhua": "彰化縣",
	}
	for in, want := range validCases {
		got, err := ResolveCounty(in)
		if err != nil {
			t.Errorf("ResolveCounty(%q) unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ResolveCounty(%q) = %q, want %q", in, got, want)
		}
	}

	// Ambiguous names must return error listing candidates.
	for _, amb := range []struct {
		in   string
		want []string
	}{
		{"新竹", []string{"新竹市", "新竹縣"}},
		{"hsinchu", []string{"新竹市", "新竹縣"}},
		{"嘉義", []string{"嘉義市", "嘉義縣"}},
		{"chiayi", []string{"嘉義市", "嘉義縣"}},
	} {
		_, err := ResolveCounty(amb.in)
		if err == nil {
			t.Errorf("ResolveCounty(%q) expected ambiguity error, got nil", amb.in)
			continue
		}
		for _, cand := range amb.want {
			if !strings.Contains(err.Error(), cand) {
				t.Errorf("ResolveCounty(%q) error %q missing candidate %q", amb.in, err.Error(), cand)
			}
		}
	}

	// Unknown county must fail with candidate list.
	if _, err := ResolveCounty("火星市"); err == nil || !strings.Contains(err.Error(), "臺北市") {
		t.Errorf("ResolveCounty(火星市) expected error listing valid counties, got: %v", err)
	}

	if got := NormalizePlaceName("台東縣成功鎮"); got != "臺東縣成功鎮" {
		t.Errorf("NormalizePlaceName = %q, want 臺東縣成功鎮", got)
	}
}

func TestInvalidCountyReturnsErrorInFilterTools(t *testing.T) {
	client := newMockClient(t, false, func(w http.ResponseWriter, _ *http.Request) {
		t.Fatalf("upstream API should not be called for invalid/ambiguous county")
	})

	if _, err := client.GetStationWeather(context.Background(), StationWeatherParams{County: "新竹"}); err == nil {
		t.Errorf("GetStationWeather(新竹) expected error")
	}
	if _, err := client.GetStationRainfall(context.Background(), StationRainfallParams{County: "嘉義"}); err == nil {
		t.Errorf("GetStationRainfall(嘉義) expected error")
	}
	if _, err := client.SearchStations(context.Background(), SearchStationsParams{County: "不存在縣"}); err == nil {
		t.Errorf("SearchStations(不存在縣) expected error")
	}
	if _, err := client.GetUVIndex(context.Background(), UVIndexParams{County: "新竹"}); err == nil {
		t.Errorf("GetUVIndex(新竹) expected error")
	}
}

func TestDatasetCatalogCountAndWhitelist(t *testing.T) {
	catalog := DatasetCatalog()
	if len(catalog) != 82 {
		t.Fatalf("DatasetCatalog() count = %d, want 82", len(catalog))
	}
	if !IsKnownDatasetID("F-C0032-001") {
		t.Errorf("F-C0032-001 should be in whitelist")
	}
	if IsKnownDatasetID("Z-Z9999-999") {
		t.Errorf("Z-Z9999-999 matches regex but must NOT be in 82-dataset whitelist")
	}
}

func TestTTLLRUCacheByteBound(t *testing.T) {
	// Size of each string "0123456789..." (100 bytes) + key + overhead (~181 bytes).
	// Budget 450 bytes fits 2 entries, evicts LRU on 3rd.
	cache := newTTLLRUCache(450)
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }

	val := strings.Repeat("x", 100)
	cache.Set("a", val, time.Minute)
	cache.Set("b", val, time.Minute)
	if cache.Len() != 2 {
		t.Fatalf("cache.Len() = %d, want 2 (bytes=%d)", cache.Len(), cache.Bytes())
	}
	// Touch "a" so "b" becomes LRU.
	if v, ok := cache.Get("a"); !ok || v.(string) != val {
		t.Fatalf("expected cache hit for a")
	}
	cache.Set("c", val, time.Minute)

	if cache.Bytes() > 450 {
		t.Fatalf("cache.Bytes() = %d, exceeded maxBytes 450", cache.Bytes())
	}
	if _, ok := cache.Get("b"); ok {
		t.Fatalf("expected b to be evicted")
	}
	if _, ok := cache.Get("a"); !ok {
		t.Fatalf("expected a to remain in cache")
	}

	// Entry larger than maxBytes should not be cached or evict existing items.
	cache.Set("huge", strings.Repeat("z", 1000), time.Minute)
	if _, ok := cache.Get("huge"); ok {
		t.Fatalf("expected oversized item not to be cached")
	}
	if _, ok := cache.Get("a"); !ok {
		t.Fatalf("expected existing item a to remain after oversized Set")
	}

	// Advance past TTL.
	now = now.Add(2 * time.Minute)
	if _, ok := cache.Get("a"); ok {
		t.Fatalf("expected a to expire after TTL")
	}
}

func TestSingleflightCallerCancelDoesNotFailWaiter(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var upstreamHits atomic.Int32

	client := newMockClientWithOptions(t, Options{
		APIKey:  "test-key",
		Timeout: 5 * time.Second,
		HTTPClient: &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upstreamHits.Add(1)
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				http.Error(w, "upstream cancelled", http.StatusRequestTimeout)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":"true","records":{"datasetDescription":"36h","location":[{"locationName":"臺北市","weatherElement":[]}]}}`))
		})}},
		CacheEnabled: true,
	})

	ctx1, cancel1 := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var err1, err2 error
	var out2 Forecast36hOutput

	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err1 = client.Get36HourForecast(ctx1, Forecast36hParams{Counties: []string{"臺北市"}})
	}()

	// Wait until caller 1 enters upstream fetch.
	<-started

	go func() {
		defer wg.Done()
		out2, err2 = client.Get36HourForecast(context.Background(), Forecast36hParams{Counties: []string{"臺北市"}})
	}()

	// Give caller 2 a moment to join the singleflight group, then cancel caller 1.
	time.Sleep(30 * time.Millisecond)
	cancel1()
	time.Sleep(30 * time.Millisecond)
	close(release)
	wg.Wait()

	if !errors.Is(err1, context.Canceled) {
		t.Errorf("caller 1 err = %v, want context.Canceled", err1)
	}
	if err2 != nil {
		t.Fatalf("caller 2 unexpected error after caller 1 cancelled: %v", err2)
	}
	if out2.Count != 1 || out2.Locations[0].County != "臺北市" {
		t.Fatalf("caller 2 unexpected output: %+v", out2)
	}
	if upstreamHits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1", upstreamHits.Load())
	}
}

func TestConcurrencyLimitSemaphore(t *testing.T) {
	var inFlight atomic.Int32
	var maxSeen atomic.Int32

	client := newMockClientWithOptions(t, Options{
		APIKey:         "test-key",
		MaxConcurrency: 2,
		CacheEnabled:   false,
		HTTPClient: &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			cur := inFlight.Add(1)
			for {
				prev := maxSeen.Load()
				if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(40 * time.Millisecond)
			inFlight.Add(-1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":"true","records":{"location":[]}}`))
		})}},
	})

	counties := []string{"臺北市", "新北市", "桃園市", "臺中市", "臺南市", "高雄市"}
	var wg sync.WaitGroup
	for _, county := range counties {
		wg.Add(1)
		go func(c string) {
			defer wg.Done()
			if _, err := client.Get36HourForecast(context.Background(), Forecast36hParams{Counties: []string{c}}); err != nil {
				t.Errorf("Get36HourForecast(%s) error: %v", c, err)
			}
		}(county)
	}
	wg.Wait()

	if maxSeen.Load() > 2 {
		t.Errorf("max concurrent upstream requests = %d, want <= 2", maxSeen.Load())
	}
}

func TestMissingAPIKey(t *testing.T) {
	client, err := NewClient(Options{})
	if err != nil {
		t.Fatalf("NewClient() error: %v", err)
	}
	if client.HasAPIKey() {
		t.Fatalf("HasAPIKey() = true, want false")
	}

	_, err = client.Get36HourForecast(context.Background(), Forecast36hParams{})
	if !errors.Is(err, ErrMissingAPIKey) {
		t.Fatalf("err = %v, want ErrMissingAPIKey", err)
	}
}

func TestForecast36hCachingAndRetrievedAt(t *testing.T) {
	var hits atomic.Int32
	client := newMockClient(t, true, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/v1/rest/datastore/F-C0032-001" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("locationName"); got != "臺北市" {
			t.Errorf("locationName = %q, want 臺北市", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"success": "true",
			"records": {
				"datasetDescription": "三十六小時天氣預報",
				"location": [{
					"locationName": "臺北市",
					"weatherElement": [{
						"elementName": "Wx",
						"time": [{
							"startTime": "2026-12-14 00:00:00",
							"endTime": "2026-12-14 06:00:00",
							"parameter": {"parameterName": "多雲時晴"}
						}]
					}]
				}]
			}
		}`))
	})
	client.now = func() time.Time { return time.Date(2026, 12, 14, 0, 30, 0, 0, TaipeiLocation) }

	out1, err := client.Get36HourForecast(context.Background(), Forecast36hParams{
		Counties: []string{"台北市"},
	})
	if err != nil {
		t.Fatalf("Get36HourForecast() error: %v", err)
	}
	if out1.Count != 1 || out1.Locations[0].County != "臺北市" {
		t.Fatalf("unexpected output: %+v", out1)
	}
	if out1.RetrievedAt != "2026-12-14T00:30:00+08:00" {
		t.Errorf("RetrievedAt = %q, want 2026-12-14T00:30:00+08:00", out1.RetrievedAt)
	}

	// Second call with alias "台北" should hit cache.
	_, err = client.Get36HourForecast(context.Background(), Forecast36hParams{
		Counties: []string{"台北"},
	})
	if err != nil {
		t.Fatalf("second Get36HourForecast() error: %v", err)
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1 (cached)", hits.Load())
	}
}

func TestCWASuccessFalseError(t *testing.T) {
	client := newMockClient(t, false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success": "false"}`))
	})

	_, err := client.Get36HourForecast(context.Background(), Forecast36hParams{})
	if err == nil || !strings.Contains(err.Error(), "success=") {
		t.Fatalf("expected CWA success=false error, got: %v", err)
	}
}

func TestTownshipForecastRoutingIncludingAllTaiwan(t *testing.T) {
	var seenPaths []string
	var seenElements []string
	var seenLocationNames []string
	client := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		seenPaths = append(seenPaths, r.URL.Path)
		seenElements = append(seenElements, r.URL.Query().Get("ElementName"))
		seenLocationNames = append(seenLocationNames, r.URL.Query().Get("LocationName"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"success": "true",
			"records": {
				"Locations": [{
					"DatasetDescription": "鄉鎮天氣預報",
					"LocationsName": "臺北市",
					"Dataid": "D0047-061",
					"Location": [{
						"LocationName": "大安區",
						"WeatherElement": [{
							"ElementName": "溫度",
							"Time": [{
								"DataTime": "2026-12-14T00:00:00+08:00",
								"ElementValue": [{"Temperature": "18"}]
							}]
						}]
					}]
				}]
			}
		}`))
	})

	// 1 county 3d -> F-D0047-061
	out, err := client.GetTownshipForecast(context.Background(), TownshipForecastParams{
		Counties: []string{"台北市"},
		Range:    "3d",
	})
	if err != nil {
		t.Fatalf("3d GetTownshipForecast error: %v", err)
	}
	if out.Count != 1 {
		t.Fatalf("Count = %d, want 1", out.Count)
	}
	if seenPaths[0] != "/api/v1/rest/datastore/F-D0047-061" {
		t.Errorf("3d path = %q, want /api/v1/rest/datastore/F-D0047-061", seenPaths[0])
	}
	if !strings.Contains(seenElements[0], "3小時降雨機率") {
		t.Errorf("3d default elements = %q, expected 3小時降雨機率", seenElements[0])
	}

	// 2 counties 7d -> F-D0047-093
	_, err = client.GetTownshipForecast(context.Background(), TownshipForecastParams{
		Counties: []string{"台北市", "宜蘭縣"},
		Range:    "7d",
	})
	if err != nil {
		t.Fatalf("7d multi-county GetTownshipForecast error: %v", err)
	}
	if seenPaths[1] != "/api/v1/rest/datastore/F-D0047-093" {
		t.Errorf("multi-county path = %q, want /api/v1/rest/datastore/F-D0047-093", seenPaths[1])
	}
	if !strings.Contains(seenElements[1], "12小時降雨機率") || !strings.Contains(seenElements[1], "最高溫度") {
		t.Errorf("7d default elements = %q, expected 12小時降雨機率 and 最高溫度", seenElements[1])
	}

	// >5 counties 3d -> F-D0047-089
	outMany, err := client.GetTownshipForecast(context.Background(), TownshipForecastParams{
		Counties: []string{"台北市", "新北市", "桃園市", "台中市", "台南市", "高雄市"},
		Towns:    []string{"大安區"},
		Range:    "3d",
	})
	if err != nil {
		t.Fatalf(">5 counties 3d GetTownshipForecast error: %v", err)
	}
	if seenPaths[2] != "/api/v1/rest/datastore/F-D0047-089" {
		t.Errorf(">5 counties 3d path = %q, want /api/v1/rest/datastore/F-D0047-089", seenPaths[2])
	}
	if !strings.Contains(seenLocationNames[2], "臺北市") || !strings.Contains(seenLocationNames[2], "高雄市") {
		t.Errorf(">5 counties LocationName = %q, expected canonical county names", seenLocationNames[2])
	}
	if outMany.Note == "" {
		t.Errorf("expected note explaining towns filter ignored in county-level summary")
	}

	// 0 counties 7d -> F-D0047-091 (nationwide summary)
	_, err = client.GetTownshipForecast(context.Background(), TownshipForecastParams{
		Range: "7d",
	})
	if err != nil {
		t.Fatalf("nationwide 7d GetTownshipForecast error: %v", err)
	}
	if seenPaths[3] != "/api/v1/rest/datastore/F-D0047-091" {
		t.Errorf("nationwide 7d path = %q, want /api/v1/rest/datastore/F-D0047-091", seenPaths[3])
	}
}

func TestStationWeatherMissingSentinelsToNullAndOutputBudget(t *testing.T) {
	client := newMockClientWithOptions(t, Options{
		APIKey:         "test-key",
		MaxOutputBytes: 700, // Small budget to trigger truncation
		HTTPClient: &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"Station": [
						{
							"StationId": "C0A980",
							"StationName": "社子",
							"ObsTime": {"DateTime": "2026-12-14T00:00:00+08:00"},
							"GeoInfo": {"CountyName": "臺北市", "TownName": "士林區", "StationAltitude": "12.5"},
							"WeatherElement": {
								"Weather": "-99",
								"AirTemperature": "-99",
								"RelativeHumidity": "75",
								"WindDirection": "-999",
								"WindSpeed": "3.2",
								"AirPressure": "1015.4",
								"Now": {"Precipitation": "-998"},
								"UVIndex": "X"
							}
						},
						{
							"StationId": "C0A990",
							"StationName": "大直",
							"ObsTime": {"DateTime": "2026-12-14T00:00:00+08:00"},
							"GeoInfo": {"CountyName": "臺北市", "TownName": "中山區", "StationAltitude": "20"},
							"WeatherElement": {"Weather": "晴", "AirTemperature": "21.5", "RelativeHumidity": "65"}
						},
						{
							"StationId": "C0A9A0",
							"StationName": "內湖",
							"ObsTime": {"DateTime": "2026-12-14T00:00:00+08:00"},
							"GeoInfo": {"CountyName": "臺北市", "TownName": "內湖區", "StationAltitude": "30"},
							"WeatherElement": {"Weather": "多雲", "AirTemperature": "20.1", "RelativeHumidity": "70"}
						}
					]
				}
			}`))
		})}},
	})

	out, err := client.GetStationWeather(context.Background(), StationWeatherParams{County: "台北"})
	if err != nil {
		t.Fatalf("GetStationWeather error: %v", err)
	}
	if !out.Truncated || out.TruncatedHint == "" {
		t.Fatalf("expected output to be truncated within 700-byte budget, got truncated=%v", out.Truncated)
	}
	b, _ := json.Marshal(out)
	if len(b) > 700 {
		t.Fatalf("marshaled output size = %d bytes, want <= 700", len(b))
	}
	if len(out.Stations) < 1 {
		t.Fatalf("expected at least 1 station to fit")
	}

	st := out.Stations[0]
	if st.AirTemperatureC != nil {
		t.Errorf("AirTemperatureC for sentinel -99 = %v, want nil", *st.AirTemperatureC)
	}
	if st.WindDirectionDeg != nil {
		t.Errorf("WindDirectionDeg for sentinel -999 = %v, want nil", *st.WindDirectionDeg)
	}
	if st.PrecipitationMM != nil {
		t.Errorf("PrecipitationMM for sentinel -998 = %v, want nil", *st.PrecipitationMM)
	}
	if st.UVIndex != nil {
		t.Errorf("UVIndex for sentinel X = %v, want nil", *st.UVIndex)
	}
	if st.Weather != "" {
		t.Errorf("Weather for sentinel -99 = %q, want empty", st.Weather)
	}
	if st.RelativeHumidity == nil || *st.RelativeHumidity != 75 {
		t.Errorf("RelativeHumidity = %v, want 75", st.RelativeHumidity)
	}
	if st.AirPressureHPa == nil || *st.AirPressureHPa != 1015.4 {
		t.Errorf("AirPressureHPa = %v, want 1015.4", st.AirPressureHPa)
	}
	if !strings.Contains(string(b), `"air_temperature_c":null`) {
		t.Errorf("expected null in JSON for missing air_temperature_c, got: %s", string(b))
	}
}

func TestWeatherWarningsZoneMatching(t *testing.T) {
	client := newMockClient(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/rest/datastore/W-C0033-001":
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"location": [{
						"locationName": "基隆市",
						"geocode": 10017,
						"hazardConditions": {
							"hazards": [{
								"info": {"language": "zh-TW", "phenomena": "陸上強風", "significance": "特報"},
								"validTime": {"startTime": "2026-12-14 05:00:00", "endTime": "2026-12-14 23:00:00"}
							}]
						}
					}]
				}
			}`))
		case "/api/v1/rest/datastore/W-C0033-002":
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"record": [{
						"datasetInfo": {"datasetDescription": "陸上強風特報", "issueTime": "2026-12-13 16:38:00"},
						"contents": {"content": {"contentLanguage": "zh-TW", "contentText": "東北風增強，基隆北海岸有強風。"}},
						"hazardConditions": {
							"hazards": {
								"hazard": [{
									"info": {
										"phenomena": "陸上強風",
										"significance": "特報",
										"affectedAreas": {
											"location": [{"locationName": "基隆北海岸"}, {"locationName": "恆春半島"}]
										}
									}
								}]
							}
						}
					}]
				}
			}`))
		}
	})

	out, err := client.GetWeatherWarnings(context.Background(), WeatherWarningsParams{
		Counties: []string{"基隆市"},
	})
	if err != nil {
		t.Fatalf("GetWeatherWarnings error: %v", err)
	}
	if len(out.Bulletins) != 1 {
		t.Fatalf("expected 基隆市 to match 基隆北海岸 bulletin, got %d bulletins", len(out.Bulletins))
	}
}

func TestWeatherAdvisoriesDenseFogGuard(t *testing.T) {
	client := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("TownName") != "" {
			t.Errorf("TownName should not be sent for W-C0033-010 dense_fog")
		}
		if r.URL.Query().Get("expires") != "" {
			t.Errorf("expires query param = %q, want empty (expiry filtering is performed locally)", r.URL.Query().Get("expires"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success": "true", "records": {"info": []}}`))
	})

	out, err := client.GetWeatherAdvisories(context.Background(), WeatherAdvisoriesParams{
		Type:     "dense_fog",
		Counties: []string{"金門縣"},
		Towns:    []string{"金城鎮"},
	})
	if err != nil {
		t.Fatalf("GetWeatherAdvisories error: %v", err)
	}
	if out.Note == "" {
		t.Errorf("expected note explaining TownName filter ignored for dense_fog")
	}
}

func TestIsExpiredCAPTime(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 50, 0, 0, TaipeiLocation)

	cases := []struct {
		name    string
		expires string
		want    bool
	}{
		{name: "expired RFC3339", expires: "2026-12-11T11:00:00+08:00", want: true},
		{name: "equal boundary is expired", expires: "2026-12-14T00:50:00+08:00", want: true},
		{name: "future RFC3339", expires: "2026-12-14T23:00:00+08:00", want: false},
		{name: "expired local layout", expires: "2026-12-13 23:00:00", want: true},
		{name: "future local layout", expires: "2026-12-14 06:00:00", want: false},
		{name: "empty fails open", expires: "", want: false},
		{name: "unparseable fails open", expires: "not-a-timestamp", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isExpiredCAPTime(tc.expires, now); got != tc.want {
				t.Errorf("isExpiredCAPTime(%q) = %v, want %v", tc.expires, got, tc.want)
			}
		})
	}
}

func TestWeatherAdvisoriesExpiredFiltering(t *testing.T) {
	var hits atomic.Int32
	client := newMockClient(t, true, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Query().Get("expires") != "" {
			t.Errorf("expires query param = %q, want empty", r.URL.Query().Get("expires"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"success": "true",
			"records": {
				"info": [
					{
						"event": "強風",
						"headline": "已過期特報",
						"effective": "2026-12-11T08:50:00+08:00",
						"expires": "2026-12-11T11:00:00+08:00"
					},
					{
						"event": "強風",
						"headline": "有效陸上強風特報",
						"effective": "2026-12-13T22:34:00+08:00",
						"expires": "2026-12-14T23:00:00+08:00"
					}
				]
			}
		}`))
	})
	client.now = func() time.Time { return time.Date(2026, 12, 14, 0, 50, 0, 0, TaipeiLocation) }

	// Default: exclude expired advisories.
	activeOut, err := client.GetWeatherAdvisories(context.Background(), WeatherAdvisoriesParams{
		Type:     "strong_wind",
		Counties: []string{"新北市"},
	})
	if err != nil {
		t.Fatalf("GetWeatherAdvisories(active) error: %v", err)
	}
	if activeOut.Count != 1 || activeOut.Advisories[0].Headline != "有效陸上強風特報" {
		t.Fatalf("expected only active advisory, got: %+v", activeOut)
	}

	// IncludeExpired=true: return both and reuse cached upstream response.
	allOut, err := client.GetWeatherAdvisories(context.Background(), WeatherAdvisoriesParams{
		Type:           "strong_wind",
		Counties:       []string{"新北市"},
		IncludeExpired: true,
	})
	if err != nil {
		t.Fatalf("GetWeatherAdvisories(include_expired) error: %v", err)
	}
	if allOut.Count != 2 {
		t.Fatalf("expected 2 advisories with IncludeExpired=true, got %d", allOut.Count)
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1 (cache shared between active and include_expired)", hits.Load())
	}
}

func TestTyphoonWarningsExpiredFiltering(t *testing.T) {
	var hits atomic.Int32
	client := newMockClient(t, true, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/v1/rest/datastore/W-C0034-001" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("expires") != "" {
			t.Errorf("expires query param = %q, want empty", r.URL.Query().Get("expires"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"success": "true",
			"records": {
				"info": [
					{
						"event": "颱風",
						"headline": "解除颱風警報",
						"effective": "2026-10-24T20:30:00+08:00",
						"expires": "2026-10-24T20:40:00+08:00"
					}
				]
			}
		}`))
	})
	client.now = func() time.Time { return time.Date(2026, 12, 14, 0, 50, 0, 0, TaipeiLocation) }

	includeTracks := false
	activeOut, err := client.GetTyphoonInfo(context.Background(), TyphoonInfoParams{
		IncludeTracks: &includeTracks,
	})
	if err != nil {
		t.Fatalf("GetTyphoonInfo(active) error: %v", err)
	}
	if len(activeOut.Warnings) != 0 {
		t.Fatalf("expected expired typhoon warning to be filtered out, got: %+v", activeOut.Warnings)
	}

	allOut, err := client.GetTyphoonInfo(context.Background(), TyphoonInfoParams{
		IncludeTracks:  &includeTracks,
		IncludeExpired: true,
	})
	if err != nil {
		t.Fatalf("GetTyphoonInfo(include_expired) error: %v", err)
	}
	if len(allOut.Warnings) != 1 || allOut.Warnings[0].Headline != "解除颱風警報" {
		t.Fatalf("expected expired typhoon warning with IncludeExpired=true, got: %+v", allOut.Warnings)
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1", hits.Load())
	}
}

func TestTideForecastChronologicalSorting(t *testing.T) {
	client := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("LocationName"); got != "臺東縣成功鎮" {
			t.Errorf("LocationName = %q, want 臺東縣成功鎮", got)
		}
		w.Header().Set("Content-Type", "application/json")
		// Intentionally out-of-order dates as returned by CWA F-A0021-001.
		_, _ = w.Write([]byte(`{
			"success": "true",
			"records": {
				"dataid": "F-A0021-001",
				"TideForecasts": [{
					"Location": {
						"LocationId": "10014020",
						"LocationName": "臺東縣成功鎮",
						"TimePeriods": {
							"Daily": [
								{"Date": "2027-01-09", "TideRange": "大", "Time": []},
								{"Date": "2026-12-14", "TideRange": "中", "Time": []},
								{"Date": "2026-12-15", "TideRange": "小", "Time": []}
							]
						}
					}
				}]
			}
		}`))
	})

	out, err := client.GetTideForecast(context.Background(), TideForecastParams{
		Locations: []string{"台東縣成功鎮"},
		Limit:     2,
	})
	if err != nil {
		t.Fatalf("GetTideForecast error: %v", err)
	}
	if len(out.Locations) != 1 || len(out.Locations[0].Days) != 2 {
		t.Fatalf("unexpected tide output: %+v", out)
	}
	if out.Locations[0].Days[0].Date != "2026-12-14" || out.Locations[0].Days[1].Date != "2026-12-15" {
		t.Errorf("dates not sorted chronologically before limit: %+v", out.Locations[0].Days)
	}
}

func TestUVIndexStationEnrichmentFallbackAndError(t *testing.T) {
	// 1. Manned + fallback to unmanned station enrichment.
	client := newMockClient(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/rest/datastore/O-A0005-001":
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"weatherElement": {
						"Date": "2026-12-14",
						"location": [
							{"StationID": "466920", "UVIndex": "4"},
							{"StationID": "C0A980", "UVIndex": "5"},
							{"StationID": "467410", "UVIndex": "-99"}
						]
					}
				}
			}`))
		case "/api/v1/rest/datastore/C-B0074-001":
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"data": {
						"stationStatus": {
							"station": [
								{"status": "現存測站", "StationID": "466920", "StationName": "臺北", "CountyName": "臺北市"},
								{"status": "現存測站", "StationID": "467410", "StationName": "臺南", "CountyName": "臺南市"}
							]
						}
					}
				}
			}`))
		case "/api/v1/rest/datastore/C-B0074-002":
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"data": {
						"stationStatus": {
							"station": [
								{"status": "現存測站", "StationID": "C0A980", "StationName": "社子", "CountyName": "臺北市"}
							]
						}
					}
				}
			}`))
		}
	})

	out, err := client.GetUVIndex(context.Background(), UVIndexParams{County: "台北市"})
	if err != nil {
		t.Fatalf("GetUVIndex error: %v", err)
	}
	if out.Returned != 2 {
		t.Fatalf("expected 2 Taipei stations (1 manned + 1 unmanned fallback), got %+v", out.Stations)
	}

	// Sentinel UVIndex -99 for Tainan must become nil.
	outTainan, err := client.GetUVIndex(context.Background(), UVIndexParams{County: "臺南市"})
	if err != nil {
		t.Fatalf("GetUVIndex(臺南市) error: %v", err)
	}
	if outTainan.Returned != 1 || outTainan.Stations[0].UVIndex != nil {
		t.Errorf("expected Tainan UVIndex -99 -> nil, got %+v", outTainan.Stations)
	}

	// 2. When C-B0074-001 fails and county filter is set, must return error instead of 0 rows.
	failingClient := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/rest/datastore/O-A0005-001":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":"true","records":{"weatherElement":{"Date":"2026-12-14","location":[{"StationID":"466920","UVIndex":"4"}]}}}`))
		case "/api/v1/rest/datastore/C-B0074-001":
			http.Error(w, "upstream error", http.StatusBadGateway)
		}
	})
	if _, err := failingClient.GetUVIndex(context.Background(), UVIndexParams{County: "臺北市"}); err == nil {
		t.Fatalf("expected error when station metadata fails while county filter is active")
	}
}

func TestQueryDatastoreWhitelistAndStrictSizeCap(t *testing.T) {
	client := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("Authorization") != "" || r.URL.Query().Get("authorization") != "" {
			t.Errorf("Authorization query parameter must be stripped")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success": "true", "data": "` + strings.Repeat("氣", 50) + `"}`))
	})

	// Path traversal rejected.
	if _, err := client.QueryDatastore(context.Background(), DatastoreQueryParams{DataID: "../etc/passwd"}); err == nil {
		t.Fatalf("expected invalid data_id error")
	}
	// Unknown dataset ID matching regex also rejected by 82-dataset whitelist.
	if _, err := client.QueryDatastore(context.Background(), DatastoreQueryParams{DataID: "Z-Z9999-999"}); err == nil {
		t.Fatalf("expected unknown data_id outside 82-dataset whitelist to fail")
	}

	// Oversized response returns an error instead of slicing UTF-8 / invalid JSON.
	_, err := client.QueryDatastore(context.Background(), DatastoreQueryParams{
		DataID:   "A-B0062-001",
		Params:   map[string]string{"Authorization": "leak", "CountyName": "臺北市"},
		MaxBytes: 50,
	})
	if err == nil || !strings.Contains(err.Error(), "exceeded max_bytes") {
		t.Fatalf("expected max_bytes error instead of truncated JSON, got: %v", err)
	}

	// Within max_bytes succeeds and returns valid parsed JSON data.
	out, err := client.QueryDatastore(context.Background(), DatastoreQueryParams{
		DataID:   "A-B0062-001",
		Params:   map[string]string{"Authorization": "leak", "CountyName": "臺北市"},
		MaxBytes: 1024,
	})
	if err != nil {
		t.Fatalf("QueryDatastore within limit unexpected error: %v", err)
	}
	if out.Data == nil || out.RetrievedAt == "" {
		t.Fatalf("unexpected datastore output: %+v", out)
	}
}

func TestEarthquakesSortedNewestFirst(t *testing.T) {
	client := newMockClient(t, false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"success": "true",
			"records": {
				"Earthquake": [
					{"EarthquakeNo": 100, "ReportContent": "older", "EarthquakeInfo": {"OriginTime": "2026-12-10 08:00:00", "FocalDepth": 10, "Epicenter": {"Location": "花蓮"}, "EarthquakeMagnitude": {"MagnitudeValue": 4.2}}},
					{"EarthquakeNo": 101, "ReportContent": "newer", "EarthquakeInfo": {"OriginTime": "2026-12-13 22:00:00", "FocalDepth": 15, "Epicenter": {"Location": "宜蘭"}, "EarthquakeMagnitude": {"MagnitudeValue": 5.1}}}
				]
			}
		}`))
	})

	out, err := client.GetEarthquakes(context.Background(), EarthquakesParams{Limit: 1})
	if err != nil {
		t.Fatalf("GetEarthquakes error: %v", err)
	}
	if out.Returned != 1 || out.Earthquakes[0].EarthquakeNo != 101 {
		t.Fatalf("expected newest earthquake #101, got: %+v", out.Earthquakes)
	}
	if !out.Truncated {
		t.Errorf("expected Truncated=true when total(2) > limit(1)")
	}
}

func TestTyphoonInfoNameQueryRouting(t *testing.T) {
	var seenEnglish, seenChinese []string
	client := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/rest/datastore/W-C0034-001":
			seenEnglish = append(seenEnglish, r.URL.Query().Get("typhoonName"))
			seenChinese = append(seenChinese, r.URL.Query().Get("cwaTyphoonName"))
			_, _ = w.Write([]byte(`{"success":"true","records":{"info":[]}}`))
		case "/api/v1/rest/datastore/W-C0034-005":
			_, _ = w.Write([]byte(`{"success":"true","records":{"tropicalCyclones":{"tropicalCyclone":[]}}}`))
		}
	})

	includeTracks := false
	if _, err := client.GetTyphoonInfo(context.Background(), TyphoonInfoParams{
		IncludeTracks: &includeTracks,
		TyphoonNames:  []string{"KRATHON"},
	}); err != nil {
		t.Fatalf("GetTyphoonInfo(ASCII) error: %v", err)
	}
	if _, err := client.GetTyphoonInfo(context.Background(), TyphoonInfoParams{
		IncludeTracks: &includeTracks,
		TyphoonNames:  []string{"山陀兒"},
	}); err != nil {
		t.Fatalf("GetTyphoonInfo(Chinese) error: %v", err)
	}
	if _, err := client.GetTyphoonInfo(context.Background(), TyphoonInfoParams{
		IncludeTracks: &includeTracks,
		TyphoonNames:  []string{"KRATHON", "山陀兒"},
	}); err != nil {
		t.Fatalf("GetTyphoonInfo(mixed) error: %v", err)
	}

	if seenEnglish[0] != "KRATHON" || seenChinese[0] != "" {
		t.Errorf("ASCII query params = (typhoonName=%q, cwaTyphoonName=%q), want (KRATHON, \"\")", seenEnglish[0], seenChinese[0])
	}
	if seenEnglish[1] != "" || seenChinese[1] != "山陀兒" {
		t.Errorf("Chinese query params = (typhoonName=%q, cwaTyphoonName=%q), want (\"\", 山陀兒)", seenEnglish[1], seenChinese[1])
	}
	if seenEnglish[2] != "" || seenChinese[2] != "" {
		t.Errorf("mixed query params = (typhoonName=%q, cwaTyphoonName=%q), want (\"\", \"\")", seenEnglish[2], seenChinese[2])
	}
}
