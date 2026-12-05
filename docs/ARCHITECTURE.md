# Architecture & Design System

This document describes the server-side **GSTime / GSTimeAssure** architecture, the **Go WebAssembly** client consensus and assurance composition pipeline, and the visual design system powering the web interface.

---

## 1. Dual-Track Server Architecture

`timeserver` exposes two complementary time tracks from a single Go binary with embedded static assets:

```text
Upstream Unsmeared NTS-KE / NTPv4 Fault Domains
                    │
                    ▼
   gosuda.org/gstime Consensus & Leap Table (GSTL1)
                    │
        ┌───────────┴───────────┐
        ▼                       ▼
  Track A: Legacy /tt     Track B: GSTimeAssure API
  (t1_ns$t2_ns raw pair)  (/api/v1/gstime, /api/v1/assure/*)
        │                       │
        └───────────┬───────────┘
                    ▼
        Browser Client (Go WASM + UI)
```

### Track A: Low-Overhead Nanosecond Pair (`/tt`)
- Captures server receive (`t1`) and transmit (`t2`) timestamps in nanoseconds and writes `t1$t2` using a stack-allocated `[48]byte` buffer with zero heap allocations.
- Used by clients performing multi-sample RTT bursts (8 samples per round) to measure network asymmetry and isolate outliers.

### Track B: GSTime & GSTimeAssure (`/api/v1/gstime`, `/api/v1/assure/*`)
- **Fault-Domain Consensus**: Aggregates independent unsmeared NTS-KE and NTPv4 sources respecting fault budget `F` and eligible domain counts.
- **Certified Interval**: Computes `[intervalEarliestNs, estimateNs, intervalLatestNs]` under `gstime` along with a monotonic `Past Watermark` (`gstime.pastWatermarkNs`, also exposed at `/api/v1/assure/watermark`).
- **Provenance Metadata**: Publishes `gstime.leapHistoryId` (`GSTL1`), canonical RFC 8785 `gstime.configId`, `gstime.assuranceEpochId`, `gstime.assuranceGeneration`, and `gstime.mappingGeneration`.
- **Tri-State Causality Predicates**:
  - `After(target)`: `CertainYes` iff `Earliest > target`, `CertainNo` iff `Latest <= target`, otherwise `Unknown`.
  - `Before(target)`: `CertainYes` iff `Latest < target`, `CertainNo` iff `Earliest >= target`, otherwise `Unknown`.
- **Operational States**: Transitions deterministically between `SYNCED`, `HOLDOVER`, `DESYNC`, and `UNANCHORED` based on upstream quorum health and local oscillator drift bounds.

---

## 2. Go WASM Client & End-to-End Assurance Composition

The browser client (`web/assets/app.js`) loads the stripped Go WebAssembly module (`gstime.wasm`) via `wasm_exec.js` and verifies its SHA-256 digest against `/wasm.sha256` before calling `WebAssembly.instantiate`.

### Synchronization Round
1. **Server Snapshot**: Fetches `/api/v1/gstime` to obtain the server's certified uncertainty half-width (`gstime.symmetricEpsilonNs`), `gstime.pastWatermarkNs`, operational status (`gstime.status`), and fault-domain metadata (`sources`, `gstime.eligibleDomains`, `gstime.faultBudget`).
2. **8-Sample RTT Burst**: Issues 8 sequential `GET /tt` requests recording client `t0` and `t3` timestamps. For each sample, `window.gstimeWasm.computeSample(t0Ms, t1Str, t2Str, t3Ms)` computes:
   - `offset = ((t1 - t0) + (t2 - t3)) / 2`
   - `rtt = max(0, (t3 - t0) - (t2 - t1))` (negative RTTs clamp to `0`)
   - `error = rtt / 2`
3. **Marzullo Intersection**: Passes all sample intervals (`offsetNsStr`, `errorNsStr`) to `window.gstimeWasm.intersect(samples)` to reject network-spike outliers and converge on the tightest maximum-agreement interval `[low, high]`, yielding client offset and `ε_client = (high - low) / 2`.
4. **End-to-End Composition**: Combines server and client bounds conservatively:
   - `ε_total = ε_server + ε_client`
   - `Earliest_e2e = ServerEarliest - ε_client` (or `Estimate - ε_client` when server interval is absent)
   - `Latest_e2e = ServerLatest + ε_client` (or `Estimate + ε_client` when server interval is absent)
5. **Local Causality Evaluation**: `window.gstimeWasm.evaluateAssure(clientNowNsStr, offsetNsStr, errorNsStr, serverEarliestNsStr, serverLatestNsStr, targetNsStr)` evaluates `After`/`Before` locally against the end-to-end envelope so users can compare server-side (`/api/v1/assure/{after|before}?ts=...`) vs. client-side causality decisions side by side.
6. **Continuity Monitoring**: Compares `Date.now() - performance.now()` on every animation frame; if a wall-clock jump exceeding `750 ms` is detected (e.g., laptop sleep/wake or OS clock step), the client triggers an immediate resync burst. Periodic background resyncs run every `60 s` while the tab is visible.

---

## 3. Visual Design System

The frontend (`web/index.html`, `web/assets/styles.css`) uses a warm, multi-layered luminous design: a subtle cosmic horizon backdrop paired with floating white and glass cards, soft chromatic halos, and crisp typography.

### Surfaces & Elevation
- **Cosmic Horizon Backdrop**: Soft layered ambient gradients sit behind the page canvas, shifting gently between light and dark themes without competing with the clock readout.
- **Floating White & Glass Cards**: Primary stage and section cards float above the backdrop with translucent glass finishes, subtle `1px` borders, and soft chromatic halos that reflect the current sync state.
- **Brand Emblem**: The top-bar SVG mark layers 3 overlapping translucent planes that blend along their intersections, echoing the luminous depth of the interface.

### 5-Stop Spectrum Accents
Operational state (`data-state`) drives a 5-stop chromatic spectrum across halos, status indicators, and live assurance visuals:

| State (`data-state`) | 5-Stop Spectrum Role |
| :--- | :--- |
| `SYNCED` | Cool luminous spectrum (deep blue through cyan and teal to emerald) |
| `HOLDOVER` | Warm caution spectrum (deep amber through gold to soft incandescent yellow) |
| `DESYNC` / `UNANCHORED` | Alert spectrum (crimson through coral and rose to warm magenta) |

### Typography & Motion
- **Typefaces**: `IBM Plex Sans` for UI copy and display numerals; `IBM Plex Mono` for nanosecond timestamps, SHA-256 digests, and `curl` snippets.
- **Steady Digits**: `font-variant-numeric: tabular-nums` is applied to the main clock, milliseconds, world clock tiles, offsets, and interval readouts so digits never jitter horizontally.
- **Clean Contours**: Rounded stage and section cards with pill-shaped controls and `1px` borders keep hierarchy clear without heavy nested chrome.
- **Accessibility**: Uses explicit property transitions (avoiding `transition: all`) and honors `@media (prefers-reduced-motion: reduce)`.
