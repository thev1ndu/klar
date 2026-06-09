# 1 — What Is MCP Gateway

## Purpose

MCP Gateway is a **client-side, self-healing API middleware** written in Go.  
It sits between your application and any external HTTP API. On a normal call it simply proxies the request. When the API returns an error (400, 422, etc.) the gateway enters a self-healing loop: it analyses the failure, generates a corrected request using rules and/or an LLM, and retries automatically — all within the same HTTP round-trip seen by the caller.

## Why it exists

External APIs change continuously (field renames, new required parameters, auth scheme updates). Every change breaks client integrations. Today the options are:

| Approach | Problem |
|---|---|
| Manual fix-and-redeploy | Slow — hours to days of downtime |
| Server-side gateway (Kong, Apigee) | Adds a network hop; does not auto-heal |
| Reactive monitoring | Only alerts; a human still fixes it |

MCP Gateway moves the fix into the caller's process with no extra network hop and no human in the loop.

## Core capabilities

| Capability | Description |
|---|---|
| **Self-healing** | Detects 4xx/5xx errors, rewrites the request, retries once |
| **Intelligence engine** | Rule-based heuristics + optional LLM call for complex rewrites |
| **Adaptive throttling** | Dynamic token-bucket that backs off when error rate rises |
| **Learning store** | Caches successful fixes so the same correction never needs an LLM call twice |
| **MCP control plane** | HTTP/JSON endpoint exposing live metrics and fix history queryable by humans or AI agents |

## What it is NOT

- Not a server-side reverse proxy (no extra network hop)
- Not a service mesh (no mTLS, no east-west traffic handling)
- Not a full API management platform

## Technology

| Layer | Technology |
|---|---|
| Runtime & all backend | Go 1.22+ |
| Container | Docker (distroless image) |
| Orchestration | Kubernetes (single Pod) |
| LLM provider | Pluggable — Anthropic / OpenAI / local model |
| Observability port | Prometheus-compatible `/metrics` |
| Control plane protocol | MCP over HTTP/JSON-RPC |
