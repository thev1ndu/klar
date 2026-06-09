# 8 — Docker: Containerization

## Strategy: Multi-Stage Build

The Dockerfile uses two stages:
1. **Builder** — full Go toolchain, compiles the binary
2. **Runtime** — distroless image, ~10MB, contains only the binary and CA certs

This keeps the final image minimal and avoids shipping the Go compiler or build cache.

## Dockerfile

```dockerfile
# ── Stage 1: Build ──────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w" -o /mcp-gateway ./cmd/mcp-gateway

# ── Stage 2: Runtime ────────────────────────────────────────────
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /mcp-gateway /mcp-gateway

# Ports: proxy | MCP control plane | Prometheus metrics
EXPOSE 8080 9090 9091

ENTRYPOINT ["/mcp-gateway"]
```

## .dockerignore

```
.git
DOCS
*.md
k8s
```

## Building & Running Locally

```bash
# Build
docker build -t mcp-gateway:latest .

# Run (LLM disabled for quick local test)
docker run --rm \
  -p 8080:8080 \
  -p 9090:9090 \
  -p 9091:9091 \
  -e LLM_PROVIDER=noop \
  -e LOG_LEVEL=debug \
  mcp-gateway:latest

# Test the proxy is up
curl http://localhost:9090/health
```

## Running with LLM enabled

```bash
docker run --rm \
  -p 8080:8080 -p 9090:9090 -p 9091:9091 \
  -e LLM_PROVIDER=anthropic \
  -e ANTHROPIC_API_KEY=$ANTHROPIC_API_KEY \
  -e LLM_MODEL=claude-haiku-4-5-20251001 \
  -v $(pwd)/data:/data \
  mcp-gateway:latest
```

## Image Size Targets

| Stage | Approximate size |
|---|---|
| Builder image | ~350 MB |
| Final distroless image | ~12 MB |

## Pushing to a Registry

```bash
docker tag mcp-gateway:latest <registry>/mcp-gateway:0.1.0
docker push <registry>/mcp-gateway:0.1.0
```

Update the image field in `k8s/pod.yaml` to match the pushed tag.

## Environment Variables Reference

| Variable | Default | Description |
|---|---|---|
| `PROXY_PORT` | `8080` | Port the reverse proxy listens on |
| `MCP_PORT` | `9090` | MCP control plane port |
| `METRICS_PORT` | `9091` | Prometheus scrape port |
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `LLM_PROVIDER` | `noop` | `anthropic` / `openai` / `noop` |
| `LLM_MODEL` | `""` | Model ID string |
| `LLM_TIMEOUT_MS` | `5000` | LLM call deadline in milliseconds |
| `ANTHROPIC_API_KEY` | `""` | API key (use Kubernetes Secret) |
| `OPENAI_API_KEY` | `""` | API key (use Kubernetes Secret) |
| `MIN_CONFIDENCE` | `0.5` | Discard suggestions below this threshold |
| `MAX_RPS` | `1000` | Upper bound for adaptive throttle |
| `MIN_RPS` | `10` | Lower bound for adaptive throttle |
| `STORE_PATH` | `/data/fixes.json` | Fix cache persistence path |
| `MAX_STORE_ENTRIES` | `10000` | LRU eviction cap |
