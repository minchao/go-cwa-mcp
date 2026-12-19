package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/minchao/go-cwa-mcp/internal/config"
	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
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

func connectInMemory(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	t1, t2 := mcp.NewInMemoryTransports()

	if _, err := server.Connect(ctx, t1, nil); err != nil {
		t.Fatalf("server.Connect: %v", err)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestServerDefaultAndAllToolsetsAndSchemaEnums(t *testing.T) {
	adapter, err := cwaadapter.NewClient(cwaadapter.Options{})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	// Default toolsets -> 10 core tools
	defaultTS, _ := config.ParseToolsets("default")
	csDefault := connectInMemory(t, New(adapter, Options{Version: "test", Toolsets: defaultTS}))
	defaultRes, err := csDefault.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools(default): %v", err)
	}
	if len(defaultRes.Tools) != 10 {
		t.Fatalf("default tool count = %d, want 10", len(defaultRes.Tools))
	}

	// All toolsets -> 19 tools, all read-only & prefixed with cwa_
	allTS, _ := config.ParseToolsets("all")
	csAll := connectInMemory(t, New(adapter, Options{Version: "test", Toolsets: allTS}))
	allRes, err := csAll.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools(all): %v", err)
	}
	if len(allRes.Tools) != 19 {
		t.Fatalf("all tool count = %d, want 19", len(allRes.Tools))
	}

	toolsByName := make(map[string]*mcp.Tool, len(allRes.Tools))
	for _, tool := range allRes.Tools {
		toolsByName[tool.Name] = tool
		if !strings.HasPrefix(tool.Name, "cwa_") {
			t.Errorf("tool %q missing cwa_ prefix", tool.Name)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
			t.Errorf("tool %q missing ReadOnlyHint/IdempotentHint annotations", tool.Name)
		}
		if tool.Annotations.OpenWorldHint == nil || !*tool.Annotations.OpenWorldHint {
			t.Errorf("tool %q missing OpenWorldHint=true", tool.Name)
		}
	}

	// Verify InputSchema enum definitions are exposed in tools/list.
	enumChecks := []struct {
		tool string
		prop string
		want string
	}{
		{"cwa_get_township_forecast", "range", "7d"},
		{"cwa_get_station_weather", "source", "synoptic"},
		{"cwa_search_stations", "type", "manned"},
		{"cwa_get_weather_advisories", "type", "heavy_rain"},
		{"cwa_get_earthquakes", "scope", "small_area"},
		{"cwa_get_earthquakes", "lang", "en"},
		{"cwa_get_marine_observations", "range", "30d"},
		{"cwa_get_health_weather", "index_type", "cold_5d"},
		{"cwa_get_astronomy_times", "body", "moon"},
		{"cwa_get_climate_obs", "dataset", "daily_rainfall"},
	}
	for _, tc := range enumChecks {
		tool := toolsByName[tc.tool]
		if tool == nil {
			t.Fatalf("tool %q not found", tc.tool)
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshal InputSchema for %s: %v", tc.tool, err)
		}
		var schema map[string]any
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("unmarshal InputSchema for %s: %v", tc.tool, err)
		}
		props, _ := schema["properties"].(map[string]any)
		propObj, _ := props[tc.prop].(map[string]any)
		enumVals, _ := propObj["enum"].([]any)
		found := false
		for _, v := range enumVals {
			if s, ok := v.(string); ok && s == tc.want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("tool %s property %q missing enum value %q (got enum=%v)", tc.tool, tc.prop, tc.want, enumVals)
		}
	}

	// Invalid enum value is rejected by MCP InputSchema validation before hitting the CWA API.
	invalidRes, err := csAll.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "cwa_get_township_forecast",
		Arguments: map[string]any{"counties": []string{"臺北市"}, "range": "14d"},
	})
	if err == nil && (invalidRes == nil || !invalidRes.IsError) {
		t.Errorf("expected schema validation failure for invalid enum range=14d")
	}
}

func TestDiscoveryWithoutAPIKeyAndToolError(t *testing.T) {
	adapter, _ := cwaadapter.NewClient(cwaadapter.Options{})
	cs := connectInMemory(t, New(adapter, Options{Version: "test"}))

	// Static resources work without API key.
	resCounties, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: ResourceCountiesURI})
	if err != nil {
		t.Fatalf("ReadResource(counties): %v", err)
	}
	if len(resCounties.Contents) != 1 || !strings.Contains(resCounties.Contents[0].Text, "臺北市") {
		t.Fatalf("unexpected counties resource: %+v", resCounties.Contents)
	}

	resCatalog, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: ResourceDatasetCatalogURI})
	if err != nil {
		t.Fatalf("ReadResource(catalog): %v", err)
	}
	if !strings.Contains(resCatalog.Contents[0].Text, "F-C0032-001") {
		t.Fatalf("catalog missing F-C0032-001")
	}

	// Tool call returns IsError=true with actionable message instead of protocol crash.
	callRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "cwa_get_36h_forecast",
		Arguments: map[string]any{"counties": []string{"臺北市"}},
	})
	if err != nil {
		t.Fatalf("CallTool returned protocol error instead of tool error: %v", err)
	}
	if !callRes.IsError {
		t.Fatalf("expected IsError=true when CWA_API_KEY is missing")
	}
	text := callRes.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "CWA_API_KEY") || !strings.Contains(text, "opendata.cwa.gov.tw") {
		t.Errorf("unexpected error message: %s", text)
	}
}

