# 7 — Kubernetes: Single Pod Deployment

## Overview

The entire MCP Gateway runs as **one Pod** in Kubernetes. No sidecar containers, no init containers for the MVP. The Pod contains one container running the compiled Go binary.

## Resources

| File | Purpose |
|---|---|
| `k8s/configmap.yaml` | Runtime configuration as env vars |
| `k8s/pod.yaml` | Pod definition (single container) |
| `k8s/service.yaml` | ClusterIP Service exposing ports 8080, 9090, 9091 |

## ConfigMap (`k8s/configmap.yaml`)

All configuration is injected as environment variables:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: mcp-gateway-config
data:
  PROXY_PORT: "8080"
  MCP_PORT: "9090"
  METRICS_PORT: "9091"
  LOG_LEVEL: "info"
  MIN_CONFIDENCE: "0.5"
  MAX_STORE_ENTRIES: "10000"
  STORE_PATH: "/data/fixes.json"
  MAX_RPS: "1000"
  MIN_RPS: "10"
  # LLM settings (optional — gateway works without LLM)
  LLM_PROVIDER: "anthropic"         # anthropic | openai | noop
  LLM_MODEL: "claude-haiku-4-5-20251001"
  LLM_TIMEOUT_MS: "5000"
```

The `ANTHROPIC_API_KEY` (or `OPENAI_API_KEY`) is stored in a separate Kubernetes Secret and mounted as an env var — never in the ConfigMap.

## Pod Manifest (`k8s/pod.yaml`)

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: mcp-gateway
  labels:
    app: mcp-gateway
spec:
  containers:
    - name: mcp-gateway
      image: mcp-gateway:latest
      ports:
        - containerPort: 8080   # proxy
        - containerPort: 9090   # MCP control plane
        - containerPort: 9091   # Prometheus metrics
      envFrom:
        - configMapRef:
            name: mcp-gateway-config
      env:
        - name: ANTHROPIC_API_KEY
          valueFrom:
            secretKeyRef:
              name: mcp-gateway-secrets
              key: anthropic-api-key
      resources:
        requests:
          cpu: "100m"
          memory: "128Mi"
        limits:
          cpu: "500m"
          memory: "512Mi"
      livenessProbe:
        httpGet:
          path: /health
          port: 9090
        initialDelaySeconds: 5
        periodSeconds: 10
      readinessProbe:
        httpGet:
          path: /health
          port: 9090
        initialDelaySeconds: 3
        periodSeconds: 5
      volumeMounts:
        - name: fix-store
          mountPath: /data
  volumes:
    - name: fix-store
      emptyDir: {}    # replace with PVC for persistence
```

## Service Manifest (`k8s/service.yaml`)

```yaml
apiVersion: v1
kind: Service
metadata:
  name: mcp-gateway
spec:
  selector:
    app: mcp-gateway
  ports:
    - name: proxy
      port: 8080
      targetPort: 8080
    - name: mcp
      port: 9090
      targetPort: 9090
    - name: metrics
      port: 9091
      targetPort: 9091
  type: ClusterIP
```

## Applying the Manifests

```bash
# Create the LLM API key secret first
kubectl create secret generic mcp-gateway-secrets \
  --from-literal=anthropic-api-key=$ANTHROPIC_API_KEY

# Apply everything
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/pod.yaml
kubectl apply -f k8s/service.yaml

# Check status
kubectl get pod mcp-gateway
kubectl logs mcp-gateway

# Test the proxy
kubectl port-forward pod/mcp-gateway 8080:8080
curl http://localhost:8080/your-api-path
```

## Health Checks

The `/health` endpoint on port `9090` returns:

```json
{
  "status": "ok",
  "uptime_seconds": 3600,
  "version": "0.1.0",
  "go_version": "go1.22.0"
}
```

Returns `200` when healthy, `503` if the proxy is not accepting requests.
