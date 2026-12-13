# go-cwa-mcp

Taiwan [Central Weather Administration (CWA / 中央氣象署) Open Data API](https://opendata.cwa.gov.tw/) Model Context Protocol (MCP) server, built with Go, [`github.com/minchao/go-cwa`](https://github.com/minchao/go-cwa), and the official [`github.com/modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk).

## Features

- **Full CWA Open Data Coverage (82 / 82 endpoints)** consolidated into **19 strongly-typed, LLM-friendly tools** (10 enabled by default, configurable via `--toolsets`).
- **Automatic `台` → `臺` & Alias Normalization**: Queries like `台北市`, `台中`, `馬祖`, or `台東縣成功鎮` are automatically normalized to canonical CWA names (`臺北市`, `臺中市`, `連江縣`, `臺東縣成功鎮`).
- **Context-Window Friendly**: Compact structured DTOs, chronological sorting before slicing, 3-day vs 7-day township default weather elements, and bounded in-memory LRU TTL caching + `singleflight`.
- **Dual Transport**:
  - `stdio` (default) for local MCP clients (Claude Desktop, Cursor, Claude Code, VS Code, Antigravity).
  - **Stateless Streamable HTTP** with built-in localhost DNS rebinding protection, `http.NewCrossOriginProtection()`, mandatory Bearer token auth on non-loopback addresses (unless `--allow-unauthenticated` is set), and `/healthz` (liveness) / `/readyz` (readiness, drains on `SIGTERM`).
- **MCP Resources & Prompts**:
  - Resources: `cwa://locations/counties`, `cwa://datasets/catalog`, `cwa://stations/manned` (lazy-loaded).
  - Prompts: `taiwan_weather_briefing`, `typhoon_impact_check`, `recent_earthquake_summary`, `outdoor_activity_plan`.

## Prerequisites

Obtain a free member authorization key (`CWA-...`) from the [CWA Open Data Platform](https://opendata.cwa.gov.tw/).

## Installation

### Go Install

```bash
go install github.com/minchao/go-cwa-mcp/cmd/cwa-mcp@latest
```

### Build from Source

```bash
make build
./bin/cwa-mcp
```

### Docker

Pre-built multi-architecture images (`linux/amd64`, `linux/arm64`) are published to GHCR on every release tag (`ghcr.io/minchao/go-cwa-mcp:<version>`, e.g. `0.1.0`), with SBOM and provenance attestations. The image is based on `distroless/static-debian13:nonroot` (no shell), runs as UID/GID `65532`, and is about 5 MB.

```bash
# stdio mode (the image default; the process exits when stdin closes)
docker run --rm -i -e CWA_API_KEY="CWA-YOUR-API-KEY" ghcr.io/minchao/go-cwa-mcp:0.1.0
# Streamable HTTP mode (CWA_MCP_ADDR defaults to 0.0.0.0:8080 inside the image)
docker run --rm -p 8080:8080 \
  -e CWA_API_KEY="CWA-YOUR-API-KEY" \
  -e CWA_MCP_TRANSPORT=http \
  -e CWA_MCP_AUTH_TOKEN="your-bearer-token" \
  ghcr.io/minchao/go-cwa-mcp:0.1.0
```

### Kubernetes

The image defaults to the stdio transport, so a Deployment **must** set `--transport=http`; otherwise the container exits immediately and ends up in `CrashLoopBackOff`. HTTP mode exposes `/mcp` (stateless Streamable HTTP, no session affinity needed), `/healthz` (liveness, always `200` while the process serves HTTP) and `/readyz` (readiness, `503` once shutdown begins).

The manifest below satisfies the [`restricted` Pod Security Standard](https://kubernetes.io/docs/concepts/security/pod-security-standards/):

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: go-cwa-mcp
spec:
  replicas: 2
  selector:
    matchLabels:
      app: go-cwa-mcp
  template:
    metadata:
      labels:
        app: go-cwa-mcp
    spec:
      automountServiceAccountToken: false  # the server never calls the Kubernetes API
      # Must exceed CWA_MCP_SHUTDOWN_DELAY + CWA_MCP_SHUTDOWN_TIMEOUT (5s + 10s).
      terminationGracePeriodSeconds: 30
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: cwa-mcp
          # Pin a release version (or digest); avoid :latest for reproducible rollouts.
          image: ghcr.io/minchao/go-cwa-mcp:0.1.0
          args:
            - "--transport=http"
            - "--strict-auth"
          ports:
            - name: http
              containerPort: 8080
          env:
            - name: CWA_API_KEY
              valueFrom:
                secretKeyRef:
                  name: go-cwa-mcp-secrets
                  key: cwa-api-key
            - name: CWA_MCP_AUTH_TOKEN
              valueFrom:
                secretKeyRef:
                  name: go-cwa-mcp-secrets
                  key: mcp-auth-token
            # Structured logs for cluster log pipelines.
            - name: CWA_MCP_LOG_FORMAT
              value: json
            # Keep serving while /readyz fails so the pod leaves Service endpoints
            # before the listener closes (distroless has no `sleep` for a preStop hook).
            - name: CWA_MCP_SHUTDOWN_DELAY
              value: 5s
            # Keep the cache well below the memory limit.
            - name: CWA_MCP_CACHE_MAX_BYTES
              value: 64MiB
            # Let the Go GC respect the container memory limit (set to the limit; the
            # runtime treats it as a soft target and collects harder as it is approached).
            - name: GOMEMLIMIT
              valueFrom:
                resourceFieldRef:
                  resource: limits.memory
          readinessProbe:
            httpGet:
              path: /readyz
              port: http
            periodSeconds: 5
            failureThreshold: 1
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
            initialDelaySeconds: 5
            periodSeconds: 20
          resources:
            requests:
              cpu: 50m
              memory: 128Mi
            limits:
              cpu: 500m
              memory: 256Mi
          securityContext:
            readOnlyRootFilesystem: true
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
```

Notes:

- **Same-pod sidecars**: the SDK's DNS rebinding protection rejects requests that arrive on `127.0.0.1` with a non-localhost `Host` header (`403 Forbidden`). If an auth proxy or service-mesh sidecar forwards to `127.0.0.1`, set `CWA_MCP_DISABLE_LOCALHOST_PROTECTION=true` (Istio ≥ 1.10 forwards to the pod IP and does not need it). Keep Bearer auth enabled in that case.
- **Memory**: the default cache budget is 64 MiB. Keep `requests.memory` at roughly twice the cache budget and lower `CWA_MCP_CACHE_MAX_BYTES` for smaller limits.
- **Shutdown**: on `SIGTERM` the server marks `/readyz` as failing, keeps serving for `CWA_MCP_SHUTDOWN_DELAY`, then waits up to `CWA_MCP_SHUTDOWN_TIMEOUT` for in-flight requests.

## Client Configuration (stdio)

### Claude Desktop / Cursor / Antigravity

```json
{
  "mcpServers": {
    "cwa-weather": {
      "command": "cwa-mcp",
      "env": {
        "CWA_API_KEY": "CWA-YOUR-API-KEY"
      }
    }
  }
}
```

To enable all 19 tools (including marine, UV/ozone, health weather, astronomy, climate, and raw datastore queries):

```json
{
  "mcpServers": {
    "cwa-weather": {
      "command": "cwa-mcp",
      "args": ["--toolsets=all"],
      "env": {
        "CWA_API_KEY": "CWA-YOUR-API-KEY"
      }
    }
  }
}
```

## Configuration

| Environment Variable | CLI Flag | Default | Description |
| :--- | :--- | :--- | :--- |
| `CWA_API_KEY` | *(env only)* | *(empty)* | CWA Open Data authorization key (`CWA-...`) |
| `CWA_MCP_STRICT_AUTH` | `--strict-auth` | `false` | Exit immediately on startup if `CWA_API_KEY` is missing |
| `CWA_MCP_TRANSPORT` | `--transport` | `stdio` | Transport mode: `stdio` or `http` |
| `CWA_MCP_ADDR` | `--addr` | `127.0.0.1:8080` | HTTP listen address when `transport=http` |
| `CWA_MCP_AUTH_TOKEN` | *(env only)* | *(empty)* | Bearer token required for `/mcp` in HTTP mode (mandatory on non-loopback addresses) |
| `CWA_MCP_ALLOW_UNAUTHENTICATED` | `--allow-unauthenticated` | `false` | Explicitly allow HTTP mode on non-loopback addresses without `CWA_MCP_AUTH_TOKEN` |
| `CWA_MCP_TOOLSETS` | `--toolsets` | `default` | `default`, `all`, or comma-separated toolset names |
| `CWA_MCP_TIMEOUT` | `--timeout` | `15s` | Upstream CWA HTTP request timeout |
| `CWA_MCP_CACHE` | `--cache` | `true` | Enable byte-bounded in-memory LRU TTL cache |
| `CWA_MCP_CACHE_MAX_BYTES` | `--cache-max-bytes` | `64MiB` | Maximum memory budget for the LRU cache (e.g. `64MiB`, `32MB`, `67108864`) |
| `CWA_MCP_MAX_CONCURRENCY` | `--max-concurrency` | `8` | Maximum concurrent outbound requests to the CWA API |
| `CWA_MCP_LOG_LEVEL` | `--log-level` | `info` | Log level (`debug`, `info`, `warn`, `error`) written to `stderr` |
| `CWA_MCP_LOG_FORMAT` | `--log-format` | `text` | Log format written to `stderr`: `text` or `json` |
| `CWA_MCP_DISABLE_LOCALHOST_PROTECTION` | `--disable-localhost-protection` | `false` | Disable DNS rebinding protection for requests arriving on loopback; only for same-pod sidecar proxies |
| `CWA_MCP_SHUTDOWN_DELAY` | `--shutdown-delay` | `0s` | HTTP mode: keep serving this long after `SIGTERM` while `/readyz` returns `503` (use `5s` on Kubernetes) |
| `CWA_MCP_SHUTDOWN_TIMEOUT` | `--shutdown-timeout` | `10s` | HTTP mode: maximum time to wait for in-flight requests during shutdown |

## Toolsets & Tools

### Default Toolsets (10 tools)
- **`forecast`**: `cwa_get_36h_forecast`, `cwa_get_township_forecast`
- **`observation`**: `cwa_get_station_weather`, `cwa_get_station_rainfall`
- **`station`**: `cwa_search_stations`
- **`warning`**: `cwa_get_weather_warnings`, `cwa_get_weather_advisories`
- **`typhoon`**: `cwa_get_typhoon_info`
- **`earthquake`**: `cwa_get_earthquakes`, `cwa_get_tsunami_info`

### Optional Toolsets (9 tools — enable via `--toolsets=all` or by name)
- **`marine`**: `cwa_get_tide_forecast`, `cwa_get_marine_observations`
- **`environment`**: `cwa_get_uv_index`, `cwa_get_ozone`
- **`health`**: `cwa_get_health_weather`
- **`astronomy`**: `cwa_get_astronomy_times`
- **`climate`**: `cwa_get_climate_obs`, `cwa_get_climate_monthly_avg`
- **`raw`**: `cwa_query_datastore`

## Development

```bash
make test-race
make vet
make lint
make build
```

See [docs/plan.md](docs/plan.md) for the full architecture and design specification.