func TestEndToEndToolCallAndLazyMannedStationsResource(t *testing.T) {
	var stationHits atomic.Int32
	mockHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/rest/datastore/F-C0032-001":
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
								"parameter": {"parameterName": "晴時多雲"}
							}]
						}]
					}]
				}
			}`))
		case "/api/v1/rest/datastore/O-A0001-001":
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"Station": [{
						"StationId": "C0A980",
						"StationName": "社子",
						"ObsTime": {"DateTime": "2026-12-14T00:00:00+08:00"},
						"GeoInfo": {"CountyName": "臺北市", "TownName": "士林區", "StationAltitude": "12"},
						"WeatherElement": {"Weather": "晴", "AirTemperature": "-99", "RelativeHumidity": "70"}
					}]
				}
			}`))
		case "/api/v1/rest/datastore/C-B0074-001":
			stationHits.Add(1)
			_, _ = w.Write([]byte(`{
				"success": "true",
				"records": {
					"data": {
						"stationStatus": {
							"station": [
								{"status": "現存測站", "StationID": "466920", "StationName": "臺北", "CountyName": "臺北市"},
								{"status": "已撤銷", "StationID": "466921", "StationName": "臺北(師院)", "CountyName": "臺北市"}
							]
						}
					}
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	adapter, _ := cwaadapter.NewClient(cwaadapter.Options{
		APIKey:       "test-key",
		BaseURL:      "https://cwa.test/",
		HTTPClient:   &http.Client{Transport: handlerRoundTripper{handler: mockHandler}},
		CacheEnabled: true,
	})
	cs := connectInMemory(t, New(adapter, Options{Version: "test"}))

	// Verify manned stations resource was NOT fetched at server startup (lazy load).
	if stationHits.Load() != 0 {
		t.Fatalf("expected 0 station API calls during startup, got %d", stationHits.Load())
	}

	// Call cwa_get_36h_forecast tool and check StructuredContent.
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "cwa_get_36h_forecast",
		Arguments: map[string]any{"counties": []string{"台北市"}},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected tool error: %+v", res.Content)
	}
	if res.StructuredContent == nil {
		t.Fatalf("expected StructuredContent to be populated")
	}

	// Call cwa_get_station_weather to verify *float64 null sentinel output validates cleanly against OutputSchema.
	obsRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "cwa_get_station_weather",
		Arguments: map[string]any{"county": "台北市"},
	})
	if err != nil {
		t.Fatalf("CallTool(station_weather): %v", err)
	}
	if obsRes.IsError {
		t.Fatalf("unexpected station_weather error: %+v", obsRes.Content)
	}

	// Read lazy-loaded cwa://stations/manned resource.
	stRes, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: ResourceMannedStationsURI})
	if err != nil {
		t.Fatalf("ReadResource(manned stations): %v", err)
	}
	if stationHits.Load() != 1 {
		t.Errorf("expected 1 station API call on read, got %d", stationHits.Load())
	}
	if strings.Contains(stRes.Contents[0].Text, "466921") {
		t.Errorf("revoked station 466921 should be filtered out")
	}
	if !strings.Contains(stRes.Contents[0].Text, "466920") {
		t.Errorf("active station 466920 missing from resource")
	}
}

func TestPromptsListAndGet(t *testing.T) {
	adapter, _ := cwaadapter.NewClient(cwaadapter.Options{})
	cs := connectInMemory(t, New(adapter, Options{Version: "test"}))

	list, err := cs.ListPrompts(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListPrompts: %v", err)
	}
	if len(list.Prompts) != 4 {
		t.Fatalf("len(Prompts) = %d, want 4", len(list.Prompts))
	}

	got, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{
		Name:      "taiwan_weather_briefing",
		Arguments: map[string]string{"location": "花蓮縣", "days": "7d"},
	})
	if err != nil {
		t.Fatalf("GetPrompt: %v", err)
	}
	if len(got.Messages) != 1 || !strings.Contains(got.Messages[0].Content.(*mcp.TextContent).Text, "花蓮縣") {
		t.Fatalf("unexpected prompt message: %+v", got.Messages)
	}
}

func TestStreamableHTTPHandlerSecurityAndStateless(t *testing.T) {
	adapter, _ := cwaadapter.NewClient(cwaadapter.Options{})
	srv := New(adapter, Options{Version: "1.0.0-test"})
	handler := NewHTTPHandler(srv, HTTPOptions{
		Version:   "1.0.0-test",
		AuthToken: "secret-token",
	})

	// 1. /healthz works without auth
	recHealth := httptest.NewRecorder()
	reqHealth := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/healthz", nil)
	handler.ServeHTTP(recHealth, reqHealth)
	if recHealth.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", recHealth.Code)
	}

	// 2. /mcp without Bearer token -> 401
	listToolsPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/list",
		"params":  map[string]any{},
	}
	body, _ := json.Marshal(listToolsPayload)

	recUnauth := httptest.NewRecorder()
	reqUnauth := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", bytes.NewReader(body))
	reqUnauth.Header.Set("Content-Type", "application/json")
	reqUnauth.Header.Set("Accept", "application/json, text/event-stream")
	handler.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", recUnauth.Code)
	}

	// 3. Stateless GET /mcp with valid auth -> 405 Method Not Allowed
	recGet := httptest.NewRecorder()
	reqGet := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/mcp", nil)
	reqGet.Header.Set("Authorization", "Bearer secret-token")
	handler.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusMethodNotAllowed {
		t.Fatalf("stateless GET /mcp status = %d, want 405", recGet.Code)
	}

	// 4. Stateless POST /mcp with valid auth -> 200 OK
	recPost := httptest.NewRecorder()
	reqPost := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", bytes.NewReader(body))
	reqPost.Header.Set("Authorization", "Bearer secret-token")
	reqPost.Header.Set("Content-Type", "application/json")
	reqPost.Header.Set("Accept", "application/json, text/event-stream")
	handler.ServeHTTP(recPost, reqPost)
	if recPost.Code != http.StatusOK {
		t.Fatalf("stateless POST /mcp status = %d, want 200 (body: %s)", recPost.Code, recPost.Body.String())
	}
	if !strings.Contains(recPost.Body.String(), "cwa_get_36h_forecast") {
		t.Errorf("expected tools/list response to contain cwa_get_36h_forecast, got: %s", recPost.Body.String())
	}

	// 5. Cross-origin request from untrusted site -> 403 Forbidden
	recCORS := httptest.NewRecorder()
	reqCORS := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", bytes.NewReader(body))
	reqCORS.Header.Set("Authorization", "Bearer secret-token")
	reqCORS.Header.Set("Content-Type", "application/json")
	reqCORS.Header.Set("Origin", "https://evil.example.com")
	reqCORS.Header.Set("Sec-Fetch-Site", "cross-site")
	handler.ServeHTTP(recCORS, reqCORS)
	if recCORS.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", recCORS.Code)
	}
}

func TestToolCallTimeoutCap(t *testing.T) {
	// Simulate a multi-hop cwa_get_uv_index call where hop 1 (UV + manned stations) takes 100ms
	// and hop 2 (unmanned fallback) would take 500ms. With per-request timeout=400ms and an
	// overall ToolTimeout cap of 180ms, the total call timeout must fire before hop 2's
	// per-request timeout expires.
	mockHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/rest/datastore/O-A0005-001":
			time.Sleep(100 * time.Millisecond)
			_, _ = w.Write([]byte(`{"success":"true","records":{"weatherElement":{"Date":"2026-12-20","location":[{"StationID":"UNMATCHED","UVIndex":"5"}]}}}`))
		case "/api/v1/rest/datastore/C-B0074-001":
			time.Sleep(100 * time.Millisecond)
			_, _ = w.Write([]byte(`{"success":"true","records":{"data":{"stationStatus":{"station":[]}}}}`))
		case "/api/v1/rest/datastore/C-B0074-002":
			select {
			case <-time.After(500 * time.Millisecond):
				_, _ = w.Write([]byte(`{"success":"true","records":{"data":{"stationStatus":{"station":[]}}}}`))
			case <-r.Context().Done():
				return
			}
		default:
			http.NotFound(w, r)
		}
	})

	adapter, err := cwaadapter.NewClient(cwaadapter.Options{
		APIKey:     "test-key",
		BaseURL:    "https://cwa.test/",
		HTTPClient: &http.Client{Transport: handlerRoundTripper{handler: mockHandler}},
		Timeout:    400 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	allTS, _ := config.ParseToolsets("all")
	cs := connectInMemory(t, New(adapter, Options{
		Version:     "test",
		Toolsets:    allTS,
		ToolTimeout: 180 * time.Millisecond,
	}))

	start := time.Now()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "cwa_get_uv_index",
		Arguments: map[string]any{"county": "臺北市"},
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("CallTool returned protocol error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected tool timeout error, got success: %+v", res.Content)
	}
	if elapsed >= 400*time.Millisecond {
		t.Errorf("tool call took %v, expected to be capped near 180ms (well under per-request 400ms)", elapsed)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, "timed out") {
		t.Errorf("expected timeout message, got: %s", text)
	}
}
