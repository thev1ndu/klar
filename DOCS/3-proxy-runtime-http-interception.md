# 3 — Proxy Runtime: HTTP Interception

## What This Component Does

The **Runtime** is the heart of MCP Gateway. It:
1. Receives every outbound API call from the downstream application
2. Forwards the request to the real external API
3. Inspects the response — if healthy, returns it unchanged
4. If the response signals a failure, kicks off the self-healing loop
5. On a successful retry, logs the fix and returns the corrected response

## Package: `internal/runtime`

### Files

| File | Responsibility |
|---|---|
| `proxy.go` | `net/http/httputil.ReverseProxy` wrapper; forwards requests |
| `interceptor.go` | Wraps the proxy; detects failures; drives retry loop |
| `throttle.go` | Adaptive token-bucket rate limiter |

### Proxy (`proxy.go`)

```go
// ProxyHandler creates a reverse proxy that forwards requests to target.
// target is the base URL of the external API (e.g. "https://api.stripe.com").
func NewProxyHandler(target *url.URL) http.Handler
```

Key points:
- Uses `httputil.ReverseProxy` with a custom `ModifyResponse` hook
- The `ModifyResponse` hook captures the raw response body before it is forwarded
- Does NOT buffer the full body on the happy path to keep latency low
- Buffers only when status >= 400 (failure branch)

### Interceptor (`interceptor.go`)

```go
// Interceptor wraps a proxy handler with failure detection and self-healing.
type Interceptor struct {
    proxy       http.Handler
    intelligence intelligence.Engine
    store        store.Store
    metrics     *Metrics
}

func (i *Interceptor) ServeHTTP(w http.ResponseWriter, r *http.Request)
```

**Self-healing loop:**

```
1. Clone original request (body is consumed once → must be buffered)
2. Forward to proxy
3. If status < 400 → write response, record success metric, return
4. If status >= 400:
   a. Read error body
   b. Query intelligence engine with (originalRequest, errorBody)
   c. If engine returns a Suggestion:
      - Apply suggestion to a new request clone
      - Re-forward corrected request
      - If success → save fix to store, emit event, return corrected response
      - If still failing → return original error (do not loop)
   d. If engine returns nothing → return original error
```

**Why only one retry?**  
Retrying more than once risks infinite loops and excessive latency. One smart retry is the contract. If it fails again, the error bubbles up and the caller handles it normally.

### Throttle (`throttle.go`)

```go
// Throttle is an adaptive token-bucket that reduces RPS when error rate rises.
type Throttle struct {
    mu          sync.Mutex
    tokens      float64
    maxTokens   float64
    refillRate  float64   // tokens per second (adjusted dynamically)
    lastRefill  time.Time
    errorWindow *slidingWindow
}

func (t *Throttle) Allow() bool
func (t *Throttle) RecordResult(success bool)
```

**Algorithm:**

```
Every request:
  - Refill tokens proportional to time elapsed * refillRate
  - If tokens >= 1 → consume 1, allow
  - Else → return 429 Too Many Requests immediately

Every 5 seconds (background goroutine):
  errorRate = failures / total in last 60s
  if errorRate > 5%  → refillRate = max(minRate, refillRate * 0.8)
  if errorRate < 1%  → refillRate = min(maxRate, refillRate * 1.05)
```

## Failure Detection Rules

A response is considered a **correctable failure** if:
- HTTP status is `400`, `422`, or `415`
- Response body contains one of: `"missing"`, `"required"`, `"invalid"`, `"unexpected field"`, `"unknown field"`

A response is **not** attempted to be corrected if:
- Status is `401` / `403` (auth — different fix class)
- Status is `404` (endpoint gone — structural, not field-level)
- Status is `429` (rate limit — handled by Throttle)
- Status is `5xx` (server error — not a request problem)

## Metrics Collected

| Metric name | Type | Description |
|---|---|---|
| `mcpgw_requests_total` | Counter | All proxied requests |
| `mcpgw_failures_total` | Counter | Requests that returned >= 400 |
| `mcpgw_corrections_total` | Counter | Successful self-healing corrections |
| `mcpgw_retry_latency_seconds` | Histogram | Latency added by the retry loop |
| `mcpgw_throttle_rejections_total` | Counter | Requests rejected by the token bucket |
