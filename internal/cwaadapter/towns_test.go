package cwaadapter

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestTownsByCountyCompleteness(t *testing.T) {
	// Official counts of township-level divisions (鄉鎮市區) per county/city; 368 in total.
	want := map[string]int{
		"臺北市": 12, "新北市": 29, "基隆市": 7, "桃園市": 13, "新竹市": 3, "新竹縣": 13,
		"苗栗縣": 18, "臺中市": 29, "彰化縣": 26, "南投縣": 13, "雲林縣": 20, "嘉義市": 2,
		"嘉義縣": 18, "臺南市": 37, "高雄市": 38, "屏東縣": 33, "宜蘭縣": 12, "花蓮縣": 13,
		"臺東縣": 16, "澎湖縣": 6, "金門縣": 6, "連江縣": 4,
	}
	if len(townsByCounty) != len(TaiwanCounties) {
		t.Fatalf("townsByCounty has %d counties, want %d", len(townsByCounty), len(TaiwanCounties))
	}
	total := 0
	for _, cd := range TaiwanCounties {
		towns, ok := townsByCounty[cd.Name]
		if !ok {
			t.Errorf("townsByCounty missing county %s", cd.Name)
			continue
		}
		if len(towns) != want[cd.Name] {
			t.Errorf("%s has %d towns, want %d", cd.Name, len(towns), want[cd.Name])
		}
		seen := make(map[string]bool, len(towns))
		for _, town := range towns {
			if seen[town] {
				t.Errorf("%s lists %s twice", cd.Name, town)
			}
			seen[town] = true
			if strings.Contains(town, "台") {
				t.Errorf("%s%s must use canonical 臺", cd.Name, town)
			}
			if !slices.ContainsFunc(townSuffixes, func(sfx string) bool { return strings.HasSuffix(town, sfx) }) {
				t.Errorf("%s%s lacks a 區/鄉/鎮/市 suffix", cd.Name, town)
			}
		}
		total += len(towns)
	}
	if total != 368 {
		t.Errorf("total towns = %d, want 368", total)
	}

	// Pairs observed in minchao/go-cwa recorded API fixtures.
	for _, p := range [][2]string{{"宜蘭縣", "羅東鎮"}, {"嘉義縣", "阿里山鄉"}, {"屏東縣", "恆春鎮"}, {"臺北市", "大安區"}, {"臺北市", "萬華區"}} {
		if !slices.Contains(townsByCounty[p[0]], p[1]) {
			t.Errorf("townsByCounty[%s] missing %s", p[0], p[1])
		}
	}
}

func TestResolveTowns(t *testing.T) {
	tests := []struct {
		name         string
		towns        []string
		counties     []string
		wantTowns    []string
		wantCounties []string
		wantErr      string
	}{
		{name: "full name infers county", towns: []string{"板橋區"}, wantTowns: []string{"板橋區"}, wantCounties: []string{"新北市"}},
		{name: "suffix omitted", towns: []string{"板橋"}, wantTowns: []string{"板橋區"}, wantCounties: []string{"新北市"}},
		{name: "台 normalized", towns: []string{"台西"}, wantTowns: []string{"臺西鄉"}, wantCounties: []string{"雲林縣"}},
		{name: "county prefix", towns: []string{"台北市大安區"}, wantTowns: []string{"大安區"}, wantCounties: []string{"臺北市"}},
		{name: "臺東市 is a township, not a county prefix", towns: []string{"台東市"}, wantTowns: []string{"臺東市"}, wantCounties: []string{"臺東縣"}},
		{name: "multiple counties inferred in order", towns: []string{"羅東", "阿里山"}, wantTowns: []string{"羅東鎮", "阿里山鄉"}, wantCounties: []string{"宜蘭縣", "嘉義縣"}},
		{name: "ambiguous without counties", towns: []string{"東區"}, wantErr: "ambiguous township"},
		{name: "ambiguous 大安區 without counties", towns: []string{"大安區"}, wantErr: "臺北市大安區"},
		{name: "ambiguity resolved by counties", towns: []string{"東區"}, counties: []string{"臺南市"}, wantTowns: []string{"東區"}, wantCounties: []string{"臺南市"}},
		{name: "shared name inside explicit counties keeps all", towns: []string{"大安"}, counties: []string{"臺北市", "臺中市"}, wantTowns: []string{"大安區"}, wantCounties: []string{"臺北市", "臺中市"}},
		{name: "unknown without counties", towns: []string{"不存在鄉"}, wantErr: "unknown township"},
		{name: "unknown within counties passes through", towns: []string{"某某里"}, counties: []string{"新北市"}, wantTowns: []string{"某某里"}, wantCounties: []string{"新北市"}},
		{name: "prefix outside requested counties", towns: []string{"高雄市鳳山區"}, counties: []string{"臺北市"}, wantErr: "not in the requested counties"},
		{name: "empty", towns: nil, wantTowns: nil, wantCounties: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotTowns, gotCounties, err := ResolveTowns(tt.towns, tt.counties)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(gotTowns, tt.wantTowns) {
				t.Errorf("towns = %v, want %v", gotTowns, tt.wantTowns)
			}
			if !slices.Equal(gotCounties, tt.wantCounties) {
				t.Errorf("counties = %v, want %v", gotCounties, tt.wantCounties)
			}
		})
	}
}

