# TimeServer (`GSTime`)

High-precision HTTP time server combining **GSTime** (unsmeared network time with fault-domain consensus), **GSTimeAssure** (certified uncertainty intervals and tri-state causality predicates), a **reproducible stripped Go 1.27.4 WebAssembly** client engine, and a modern luminous web interface.

## Highlights

- **Dual-Track Time & Assurance**: Serves both the ultra-lightweight `/tt` nanosecond pair (`t1$t2`) and full JSON **GSTimeAssure** certified intervals (`/api/v1/gstime`, `/api/v1/assure/after?ts=...`, `/api/v1/assure/before?ts=...`, `/api/v1/assure/watermark`).
- **End-to-End Client Consensus in Go WASM**: Runs an 8-sample Marzullo intersection burst in the browser via a stripped, bit-for-bit reproducible Go 1.27.4 WebAssembly binary (`gstime.wasm`) verified client-side against `/wasm.sha256` using Web Crypto `SHA-256`.
- **Modern Luminous UI**: Serene grayscale surfaces with state-driven luminous energy, hue-shifted `"1 + 1 = 3"` chromatics, `Google Sans Flex` tabular numerals, Light/Dark themes, live certified interval envelope visualization, interactive causality workbench, world clock matrix, and client Marzullo plot.
- **Fail-Closed Operations**: Exposes `/healthz` and `/readyz`, enforces `COOP`/`COEP`/`CORP` isolation headers, and detects client wall-clock jumps automatically.

## Gallery

| Desktop (Light) | Desktop (Dark) |
| :---: | :---: |
| ![Desktop Light](docs/gallery/desktop-light-top.png) | ![Desktop Dark](docs/gallery/desktop-dark-top.png) |

| Full Workbench (Desktop) | Mobile (390×844) |
| :---: | :---: |
| ![Desktop Full](docs/gallery/desktop-light-full.png) | ![Mobile Light](docs/gallery/mobile-light.png) |

## Quick Start

### Run Locally (Go 1.27.4+)

```bash
make web
go run .
```

Open [http://localhost:8080](http://localhost:8080) in your browser.

### Run with Docker

```bash
docker build -t timeserver:local .
docker run --rm -p 8080:8080 timeserver:local
```

### Verify Reproducible WASM Build

```bash
./scripts/verify-reproducible-wasm.sh
```

## HTTP API Reference

| Endpoint | Method | Description |
| :--- | :--- | :--- |
| `/` | `GET` | GSTime web interface (embedded static assets) |
| `/tt` | `GET` | Legacy nanosecond pair formatted as `<t1_ns>$<t2_ns>` |
| `/time` | `GET` | Legacy `timeutil.TimeHandler` compatibility endpoint |
| `/api/v1/gstime` | `GET` | Current GSTime & GSTimeAssure snapshot (`gstime.status`, `gstime.intervalEarliestNs`, `gstime.estimateNs`, `gstime.intervalLatestNs`, `gstime.pastWatermarkNs`, `sources`, `gstime.leapHistoryId`, `gstime.configId`, `gstime.assuranceEpochId`) |
| `/api/v1/assure/after?ts=<int64>` | `GET` | Evaluates `After(ts)` returning tri-state `CertainYes`, `CertainNo`, or `Unknown` with `intervalEarliestNs` / `intervalLatestNs` |
| `/api/v1/assure/before?ts=<int64>` | `GET` | Evaluates `Before(ts)` returning tri-state `CertainYes`, `CertainNo`, or `Unknown` with `intervalEarliestNs` / `intervalLatestNs` |
| `/api/v1/assure/watermark` | `GET` | Returns the monotonic `watermarkNs`, `status`, `reason`, and `available` flag |
| `/wasm.sha256` | `GET` | Expected SHA-256 digest of `gstime.wasm` for browser verification |
| `/healthz` | `GET` | Liveness probe |
| `/readyz` | `GET` | Readiness probe (reflects upstream time assurance readiness) |

### Quick `curl` Examples

```bash
# Raw nanosecond server receive/transmit pair
curl -s http://localhost:8080/tt

# Full GSTimeAssure snapshot and fault-domain metadata
curl -s http://localhost:8080/api/v1/gstime | jq .

# Tri-state causality predicate
curl -s "http://localhost:8080/api/v1/assure/after?ts=1735689600000000000" | jq .
```

## Configuration

`timeserver` defaults to 4 independent upstream sources (`time.apple.com:123`, `time.meta.com:123`, `time.cloudflare.com:4460` via NTS-KE, and `time.google.com:123`) and listens on `:8080`.

| Environment Variable | CLI Flag | Default | Description |
| :--- | :--- | :--- | :--- |
| `PORT` / `ADDR` | `-addr` | `:8080` | HTTP listen address (`-addr` overrides `ADDR`/`PORT`) |
| `TIMESERVER_POLL_INTERVAL` | `-poll-interval` | `64s` | Upstream GSTime poll interval |
| `TIMESERVER_QUERY_TIMEOUT` | `-query-timeout` | `5s` | Per-source upstream query timeout |
| `TIMESERVER_LEAPS_FILE` | `-leaps` | _(built-in)_ | Path to canonical `GSTL1` leap history file |
| `TIMESERVER_CONFIG_FILE` | `-config` | _(default sources)_ | Path to JSON `gstime` config file |
| `TIMESERVER_STATIC_DIR` | `-static-dir` | _(embedded `web/dist`)_ | Optional directory to serve static assets from |

## Documentation

- [Architecture & Design System](docs/ARCHITECTURE.md) — Server dual-track architecture, Go WASM end-to-end assurance composition, and visual identity tokens.
- [Deployment Guide](docs/DEPLOYMENT.md) — Docker/OCI, `ko`, Kubernetes, `systemd`, reverse proxy headers, upstream unsmeared NTS/NTP fault domains, and VM suspend/migration continuity.
- [Reproducible WASM Pipeline](docs/REPRODUCIBLE_WASM.md) — Exact Go 1.27.4 reproducible stripped WASM build specification and client-side SHA-256 verification.

## License

See [LICENSE](LICENSE).
