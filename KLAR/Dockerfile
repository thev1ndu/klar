# ── Stage 1: Build ──────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w" -o /mcp-gateway ./cmd/mcp-gateway

# ── Stage 2: Runtime ────────────────────────────────────────────────────────
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /mcp-gateway /mcp-gateway

# proxy | MCP control plane | Prometheus metrics
EXPOSE 8080 9090 9091

ENTRYPOINT ["/mcp-gateway"]
