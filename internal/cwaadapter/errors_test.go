package cwaadapter

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTranslateUpstreamHTTPErrorsStripsURLAndLargeBody(t *testing.T) {
	largeHTML := "<html><body>" + strings.Repeat("CWA Gateway Error ", 5000) + "</body></html>"
	fixedNow := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		status      int
		retryAfter  string
		body        string
		wantContain []string
	}{
		{
			name:        "401 unauthorized",
			status:      http.StatusUnauthorized,
			body:        largeHTML,
			wantContain: []string{"HTTP 401", "CWA_API_KEY"},
		},
		{
			name:        "403 forbidden",
			status:      http.StatusForbidden,
			body:        largeHTML,
			wantContain: []string{"HTTP 403", "forbidden"},
		},
		{
			name:        "400 bad request",
			status:      http.StatusBadRequest,
			body:        `{"detail":"bad filter"}`,
			wantContain: []string{"HTTP 400", "parameters"},
		},
		{
			name:        "404 not found",
			status:      http.StatusNotFound,
			body:        largeHTML,
			wantContain: []string{"HTTP 404", "not found"},
		},
		{
			name:        "429 rate limited with delta seconds",
			status:      http.StatusTooManyRequests,
			retryAfter:  "30",
			body:        largeHTML,
			wantContain: []string{"HTTP 429", "rate limit", "~30s"},
		},
		{
			name:        "429 rate limited with HTTP date",
			status:      http.StatusTooManyRequests,
			retryAfter:  fixedNow.Add(45 * time.Second).Format(http.TimeFormat),
			body:        largeHTML,
			wantContain: []string{"HTTP 429", "~45s"},
		},
		{
			name:        "429 rate limited without header",
			status:      http.StatusTooManyRequests,
			body:        largeHTML,
			wantContain: []string{"HTTP 429", "retry later"},
		},
		{
			name:        "502 bad gateway",
			status:      http.StatusBadGateway,
			body:        largeHTML,
			wantContain: []string{"HTTP 502", "temporarily unavailable"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newMockClient(t, false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			client.now = func() time.Time { return fixedNow }

			_, err := client.Get36HourForecast(context.Background(), Forecast36hParams{Counties: []string{"臺北市"}})
			if err == nil {
				t.Fatalf("expected error for HTTP %d, got nil", tc.status)
			}
			msg := err.Error()
			for _, want := range tc.wantContain {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q missing %q", msg, want)
				}
			}
			if strings.Contains(msg, "https://cwa.test") {
				t.Errorf("error leaked upstream URL: %q", msg)
			}
			if strings.Contains(msg, "<html>") || len(msg) > 300 {
				t.Errorf("error leaked or exceeded compact length (len=%d): %q", len(msg), msg)
			}
		})
	}
}

func TestTranslateUpstreamNetworkAndDecodeErrors(t *testing.T) {
	t.Run("network error strips URL", func(t *testing.T) {
		err := translateUpstreamError("fetch 36h forecast", "F-C0032-001", &url.Error{
			Op:  "Get",
			URL: "https://internal-proxy.corp.local/api/v1/rest/datastore/F-C0032-001",
			Err: errors.New("dial tcp 10.0.0.5:443: connect: connection refused"),
		}, time.Now())
		msg := err.Error()
		if strings.Contains(msg, "internal-proxy.corp.local") || strings.Contains(msg, "10.0.0.5") {
			t.Errorf("network error leaked internal URL/IP: %q", msg)
		}
		if !strings.Contains(msg, "network error") {
			t.Errorf("unexpected network error message: %q", msg)
		}
	})

	t.Run("invalid JSON response", func(t *testing.T) {
		client := newMockClient(t, false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>not json</html>"))
		}))
		_, err := client.Get36HourForecast(context.Background(), Forecast36hParams{})
		if err == nil {
			t.Fatal("expected decode error")
		}
		if !strings.Contains(err.Error(), "unexpected response format") {
			t.Errorf("unexpected decode error message: %q", err.Error())
		}
	})

	t.Run("deadline exceeded preserves sentinel", func(t *testing.T) {
		err := translateUpstreamError("fetch 36h forecast", "F-C0032-001", context.DeadlineExceeded, time.Now())
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected errors.Is(err, context.DeadlineExceeded) to be true, got %v", err)
		}
		if !strings.Contains(err.Error(), "timed out") {
			t.Errorf("expected timeout explanation, got %q", err.Error())
		}
	})

	t.Run("truncateString preserves valid UTF-8", func(t *testing.T) {
		s := strings.Repeat("氣象資料錯誤", 100)
		got := truncateString(s, 20)
		if !utf8.ValidString(got) {
			t.Errorf("truncated string is invalid UTF-8: %q", got)
		}
		if !strings.HasSuffix(got, "...") {
			t.Errorf("expected ellipsis suffix, got %q", got)
		}
	})
}

func TestSearchStationsParallelFetches(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	bothStarted := make(chan struct{})

	client := newMockClient(t, false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur == 2 {
			close(bothStarted)
		}
		select {
		case <-bothStarted:
		case <-time.After(500 * time.Millisecond):
		}
		defer inFlight.Add(-1)

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/rest/datastore/C-B0074-001":
			_, _ = w.Write([]byte(`{"success":"true","records":{"data":{"stationStatus":{"station":[{"status":"現存測站","StationID":"466920","StationName":"臺北","CountyName":"臺北市"}]}}}}`))
		case "/api/v1/rest/datastore/C-B0074-002":
			_, _ = w.Write([]byte(`{"success":"true","records":{"data":{"stationStatus":{"station":[{"status":"現存測站","StationID":"C0A980","StationName":"社子","CountyName":"臺北市"}]}}}}`))
		default:
			http.NotFound(w, r)
		}
	}))

	out, err := client.SearchStations(context.Background(), SearchStationsParams{Type: "all", County: "臺北市"})
	if err != nil {
		t.Fatalf("SearchStations(all) error: %v", err)
	}
	if maxInFlight.Load() < 2 {
		t.Errorf("max concurrent fetches = %d, want 2 (manned and unmanned should run in parallel)", maxInFlight.Load())
	}
	if out.Returned != 2 || out.Stations[0].StationID != "466920" || out.Stations[1].StationID != "C0A980" {
		t.Errorf("unexpected stations order/result: %+v", out.Stations)
	}
}
