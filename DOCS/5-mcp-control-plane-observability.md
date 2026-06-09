# 5 — MCP Control Plane: Observability

## What This Component Does

The **MCP Control Plane** is an HTTP server (port `9090`) that exposes the live state of the gateway as MCP resources. Operators (human via `curl`, or AI agents via MCP clients) can query:

- Current metrics (error rate, correction count, throughput)
- Fix history (what was corrected, how, and when)
- Active throttle state
- Per-endpoint statistics

## Protocol

MCP (Model Context Protocol) over HTTP/JSON-RPC 2.0.  
Each resource is accessible via a standard MCP `resources/read` call.

```
POST http://localhost:9090/mcp
Content-Type: application/json

{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "resources/read",
  "params": { "uri": "mcpgw://metrics" }
}
```

## Package: `internal/mcp`

### Files

| File | Responsibility |
|---|---|
| `server.go` | HTTP server, JSON-RPC dispatcher |
| `resources.go` | Handlers for each MCP resource URI |

### Server (`server.go`)

```go
type Server struct {
    addr      string
    resources map[string]ResourceHandler
    store     store.Store
    metrics   *runtime.Metrics
}

func (s *Server) Start() error   // non-blocking, starts in goroutine
func (s *Server) Stop(ctx context.Context) error
```

The server registers a single HTTP handler at `/mcp` and dispatches on the JSON-RPC `method` field.

### Resource URIs

| URI | Returns |
|---|---|
| `mcpgw://metrics` | Live counters: requests, failures, corrections, RPS |
| `mcpgw://fixes` | List of the last 100 successful corrections |
| `mcpgw://endpoints` | Per-target-URL stats: success rate, avg latency |
| `mcpgw://throttle` | Current token-bucket state and refill rate |
| `mcpgw://health` | Pod liveness: uptime, version, Go runtime stats |

### Example Response — `mcpgw://metrics`

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "contents": [{
      "uri": "mcpgw://metrics",
      "mimeType": "application/json",
      "text": {
        "requests_total": 15423,
        "failures_total": 87,
        "corrections_total": 79,
        "correction_rate_pct": 90.8,
        "current_rps": 142.3,
        "uptime_seconds": 3600
      }
    }]
  }
}
```

### Example Response — `mcpgw://fixes`

```json
{
  "result": {
    "contents": [{
      "uri": "mcpgw://fixes",
      "text": [
        {
          "id": "fix-001",
          "timestamp": "2026-06-09T10:22:31Z",
          "target_url": "https://api.example.com/users",
          "original_body": "{\"email\":\"x@y.com\"}",
          "corrected_body": "{\"user_email\":\"x@y.com\"}",
          "source": "rules",
          "rule": "ruleRenameMissingField",
          "confidence": 0.85
        }
      ]
    }]
  }
}
```

## Prometheus Endpoint

A separate lightweight handler at `:9091/metrics` exposes the same counters in Prometheus text format for scraping by Prometheus / Grafana.

```
# HELP mcpgw_requests_total Total proxied requests
# TYPE mcpgw_requests_total counter
mcpgw_requests_total 15423

# HELP mcpgw_corrections_total Successful self-healing corrections
# TYPE mcpgw_corrections_total counter
mcpgw_corrections_total 79
```

## Security Note

The MCP control plane is **read-only** — it exposes no mutation endpoints. It should be bound to `localhost` or an internal cluster network and not exposed publicly. Configure via `MCP_BIND_ADDR` env var (default `0.0.0.0:9090`).
