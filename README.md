# TimeServer (`GSTime`)

TimeServer is a lightweight HTTP time server built on **GSTime** and **GSTimeAssure**. It gives you accurate network time along with an honest margin of error, helps services check event ordering safely, and includes a clean browser clock and world clock view. Everything ships in a single Go binary, making it easy to run locally or in Docker.

## Highlights

- **Accurate time with honest bounds**: Serves both a fast `/tt` nanosecond timestamp pair and structured JSON endpoints (`/api/v1/gstime`, `/api/v1/assure/after`, `/api/v1/assure/before`, and `/api/v1/assure/watermark`) with certified uncertainty intervals and tri-state causality checks.
- **In-browser consensus via Go WebAssembly**: Runs an 8-sample Marzullo sync round in the browser using a reproducible, stripped Go WebAssembly binary (`gstime.wasm`) verified against `/wasm.sha256` with Web Crypto before execution.
- **Readable web interface**: Pairs light and dark themes with a live uncertainty envelope, an interactive causality workbench, world clocks, and a client sync plot. Set in `IBM Plex Sans` and `IBM Plex Mono` with tabular numerals so numbers stay steady as they tick.
- **Ready for production**: Exposes `/healthz` and `/readyz` probes, sets `COOP`/`COEP`/`CORP` isolation headers for high-resolution browser timers, and automatically resyncs if your local wall clock jumps.

## Gallery

| Desktop (Light) | Desktop (Dark) |
| :---: | :---: |
| ![Desktop Light](docs/gallery/desktop-light-top.png) | ![Desktop Dark](docs/gallery/desktop-dark-top.png) |

| Full Workbench (Desktop) | Mobile (390×844) |
| :---: | :---: |
| ![Desktop Full](docs/gallery/desktop-light-full.png) | ![Mobile Light](docs/gallery/mobile-light.png) |

## Quick Start

### Run Locally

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

- [Architecture & Design System](docs/ARCHITECTURE.md): Server dual-track architecture, Go WASM end-to-end assurance composition, and UI design tokens.
- [Deployment Guide](docs/DEPLOYMENT.md): Docker/OCI, `ko`, Kubernetes, `systemd`, reverse proxy headers, upstream unsmeared NTS/NTP fault domains, and VM suspend/migration continuity.
- [Reproducible WASM Pipeline](docs/REPRODUCIBLE_WASM.md): Reproducible stripped Go WASM build specification and client-side SHA-256 verification.

## License

See [LICENSE](LICENSE).
