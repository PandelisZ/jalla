# Jalla Deployment Guide

This document provides comprehensive deployment instructions for the Jalla Go server in production environments.

## Table of Contents

- [Overview](#overview)
- [Docker Deployment](#docker-deployment)
- [Kubernetes Manifests](#kubernetes-manifests)
- [Environment Configuration](#environment-configuration)
- [Health Checks and Monitoring](#health-checks-and-monitoring)
- [Scaling Considerations](#scaling-considerations)

## Overview

**Note**: The existing `Dockerfile` in this repository is for the Rust implementation. The Jalla Go server requires a separate Docker configuration.

The Jalla Go server is a stateless HTTP service that:
- Provides OpenAI-compatible responses API
- Supports multiple LLM providers (OpenAI, Anthropic, Gemini)
- Uses Redis/Valkey for distributed state storage
- Supports failover and load balancing between providers
- Provides structured JSON logging via slog

### Default Ports

- HTTP Server: `8787` (configurable via `config.toml` or `JALLA_PORT` environment variable)
- Health Endpoints: Same port, paths `/health` and `/healthz`

### Build Requirements

- Go 1.24+
- Redis/Valkey (optional, for distributed deployments)
- Provider API keys

---

## Docker Deployment

### Multi-Stage Dockerfile

Create a `Dockerfile.go` in the project root:

```dockerfile
# syntax=docker/dockerfile:1.7

# Build stage
FROM golang:1.24-alpine AS builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git ca-certificates

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-w -s -X main.Version=$(git describe --tags --always 2>/dev/null || echo 'dev')" \
    -o jalla-server \
    cmd/server/main.go

# Final stage - minimal image
FROM gcr.io/distroless/static-debian12:nonroot

# Copy CA certificates for HTTPS
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/

# Copy binary
COPY --from=builder /app/jalla-server /jalla-server

# Copy default config (can be overridden via volume mount)
COPY --from=builder /app/config.example.toml /etc/jalla/config.toml

# Use non-root user
USER nonroot:nonroot

# Expose port
EXPOSE 8787

# Health check
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD ["/jalla-server", "-config", "/etc/jalla/config.toml"] || exit 1

ENTRYPOINT ["/jalla-server"]
CMD ["-config", "/etc/jalla/config.toml"]
```

### Building the Docker Image

```bash
# Build the image
docker build -f Dockerfile.go -t jalla-server:latest .

# Tag for registry
docker tag jalla-server:latest your-registry/jalla-server:v1.0.0

# Push to registry
docker push your-registry/jalla-server:v1.0.0
```

### Docker Run Commands

#### Basic Run (In-Memory Store)

```bash
docker run -d \
  --name jalla \
  -p 8787:8787 \
  -e OPENAI_API_KEY="sk-..." \
  -e ANTHROPIC_API_KEY="sk-ant-..." \
  -e JALLA_LOG_LEVEL="info" \
  jalla-server:latest
```

#### With Redis/Valkey

```bash
docker run -d \
  --name jalla \
  -p 8787:8787 \
  -e OPENAI_API_KEY="sk-..." \
  -e ANTHROPIC_API_KEY="sk-ant-..." \
  -e GEMINI_API_KEY="..." \
  -e FIREBASE_PROJECT_ID="your-project" \
  -e JALLA_LOG_LEVEL="info" \
  -v $(pwd)/config.toml:/etc/jalla/config.toml:ro \
  jalla-server:latest
```

#### Volume Mount for Configuration

```bash
docker run -d \
  --name jalla \
  -p 8787:8787 \
  -v $(pwd)/config/production.toml:/etc/jalla/config.toml:ro \
  -v $(pwd)/secrets:/run/secrets:ro \
  --env-file .env \
  jalla-server:latest
```

### Docker Compose Example

Create a `docker-compose.yml`:

```yaml
version: '3.8'

services:
  jalla:
    build:
      context: .
      dockerfile: Dockerfile.go
    ports:
      - "8787:8787"
    environment:
      - OPENAI_API_KEY=${OPENAI_API_KEY}
      - ANTHROPIC_API_KEY=${ANTHROPIC_API_KEY}
      - GEMINI_API_KEY=${GEMINI_API_KEY}
      - FIREBASE_PROJECT_ID=${FIREBASE_PROJECT_ID}
      - JALLA_LOG_LEVEL=info
    volumes:
      - ./config/production.toml:/etc/jalla/config.toml:ro
    depends_on:
      valkey:
        condition: service_healthy
    restart: unless-stopped
    healthcheck:
      test: ["CMD", "wget", "-q", "--spider", "http://localhost:8787/healthz"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 10s
    networks:
      - jalla-network

  valkey:
    image: valkey/valkey:8-alpine
    ports:
      - "6379:6379"
    volumes:
      - valkey-data:/data
    command: valkey-server --appendonly yes
    healthcheck:
      test: ["CMD", "valkey-cli", "ping"]
      interval: 10s
      timeout: 3s
      retries: 5
    restart: unless-stopped
    networks:
      - jalla-network

  # Optional: Prometheus for metrics
  prometheus:
    image: prom/prometheus:latest
    ports:
      - "9090:9090"
    volumes:
      - ./monitoring/prometheus.yml:/etc/prometheus/prometheus.yml:ro
      - prometheus-data:/prometheus
    command:
      - '--config.file=/etc/prometheus/prometheus.yml'
      - '--storage.tsdb.path=/prometheus'
    networks:
      - jalla-network

  # Optional: Grafana for dashboards
  grafana:
    image: grafana/grafana:latest
    ports:
      - "3000:3000"
    volumes:
      - grafana-data:/var/lib/grafana
      - ./grafana.json:/var/lib/grafana/dashboards/jalla.json:ro
    environment:
      - GF_SECURITY_ADMIN_PASSWORD=admin
    networks:
      - jalla-network

volumes:
  valkey-data:
  prometheus-data:
  grafana-data:

networks:
  jalla-network:
    driver: bridge
```

### Production Docker Compose

```yaml
version: '3.8'

services:
  jalla:
    image: your-registry/jalla-server:v1.0.0
    deploy:
      replicas: 3
      resources:
        limits:
          cpus: '2.0'
          memory: 1G
        reservations:
          cpus: '0.5'
          memory: 256M
      restart_policy:
        condition: any
        delay: 5s
        max_attempts: 3
    ports:
      - "8787"
    environment:
      - JALLA_LOG_LEVEL=warn
      - JALLA_PORT=8787
    secrets:
      - openai_api_key
      - anthropic_api_key
    configs:
      - source: jalla_config
        target: /etc/jalla/config.toml
    networks:
      - jalla-network
    healthcheck:
      test: ["CMD", "wget", "-q", "--spider", "http://localhost:8787/healthz"]
      interval: 10s
      timeout: 3s
      retries: 3

  valkey:
    image: valkey/valkey:8-alpine
    deploy:
      replicas: 1
      resources:
        limits:
          cpus: '1.0'
          memory: 512M
    volumes:
      - valkey-data:/data
    command: valkey-server --appendonly yes --maxmemory 256mb --maxmemory-policy allkeys-lru
    networks:
      - jalla-network

secrets:
  openai_api_key:
    external: true
  anthropic_api_key:
    external: true

configs:
  jalla_config:
    external: true

volumes:
  valkey-data:

networks:
  jalla-network:
    driver: overlay
```

---

## Kubernetes Manifests

### Namespace

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: jalla
  labels:
    app: jalla
    environment: production
```

### ConfigMap

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: jalla-config
  namespace: jalla
data:
  config.toml: |
    [server]
    bind_addr = "0.0.0.0:8787"
    require_auth = true

    [store]
    backend = "valkey"
    url = "redis://valkey:6379"
    ttl_secs = 3600
    key_prefix = "jalla:resp:"

    [providers.openai]
    enabled = true
    base_url = "https://api.openai.com"
    api_key_env = "OPENAI_API_KEY"
    responses_path = "/v1/responses"
    chat_completions_path = "/v1/chat/completions"

    [providers.anthropic]
    enabled = true
    base_url = "https://api.anthropic.com"
    api_key_env = "ANTHROPIC_API_KEY"
    messages_path = "/v1/messages"

    [[model]]
    name = "gpt-4.1"
    alias = "default"
    provider = "openai"

    [[model]]
    name = "gpt-4.1-mini"
    alias = "fast"
    provider = "openai"

    [[model]]
    name = "claude-sonnet-4-6"
    alias = "reasoning"
    provider = "anthropic"

    [[loadbalancing.rule]]
    alias = "default"
    primary = "openai"

    [[loadbalancing.rule.failover]]
    backend = "anthropic"
    model = "reasoning"
    on_status = [429, 500, 502, 503, 504]
```

### Secret

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: jalla-secrets
  namespace: jalla
type: Opaque
stringData:
  OPENAI_API_KEY: "sk-..."
  ANTHROPIC_API_KEY: "sk-ant-..."
  GEMINI_API_KEY: "..."
  FIREBASE_PROJECT_ID: "your-firebase-project"
```

### Deployment

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: jalla
  namespace: jalla
  labels:
    app: jalla
    version: v1.0.0
spec:
  replicas: 3
  strategy:
    type: RollingUpdate
    rollingUpdate:
      maxSurge: 1
      maxUnavailable: 0
  selector:
    matchLabels:
      app: jalla
  template:
    metadata:
      labels:
        app: jalla
        version: v1.0.0
    spec:
      securityContext:
        runAsNonRoot: true
        runAsUser: 65534
        fsGroup: 65534
      containers:
      - name: jalla
        image: your-registry/jalla-server:v1.0.0
        imagePullPolicy: Always
        ports:
        - containerPort: 8787
          name: http
          protocol: TCP
        env:
        - name: JALLA_LOG_LEVEL
          value: "info"
        - name: JALLA_PORT
          value: "8787"
        - name: OPENAI_API_KEY
          valueFrom:
            secretKeyRef:
              name: jalla-secrets
              key: OPENAI_API_KEY
        - name: ANTHROPIC_API_KEY
          valueFrom:
            secretKeyRef:
              name: jalla-secrets
              key: ANTHROPIC_API_KEY
        - name: GEMINI_API_KEY
          valueFrom:
            secretKeyRef:
              name: jalla-secrets
              key: GEMINI_API_KEY
        - name: FIREBASE_PROJECT_ID
          valueFrom:
            secretKeyRef:
              name: jalla-secrets
              key: FIREBASE_PROJECT_ID
        volumeMounts:
        - name: config
          mountPath: /etc/jalla
          readOnly: true
        resources:
          requests:
            memory: "256Mi"
            cpu: "250m"
          limits:
            memory: "1Gi"
            cpu: "1000m"
        livenessProbe:
          httpGet:
            path: /healthz
            port: 8787
          initialDelaySeconds: 10
          periodSeconds: 10
          timeoutSeconds: 5
          failureThreshold: 3
        readinessProbe:
          httpGet:
            path: /healthz
            port: 8787
          initialDelaySeconds: 5
          periodSeconds: 5
          timeoutSeconds: 3
          failureThreshold: 3
        startupProbe:
          httpGet:
            path: /healthz
            port: 8787
          initialDelaySeconds: 5
          periodSeconds: 5
          timeoutSeconds: 3
          failureThreshold: 10
        lifecycle:
          preStop:
            exec:
              command: ["/bin/sh", "-c", "sleep 10"]
        securityContext:
          allowPrivilegeEscalation: false
          readOnlyRootFilesystem: true
          capabilities:
            drop:
            - ALL
      volumes:
      - name: config
        configMap:
          name: jalla-config
      affinity:
        podAntiAffinity:
          preferredDuringSchedulingIgnoredDuringExecution:
          - weight: 100
            podAffinityTerm:
              labelSelector:
                matchExpressions:
                - key: app
                  operator: In
                  values:
                  - jalla
              topologyKey: kubernetes.io/hostname
      terminationGracePeriodSeconds: 30
```

### Service (ClusterIP)

```yaml
apiVersion: v1
kind: Service
metadata:
  name: jalla
  namespace: jalla
  labels:
    app: jalla
spec:
  type: ClusterIP
  ports:
  - port: 8787
    targetPort: 8787
    protocol: TCP
    name: http
  selector:
    app: jalla
```

### Service (LoadBalancer for external access)

```yaml
apiVersion: v1
kind: Service
metadata:
  name: jalla-lb
  namespace: jalla
  annotations:
    service.beta.kubernetes.io/aws-load-balancer-type: "nlb"
    service.beta.kubernetes.io/aws-load-balancer-scheme: "internet-facing"
spec:
  type: LoadBalancer
  ports:
  - port: 80
    targetPort: 8787
    protocol: TCP
    name: http
  - port: 443
    targetPort: 8787
    protocol: TCP
    name: https
  selector:
    app: jalla
```

### HorizontalPodAutoscaler

```yaml
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: jalla-hpa
  namespace: jalla
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: jalla
  minReplicas: 3
  maxReplicas: 20
  metrics:
  - type: Resource
    resource:
      name: cpu
      target:
        type: Utilization
        averageUtilization: 70
  - type: Resource
    resource:
      name: memory
      target:
        type: Utilization
        averageUtilization: 80
  behavior:
    scaleUp:
      stabilizationWindowSeconds: 60
      policies:
      - type: Percent
        value: 100
        periodSeconds: 15
    scaleDown:
      stabilizationWindowSeconds: 300
      policies:
      - type: Percent
        value: 10
        periodSeconds: 60
```

### Ingress (nginx)

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: jalla-ingress
  namespace: jalla
  annotations:
    nginx.ingress.kubernetes.io/proxy-body-size: "50m"
    nginx.ingress.kubernetes.io/proxy-read-timeout: "300"
    nginx.ingress.kubernetes.io/proxy-send-timeout: "300"
    nginx.ingress.kubernetes.io/ssl-redirect: "true"
    cert-manager.io/cluster-issuer: "letsencrypt-prod"
spec:
  ingressClassName: nginx
  tls:
  - hosts:
    - api.yourdomain.com
    secretName: jalla-tls
  rules:
  - host: api.yourdomain.com
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: jalla
            port:
              number: 8787
```

### Ingress (Traefik)

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: jalla-ingress
  namespace: jalla
  annotations:
    traefik.ingress.kubernetes.io/router.entrypoints: websecure
    traefik.ingress.kubernetes.io/router.tls: "true"
    traefik.ingress.kubernetes.io/router.middlewares: jalla-rate-limit@kubernetescrd
spec:
  ingressClassName: traefik
  rules:
  - host: api.yourdomain.com
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: jalla
            port:
              number: 8787
---
apiVersion: traefik.io/v1alpha1
kind: Middleware
metadata:
  name: rate-limit
  namespace: jalla
spec:
  rateLimit:
    average: 100
    burst: 150
```

### Valkey/Redis Deployment

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: valkey
  namespace: jalla
spec:
  replicas: 1
  selector:
    matchLabels:
      app: valkey
  template:
    metadata:
      labels:
        app: valkey
    spec:
      containers:
      - name: valkey
        image: valkey/valkey:8-alpine
        ports:
        - containerPort: 6379
        command:
        - valkey-server
        - --appendonly
        - "yes"
        - --maxmemory
        - "512mb"
        - --maxmemory-policy
        - "allkeys-lru"
        resources:
          requests:
            memory: "128Mi"
            cpu: "100m"
          limits:
            memory: "512Mi"
            cpu: "500m"
        volumeMounts:
        - name: data
          mountPath: /data
        livenessProbe:
          exec:
            command:
            - valkey-cli
            - ping
          initialDelaySeconds: 30
          periodSeconds: 10
        readinessProbe:
          exec:
            command:
            - valkey-cli
            - ping
          initialDelaySeconds: 5
          periodSeconds: 5
      volumes:
      - name: data
        persistentVolumeClaim:
          claimName: valkey-data
---
apiVersion: v1
kind: Service
metadata:
  name: valkey
  namespace: jalla
spec:
  selector:
    app: valkey
  ports:
  - port: 6379
    targetPort: 6379
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: valkey-data
  namespace: jalla
spec:
  accessModes:
  - ReadWriteOnce
  resources:
    requests:
      storage: 10Gi
```

### PodDisruptionBudget

```yaml
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: jalla-pdb
  namespace: jalla
spec:
  minAvailable: 2
  selector:
    matchLabels:
      app: jalla
```

---

## Environment Configuration

### Production config.toml Best Practices

```toml
# Production Configuration for Jalla

[server]
# Bind to all interfaces in containerized environments
bind_addr = "0.0.0.0:8787"
# Enable authentication in production
require_auth = true

[store]
# Use Redis/Valkey for distributed state in multi-instance deployments
backend = "valkey"
# Use Kubernetes service DNS or external Redis URL
url = "redis://valkey.jalla.svc.cluster.local:6379"
# 1 hour TTL for response storage
ttl_secs = 3600
# Prefix for keys to avoid collisions
key_prefix = "jalla:prod:resp:"

[providers.openai]
enabled = true
base_url = "https://api.openai.com"
# Environment variable containing the API key
api_key_env = "OPENAI_API_KEY"
responses_path = "/v1/responses"
chat_completions_path = "/v1/chat/completions"

[providers.anthropic]
enabled = true
base_url = "https://api.anthropic.com"
api_key_env = "ANTHROPIC_API_KEY"
messages_path = "/v1/messages"

[providers.google]
enabled = false
base_url = "https://generativelanguage.googleapis.com/v1beta"
api_key_env = "GEMINI_API_KEY"
generate_content_path = "/models/{model}:generateContent"

# Model aliases for simplified API usage
[[model]]
name = "gpt-4.1"
alias = "default"
provider = "openai"

[[model]]
name = "gpt-4.1-mini"
alias = "fast"
provider = "openai"

[[model]]
name = "claude-sonnet-4-6"
alias = "reasoning"
provider = "anthropic"

[[model]]
name = "gpt-4.1-mini"
alias = "chat-compat"
provider = "openai"
chat_completions = true

# Failover configuration for high availability
[[loadbalancing.rule]]
alias = "default"
primary = "openai"

[[loadbalancing.rule.failover]]
backend = "anthropic"
model = "reasoning"
on_status = [429, 500, 502, 503, 504]

# Pricing for cost tracking
[[pricing.model]]
name = "gpt-4.1"
input_per_mtok_usd = 2.00
cached_input_per_mtok_usd = 0.20
output_per_mtok_usd = 8.00

[[pricing.model]]
name = "gpt-4.1-mini"
input_per_mtok_usd = 0.40
cached_input_per_mtok_usd = 0.04
output_per_mtok_usd = 1.60

[[pricing.model]]
name = "claude-sonnet-4-6"
input_per_mtok_usd = 3.00
cached_input_per_mtok_usd = 0.30
output_per_mtok_usd = 15.00
```

### Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `JALLA_LOG_LEVEL` | Log level (debug, info, warn, error) | info |
| `JALLA_PORT` | Server port | 8787 |
| `OPENAI_API_KEY` | OpenAI API key | - |
| `ANTHROPIC_API_KEY` | Anthropic API key | - |
| `GEMINI_API_KEY` | Google Gemini API key | - |
| `FIREBASE_PROJECT_ID` | Firebase project for authentication | - |

### Secret Management

#### Kubernetes Secrets

```bash
# Create secrets from literal values
kubectl create secret generic jalla-secrets \
  --from-literal=OPENAI_API_KEY="sk-..." \
  --from-literal=ANTHROPIC_API_KEY="sk-ant-..." \
  --from-literal=FIREBASE_PROJECT_ID="your-project" \
  -n jalla

# Or from file
echo -n "sk-..." > openai_key.txt
kubectl create secret generic jalla-secrets \
  --from-file=OPENAI_API_KEY=openai_key.txt \
  -n jalla
rm openai_key.txt
```

#### External Secrets Operator

```yaml
apiVersion: external-secrets.io/v1beta1
kind: ExternalSecret
metadata:
  name: jalla-secrets
  namespace: jalla
spec:
  refreshInterval: 1h
  secretStoreRef:
    kind: ClusterSecretStore
    name: aws-secrets-manager
  target:
    name: jalla-secrets
    creationPolicy: Owner
  data:
  - secretKey: OPENAI_API_KEY
    remoteRef:
      key: production/jalla
      property: openai_api_key
  - secretKey: ANTHROPIC_API_KEY
    remoteRef:
      key: production/jalla
      property: anthropic_api_key
```

#### Sealed Secrets (Bitnami)

```bash
# Install kubeseal
# Encrypt secret
kubectl create secret generic jalla-secrets \
  --from-literal=OPENAI_API_KEY="sk-..." \
  --dry-run=client -o yaml | \
  kubeseal --controller-namespace=sealed-secrets \
           --controller-name=sealed-secrets \
           --format yaml > sealed-secret.yaml

# Apply sealed secret
kubectl apply -f sealed-secret.yaml
```

### Config Reloading

**Important**: Jalla does not support hot reloading of configuration. Changes to `config.toml` or environment variables require a restart of the service.

#### Rolling Restart

```bash
# Kubernetes
kubectl rollout restart deployment/jalla -n jalla

# Docker Compose
docker-compose restart jalla

# Docker
docker restart jalla
```

---

## Health Checks and Monitoring

### Health Endpoints

#### /health - Basic Health Check

Returns basic health status:

```bash
curl http://localhost:8787/health
```

Response:
```json
{
  "status": "healthy",
  "timestamp": "2024-01-15T10:30:00Z",
  "version": "0.1.0"
}
```

Status codes:
- `200 OK` - Server is healthy
- `503 Service Unavailable` - Server is draining (graceful shutdown)

#### /healthz - Kubernetes Health Check

Simplified endpoint for Kubernetes probes:

```bash
curl http://localhost:8787/healthz
```

Response:
```json
{
  "status": "ok",
  "timestamp": "2024-01-15T10:30:00Z"
}
```

#### /metrics - Prometheus Metrics

**Note**: Currently a placeholder endpoint. Full Prometheus metrics implementation is planned.

```bash
curl http://localhost:8787/metrics
```

### Kubernetes Probe Configuration

```yaml
livenessProbe:
  httpGet:
    path: /healthz
    port: 8787
  initialDelaySeconds: 10
  periodSeconds: 10
  timeoutSeconds: 5
  failureThreshold: 3

readinessProbe:
  httpGet:
    path: /healthz
    port: 8787
  initialDelaySeconds: 5
  periodSeconds: 5
  timeoutSeconds: 3
  failureThreshold: 3

startupProbe:
  httpGet:
    path: /healthz
    port: 8787
  initialDelaySeconds: 5
  periodSeconds: 5
  timeoutSeconds: 3
  failureThreshold: 10
```

### Logging

Jalla uses structured JSON logging via Go's `slog` package.

#### Log Levels

Set via `JALLA_LOG_LEVEL` environment variable:

- `debug` - Detailed debugging information
- `info` - General operational information (default)
- `warn` - Warning messages
- `error` - Error messages only

#### Log Format

Example log output:

```json
{"time":"2024-01-15T10:30:00.123Z","level":"INFO","msg":"Configuration loaded","bind_addr":":8787","store_backend":"valkey","require_auth":true}
{"time":"2024-01-15T10:30:00.456Z","level":"INFO","msg":"Store initialized","backend":"valkey"}
{"time":"2024-01-15T10:30:00.789Z","level":"INFO","msg":"Starting server","addr":":8787"}
```

#### Request Logging

All HTTP requests are logged with:

```json
{
  "time": "2024-01-15T10:30:00.123Z",
  "level": "INFO",
  "msg": "request completed",
  "request_id": "req_abc123",
  "method": "POST",
  "path": "/v1/responses",
  "status": 200,
  "duration_ms": 1234,
  "bytes_in": 1024,
  "bytes_out": 2048
}
```

### Failover Statistics

The router tracks failover statistics via `GetFailoverStats()`:

```go
type FailoverStats struct {
    TotalFailovers   uint64  // Total number of failover attempts
    SuccessfulFails  uint64  // Successful failovers
    FailedFailovers  uint64  // Failed failovers
    TTFTTimeouts     uint64  // Time To First Token timeouts
}
```

**Note**: Currently, these statistics are in-memory only and reset on restart. Future versions will expose these via the metrics endpoint.

### Grafana Dashboard

A sample Grafana dashboard is provided in `grafana.json`. Import it into your Grafana instance:

1. Navigate to Dashboards > Import
2. Upload `grafana.json` or paste the JSON content
3. Select your Prometheus datasource
4. Save the dashboard

The dashboard includes panels for:
- Requests per second by provider
- Error rate percentage
- Request latency (P50/P95)
- Time To First Token (P50/P95)
- Stream duration
- Tokens per second

### Prometheus Configuration

```yaml
# prometheus.yml
global:
  scrape_interval: 15s

scrape_configs:
  - job_name: 'jalla'
    static_configs:
      - targets: ['jalla:8787']
    metrics_path: /metrics
    scrape_interval: 15s
```

---

## Scaling Considerations

### Stateless Design

Jalla is designed to be stateless, with the following exceptions:

1. **Store dependency** - Response context is stored in Redis/Valkey for multi-turn conversations
2. **In-memory failover stats** - Statistics are per-instance and not shared

This design allows for horizontal scaling with multiple instances behind a load balancer.

### Redis/Valkey for Distributed State

For deployments with multiple Jalla instances:

1. **Always use Redis/Valkey** (not memory store)
2. **Enable persistence** in Valkey for durability
3. **Configure appropriate TTL** based on your conversation retention needs
4. **Monitor memory usage** and set appropriate limits

```toml
[store]
backend = "valkey"
url = "redis://valkey:6379"
ttl_secs = 3600  # 1 hour
key_prefix = "jalla:resp:"
```

### Load Balancer Configuration

#### Nginx

```nginx
upstream jalla {
    least_conn;
    server jalla-1:8787;
    server jalla-2:8787;
    server jalla-3:8787;
    
    keepalive 32;
}

server {
    listen 80;
    server_name api.yourdomain.com;
    
    location / {
        proxy_pass http://jalla;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        
        # Streaming support
        proxy_buffering off;
        proxy_read_timeout 300s;
        proxy_send_timeout 300s;
    }
}
```

#### HAProxy

```haproxy
global
    maxconn 4096

defaults
    mode http
    timeout connect 5s
    timeout client 300s
    timeout server 300s
    option httpchk GET /healthz

backend jalla
    balance roundrobin
    option httpchk GET /healthz
    http-check expect status 200
    server jalla-1 jalla-1:8787 check
    server jalla-2 jalla-2:8787 check
    server jalla-3 jalla-3:8787 check
```

### Provider Rate Limiting Considerations

When scaling Jalla horizontally, consider provider rate limits:

1. **Load balance across providers** - Use failover rules to distribute load
2. **Monitor rate limit headers** - Jalla respects `Retry-After` headers
3. **Configure appropriate timeouts** - Account for rate limit delays
4. **Use multiple API keys** if your provider supports it

```toml
# Failover configuration for handling rate limits
[[loadbalancing.rule]]
alias = "default"
primary = "openai"

[[loadbalancing.rule.failover]]
backend = "anthropic"
model = "reasoning"
on_status = [429, 500, 502, 503, 504]
```

### Resource Requirements

Recommended resource allocation per instance:

| Resource | Minimum | Recommended |
|----------|---------|-------------|
| CPU | 250m | 1000m |
| Memory | 256Mi | 1Gi |
| Network | 100Mbps | 1Gbps |

### Autoscaling Guidelines

Use HPA for automatic scaling based on:

- **CPU utilization** (70% target)
- **Memory utilization** (80% target)
- **Custom metrics** (requests/second, if available)

```yaml
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: jalla-hpa
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: jalla
  minReplicas: 3
  maxReplicas: 20
  metrics:
  - type: Resource
    resource:
      name: cpu
      target:
        type: Utilization
        averageUtilization: 70
```

### Database Connection Pooling

When using Redis/Valkey, configure connection pools appropriately:

```toml
[store]
backend = "valkey"
url = "redis://valkey:6379"
pool_size = 20
min_idle_conns = 5
```

For high-traffic deployments, consider using a Redis connection pooler like:
- Twemproxy
- Redis Cluster Proxy
- Envoy Redis proxy

---

## Security Best Practices

1. **Enable authentication** in production (`require_auth = true`)
2. **Use Firebase Auth** for token validation
3. **Store API keys in Kubernetes Secrets** or external secret managers
4. **Enable TLS** at the ingress/load balancer level
5. **Run as non-root user** in containers
6. **Use read-only root filesystem** in Kubernetes
7. **Drop all capabilities** in Kubernetes security context
8. **Network policies** to restrict pod-to-pod communication
9. **Regularly rotate API keys** for providers
10. **Monitor and alert** on error rates and unusual patterns

---

## Troubleshooting

### Common Issues

#### Connection Refused to Redis/Valkey

```
Error: Redis connection failed
```

- Verify Redis/Valkey is running and accessible
- Check network policies
- Verify connection URL format: `redis://host:port`

#### API Key Not Found

```
WARN OpenAI provider enabled but no API key found
```

- Verify environment variables are set correctly
- Check secret mounting in Kubernetes
- Ensure `api_key_env` in config matches environment variable name

#### High Memory Usage

- Check store TTL settings
- Monitor Redis memory usage
- Reduce `max_entries` for memory store
- Enable memory limits in container resources

#### Slow Response Times

- Check provider latency
- Review failover configuration
- Monitor Redis latency
- Scale horizontally if needed

---

## References

- [Jalla Architecture](ARCHITECTURE.md)
- [Jalla README](README_GO.md)
- [Example Configuration](config.example.toml)
- [Grafana Dashboard](grafana.json)