func TestTownshipForecastTownsOnly(t *testing.T) {
	var paths, locationNames, locationIDs []string
	client := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		locationNames = append(locationNames, r.URL.Query().Get("LocationName"))
		locationIDs = append(locationIDs, r.URL.Query().Get("locationId"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success": "true", "records": {"Locations": []}}`))
	})
	ctx := context.Background()

	// 板橋 alone -> 新北市 3-day dataset (F-D0047-069) filtered to 板橋區.
	if _, err := client.GetTownshipForecast(ctx, TownshipForecastParams{Towns: []string{"板橋"}}); err != nil {
		t.Fatalf("towns-only error: %v", err)
	}
	if paths[0] != "/api/v1/rest/datastore/F-D0047-069" {
		t.Errorf("path = %q, want F-D0047-069 (新北市 3-day)", paths[0])
	}
	if locationNames[0] != "板橋區" {
		t.Errorf("LocationName = %q, want 板橋區", locationNames[0])
	}

	// Towns in two counties -> F-D0047-093 with both county datasets.
	if _, err := client.GetTownshipForecast(ctx, TownshipForecastParams{Towns: []string{"羅東鎮", "阿里山"}, Range: "7d"}); err != nil {
		t.Fatalf("multi-county towns error: %v", err)
	}
	if paths[1] != "/api/v1/rest/datastore/F-D0047-093" {
		t.Errorf("path = %q, want F-D0047-093", paths[1])
	}
	if locationIDs[1] != "F-D0047-003,F-D0047-031" {
		t.Errorf("locationId = %q, want F-D0047-003,F-D0047-031 (宜蘭縣, 嘉義縣 7-day)", locationIDs[1])
	}

	// Ambiguous town without counties -> error, no request.
	_, err := client.GetTownshipForecast(ctx, TownshipForecastParams{Towns: []string{"東區"}})
	if err == nil || !strings.Contains(err.Error(), "ambiguous township") {
		t.Fatalf("err = %v, want ambiguous township error", err)
	}

	// Towns spanning more than 5 counties -> error.
	_, err = client.GetTownshipForecast(ctx, TownshipForecastParams{Towns: []string{"板橋", "羅東", "阿里山", "恆春", "馬公", "金城"}})
	if err == nil || !strings.Contains(err.Error(), "at most 5 counties") {
		t.Fatalf("err = %v, want >5 counties error", err)
	}
	if len(paths) != 2 {
		t.Errorf("made %d requests, want 2 (errors must not reach CWA)", len(paths))
	}
}

func TestEarthquakesRejectAmbiguousArea(t *testing.T) {
	var hits int
	client := newMockClient(t, false, func(w http.ResponseWriter, r *http.Request) {
		hits++
		if got := r.URL.Query().Get("AreaName"); got != "花蓮縣" {
			t.Errorf("AreaName = %q, want 花蓮縣", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success": "true", "records": {"Earthquake": []}}`))
	})

	_, err := client.GetEarthquakes(context.Background(), EarthquakesParams{Areas: []string{"新竹"}})
	if err == nil || !strings.Contains(err.Error(), "ambiguous county") {
		t.Fatalf("err = %v, want ambiguous county error", err)
	}
	if _, err := client.GetEarthquakes(context.Background(), EarthquakesParams{Areas: []string{"花蓮"}}); err != nil {
		t.Fatalf("GetEarthquakes(花蓮) error: %v", err)
	}
	if hits != 1 {
		t.Errorf("hits = %d, want 1", hits)
	}
}
