# 2 — Architecture & System Design

## Single-Pod Deployment Model

The entire MCP Gateway runs as **one Go binary inside one Kubernetes Pod**.  
Three logical ports are exposed:

| Port | Purpose |
|---|---|
| `8080` | Proxy endpoint — applications send API calls here |
| `9090` | MCP control plane — metrics, fix history, live state |
| `9091` | Prometheus `/metrics` scrape endpoint |

## Component Map

```
┌──────────────────────────────────────────────────────────────────┐
│                     mcp-gateway Pod                              │
│                                                                  │
│  ┌─────────────┐   ┌──────────────────┐   ┌──────────────────┐  │
│  │   Runtime   │   │  Intelligence    │   │   MCP Control    │  │
│  │  (proxy)    │──►│  Engine          │   │   Plane          │  │
│  │  :8080      │   │  rules + LLM     │   │   :9090          │  │
│  └──────┬──────┘   └────────┬─────────┘   └──────────────────┘  │
│         │                   │                       ▲            │
│         │ telemetry         │ fix result            │            │
│         ▼                   ▼                       │            │
│  ┌──────────────────────────────────────────────────┤            │
│  │              Learning Store (in-memory + file)   │────────────┘
│  └──────────────────────────────────────────────────┘            │
│                                                                  │
│  ┌─────────────┐                                                 │
│  │  Prometheus │  :9091                                          │
│  │  /metrics   │                                                 │
│  └─────────────┘                                                 │
└──────────────────────────────────────────────────────────────────┘
          │ :8080                          │ :9090
          ▼                                ▼
  Downstream app               Operator / AI agent
  (sends API calls)            (queries state, history)
          │
          ▼
  External APIs (Stripe, GitHub, etc.)
```

## Request Flow (happy path)

```
Caller ──► Runtime proxy ──► External API ──► 200 OK ──► Caller
```

## Request Flow (self-healing path)

```
Caller ──► Runtime proxy ──► External API ──► 4xx Error
                │
                ▼
         Intelligence Engine
         1. Check learning store (cached fix?)
            └─ yes → apply fix immediately
            └─ no  → run rule-based heuristics
                      └─ matched → apply
                      └─ no match → call LLM
                ▼
         Apply corrected request
                │
                ▼
         Runtime proxy ──► External API ──► 200 OK
                │
                ▼
         Store fix in learning store
                │
                ▼
         Emit correction event to MCP plane
                │
                ▼
         Return 200 OK to Caller
```

## Package Layout

```
cmd/
  mcp-gateway/
    main.go             ← wires everything together, starts servers

internal/
  config/
    config.go           ← env-var / YAML config struct
  runtime/
    proxy.go            ← reverse-proxy handler
    interceptor.go      ← failure detection, retry loop
    throttle.go         ← adaptive token-bucket rate limiter
  intelligence/
    engine.go           ← orchestrates rules → LLM pipeline
    rules.go            ← rule-based rewrite strategies
    llm.go              ← LLM client (Anthropic / OpenAI)
  mcp/
    server.go           ← HTTP/JSON-RPC MCP control plane
    resources.go        ← MCP resource handlers (metrics, fixes)
  store/
    store.go            ← thread-safe in-memory fix cache

k8s/
  pod.yaml
  configmap.yaml
  service.yaml

Dockerfile
.dockerignore
go.mod
```

## Data Flow Between Packages

```
config ◄──────────────── all packages read config at startup
  │
runtime ──(failure)──► intelligence ──(fix)──► runtime (retry)
  │                         │
  │                         ▼
  │                       store  (read/write cached fixes)
  │
  ▼
mcp  ◄──(telemetry events)── runtime
```

## Key Design Decisions

| Decision | Choice | Reason |
|---|---|---|
| Single binary | Yes | Simple Kubernetes pod; no sidecar needed |
| In-process proxy | `net/http` ReverseProxy | No network hop; low latency |
| LLM call | Optional / async | Only triggered when rules fail; non-blocking |
| Fix storage | In-memory map + JSON file | Survives pod restarts via mounted volume |
| MCP protocol | HTTP + JSON-RPC | Easy to curl; AI agents can call directly |
