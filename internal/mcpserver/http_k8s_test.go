package mcpserver

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/minchao/go-cwa-mcp/internal/cwaadapter"
)

// sidecarRequest simulates a same-pod proxy forwarding to 127.0.0.1 while preserving the
// Service Host header, which is what the SDK's DNS rebinding check looks at.
func sidecarRequest(t *testing.T) *http.Request {
	t.Helper()
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	req := httptest.NewRequest(http.MethodPost, "http://go-cwa-mcp.default.svc.cluster.local:8080/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	ctx := context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8080})
	return req.WithContext(ctx)
}

func TestHTTPHandlerLocalhostProtectionToggle(t *testing.T) {
	adapter, _ := cwaadapter.NewClient(cwaadapter.Options{})
	srv := New(adapter, Options{Version: "test"})

	rec := httptest.NewRecorder()
	NewHTTPHandler(srv, HTTPOptions{}).ServeHTTP(rec, sidecarRequest(t))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("default: sidecar loopback request status = %d, want 403 (DNS rebinding protection)", rec.Code)
	}

	rec = httptest.NewRecorder()
	NewHTTPHandler(srv, HTTPOptions{DisableLocalhostProtection: true}).ServeHTTP(rec, sidecarRequest(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("disabled: sidecar loopback request status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
}

func TestHTTPHandlerReadinessDraining(t *testing.T) {
	adapter, _ := cwaadapter.NewClient(cwaadapter.Options{})
	var draining atomic.Bool
	handler := NewHTTPHandler(New(adapter, Options{Version: "test"}), HTTPOptions{AuthToken: "tok", Draining: draining.Load})

	get := func(path string) int {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil))
		return rec.Code
	}

	if got := get("/readyz"); got != http.StatusOK {
		t.Fatalf("/readyz before drain = %d, want 200", got)
	}
	draining.Store(true)
	if got := get("/readyz"); got != http.StatusServiceUnavailable {
		t.Fatalf("/readyz while draining = %d, want 503", got)
	}
	if got := get("/healthz"); got != http.StatusOK {
		t.Fatalf("/healthz while draining = %d, want 200 (liveness must not fail during shutdown)", got)
	}
}

func TestHTTPHandlerBearerAuth(t *testing.T) {
	adapter, _ := cwaadapter.NewClient(cwaadapter.Options{})
	srv := New(adapter, Options{Version: "test"})
	handler := NewHTTPHandler(srv, HTTPOptions{Version: "test", AuthToken: "s3cr3t-token"})

	postMCP := func(authHeader string) *httptest.ResponseRecorder {
		body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	unauthorizedCases := []struct {
		name   string
		header string
	}{
		{name: "missing header", header: ""},
		{name: "wrong token", header: "Bearer wrong-token"},
		{name: "basic auth scheme", header: "Basic dXNlcjpwYXNz"},
		{name: "lowercase bearer", header: "bearer s3cr3t-token"},
		{name: "empty bearer token", header: "Bearer "},
		{name: "missing space after Bearer", header: "Bearers3cr3t-token"},
	}

	for _, tc := range unauthorizedCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postMCP(tc.header)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer realm="go-cwa-mcp"` {
				t.Errorf("WWW-Authenticate = %q, want %q", got, `Bearer realm="go-cwa-mcp"`)
			}
		})
	}

	t.Run("valid bearer token", func(t *testing.T) {
		rec := postMCP("Bearer s3cr3t-token")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("probes bypass bearer auth", func(t *testing.T) {
		for _, path := range []string{"/healthz", "/readyz"} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil))
			if rec.Code != http.StatusOK {
				t.Errorf("GET %s without auth status = %d, want 200", path, rec.Code)
			}
		}
	})

	t.Run("no auth token configured allows unauthenticated", func(t *testing.T) {
		openHandler := NewHTTPHandler(srv, HTTPOptions{Version: "test"})
		body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		openHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
	})
}
