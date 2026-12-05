# Deployment Guide

This guide covers building, deploying, and operating `timeserver` in production across containers, Kubernetes, and Linux `systemd`, including reverse-proxy headers, unsmeared upstream NTS/NTP fault-domain configuration, and VM suspend/migration continuity.

---

## 1. Container & OCI Deployment

### Multi-Architecture Docker Build

The repository `Dockerfile` builds the stripped Go 1.27.4 WASM client and the static Go server binary into a minimal distroless runtime image.

```bash
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t ghcr.io/lemon-mint/timeserver:latest \
  --push .
```

Run locally with custom configuration files mounted read-only:

```bash
docker run --rm -d \
  --name timeserver \
  -p 8080:8080 \
  -e PORT=8080 \
  -e TIMESERVER_CONFIG_FILE=/etc/timeserver/config.json \
  -e TIMESERVER_LEAPS_FILE=/etc/timeserver/leaps.gstl1 \
  -v /etc/timeserver:/etc/timeserver:ro \
  ghcr.io/lemon-mint/timeserver:latest
```

### Building with `ko`

If your deployment workflow uses [ko](https://ko.build/), pre-generate the embedded web & WASM bundle (`make web`) before invoking `ko build`:

```bash
make web
KO_DOCKER_REPO=ghcr.io/lemon-mint/timeserver \
  ko build --bare --platform=linux/amd64,linux/arm64 .
```

---

## 2. Kubernetes Deployment

Deploy `timeserver` with explicit liveness (`/healthz`) and readiness (`/readyz`) probes, read-only root filesystem, and non-root execution.

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: timeserver
  labels:
    app.kubernetes.io/name: timeserver
spec:
  replicas: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: timeserver
  template:
    metadata:
      labels:
        app.kubernetes.io/name: timeserver
    spec:
      securityContext:
        runAsNonRoot: true
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: timeserver
          image: ghcr.io/lemon-mint/timeserver:latest
          ports:
            - name: http
              containerPort: 8080
              protocol: TCP
          env:
            - name: PORT
              value: "8080"
            - name: TIMESERVER_CONFIG_FILE
              value: /etc/timeserver/config.json
            - name: TIMESERVER_LEAPS_FILE
              value: /etc/timeserver/leaps.gstl1
          volumeMounts:
            - name: config
              mountPath: /etc/timeserver
              readOnly: true
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
            initialDelaySeconds: 5
            periodSeconds: 15
          readinessProbe:
            httpGet:
              path: /readyz
              port: http
            initialDelaySeconds: 5
            periodSeconds: 10
          resources:
            requests:
              cpu: 50m
              memory: 64Mi
            limits:
              cpu: 500m
              memory: 256Mi
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
      volumes:
        - name: config
          configMap:
            name: timeserver-config
---
apiVersion: v1
kind: Service
metadata:
  name: timeserver
spec:
  selector:
    app.kubernetes.io/name: timeserver
  ports:
    - name: http
      port: 80
      targetPort: http
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: timeserver
  annotations:
    cert-manager.io/cluster-issuer: letsencrypt-prod
spec:
  ingressClassName: nginx
  tls:
    - hosts:
        - time.example.com
      secretName: timeserver-tls
  rules:
    - host: time.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: timeserver
                port:
                  number: 80
```

> **Note on `/readyz`:** `/readyz` reflects whether the server has an active, anchored time assurance state. Keep `/healthz` for process liveness so pods are not restarted during transient upstream holdover windows.

---

## 3. Linux `systemd` Unit

For bare-metal or dedicated VM deployments (preferred for minimal jitter and predictable monotonic clock behavior):

```ini
[Unit]
Description=GSTime HTTP Time & Assurance Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
DynamicUser=yes
ExecStart=/usr/local/bin/timeserver
Environment=PORT=8080
Environment=TIMESERVER_CONFIG_FILE=/etc/timeserver/config.json
Environment=TIMESERVER_LEAPS_FILE=/etc/timeserver/leaps.gstl1
Restart=on-failure
RestartSec=3s

# Sandboxing
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ProtectKernelTunables=yes
ProtectControlGroups=yes
RestrictNamespaces=yes
ReadOnlyPaths=/etc/timeserver

[Install]
WantedBy=multi-user.target
```

Enable and start the service:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now timeserver.service
```

---

## 4. Reverse Proxy Headers & WASM Delivery

`timeserver` emits cross-origin isolation headers so browsers expose high-resolution timers (`performance.now()`), and serves `/gstime.wasm` with `application/wasm` for streaming compilation (`WebAssembly.instantiateStreaming`).

When placing Nginx, Envoy, or Caddy in front of `timeserver`, ensure:

1. **Preserve Cross-Origin Isolation Headers**:
   - `Cross-Origin-Opener-Policy: same-origin`
   - `Cross-Origin-Embedder-Policy: require-corp`
   - `Cross-Origin-Resource-Policy: same-origin`
2. **Preserve `application/wasm` MIME Type** on `/gstime.wasm`.
3. **Disable Buffering and Caching on Time Endpoints** (`/tt`, `/time`, `/api/v1/*`) so proxy queues do not inflate RTT asymmetry or return stale timestamps.

### Nginx Example

```nginx
server {
    listen 443 ssl http2;
    server_name time.example.com;

    location ~ ^/(tt|time|api/v1/) {
        proxy_pass http://127.0.0.1:8080;
        proxy_buffering off;
        proxy_cache off;
        add_header Cache-Control "no-store" always;
        add_header Cross-Origin-Opener-Policy "same-origin" always;
        add_header Cross-Origin-Embedder-Policy "require-corp" always;
        add_header Cross-Origin-Resource-Policy "same-origin" always;
    }

    location = /gstime.wasm {
        proxy_pass http://127.0.0.1:8080;
        default_type application/wasm;
        add_header Cross-Origin-Opener-Policy "same-origin" always;
        add_header Cross-Origin-Embedder-Policy "require-corp" always;
        add_header Cross-Origin-Resource-Policy "same-origin" always;
    }

    location / {
        proxy_pass http://127.0.0.1:8080;
        add_header Cross-Origin-Opener-Policy "same-origin" always;
        add_header Cross-Origin-Embedder-Policy "require-corp" always;
        add_header Cross-Origin-Resource-Policy "same-origin" always;
    }
}
```

### Caddy Example

```caddyfile
time.example.com {
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

---

## 5. Upstream NTS / NTP Fault-Domain Configuration

By default, `timeserver` configures four independent upstream fault domains: `time.apple.com:123`, `time.meta.com:123`, `time.cloudflare.com:4460` (NTS-KE), and `time.google.com:123`. For strict unsmeared production deployments, supply a custom JSON configuration via `TIMESERVER_CONFIG_FILE` / `-config` using dedicated unsmeared NTS-KE/NTPv4 sources so smeared and unsmeared clocks are not mixed around leap seconds.

### Environment Variables & CLI Flags

| Environment Variable | CLI Flag | Default | Description |
| :--- | :--- | :--- | :--- |
| `PORT` / `ADDR` | `-addr` | `:8080` | TCP listen address (`-addr` overrides `ADDR`/`PORT`) |
| `TIMESERVER_POLL_INTERVAL` | `-poll-interval` | `64s` | Upstream GSTime poll interval |
| `TIMESERVER_QUERY_TIMEOUT` | `-query-timeout` | `5s` | Per-source query timeout |
| `TIMESERVER_CONFIG_FILE` | `-config` | _(default sources)_ | Path to JSON fault-domain & assurance configuration (hashed via RFC 8785 for `gstime.configId`) |
| `TIMESERVER_LEAPS_FILE` | `-leaps` | _(built-in)_ | Path to the leap-second history table (`GSTL1` format, identifying `gstime.leapHistoryId`) |
| `TIMESERVER_STATIC_DIR` | `-static-dir` | _(embedded `web/dist`)_ | Optional directory to serve static web assets from |
### Fault-Domain Best Practices

- **Prefer NTS-KE (RFC 8915)** over unauthenticated NTPv4 wherever available to prevent on-path offset spoofing.
- **Fault Budget `F`**: To tolerate `F` Byzantine or falseticker fault domains in Marzullo/intersection consensus, provision at least `3F + 1` (or `2F + 1` under non-Byzantine failure assumptions) independent upstream operators across distinct ASNs and geographic regions.
- **Leap History (`GSTL1`)**: Keep `TIMESERVER_LEAPS_FILE` updated ahead of IERS Bulletin C announcements so mapping generations advance cleanly without entering unanchored state.

---

## 6. VM Suspend, Live Migration & Continuity (`gosuda.org/gstime`)

Certified time assurance relies on bounded local oscillator drift between upstream consensus rounds. Virtualized environments introduce specific hazards:

- **Live Migration & Hypervisor Stalls**: When a VM is paused during live migration or CPU overcommit, the guest's wall clock and monotonic clock can experience abrupt stalls or steps. `gosuda.org/gstime` monitors clock continuity and, if a discontinuity exceeds the certified drift envelope, rotates the **Assurance Epoch ID** and transitions through **Holdover** or fails closed to **Unanchored/Desync** rather than certifying a stale bound.
- **Past Watermark Monotonicity**: Causality predicates (`After`, `Before`) respect the `gstime.pastWatermarkNs` (and `/api/v1/assure/watermark` `watermarkNs`) invariant so an instant previously certified as in the past is never invalidated by a backward step.
- **Production Recommendations**:
  - Pin `timeserver` nodes to hosts with stable TSC (`constant_tsc`, `nonstop_tsc`) and avoid aggressive VM live-migration pools for Tier-1 assurance nodes.
  - Disable competing host-level slew daemons (`chronyd`/`ntpd`) from making unannounced step adjustments while `timeserver` is running, or configure them for gentle slewing only.
  - Monitor `/api/v1/gstime` status transitions (`SYNCED` -> `HOLDOVER` -> `DESYNC`) and alert on sustained `HOLDOVER` or frequent `gstime.assuranceEpochId` rotations.
