# Architecture & Visual Identity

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
        Browser Client (Go 1.27.4 WASM + UI)
```

### Track A — Low-Overhead Nanosecond Pair (`/tt`)
- Captures server receive (`t1`) and transmit (`t2`) timestamps in nanoseconds and writes `t1$t2` using a stack-allocated `[48]byte` buffer with zero heap allocations.
- Used by clients performing multi-sample RTT bursts (8 samples per round) to measure network asymmetry and isolate outliers.

### Track B — GSTime & GSTimeAssure (`/api/v1/gstime`, `/api/v1/assure/*`)
- **Fault-Domain Consensus**: Aggregates independent unsmeared NTS-KE and NTPv4 sources respecting fault budget `F` and eligible domain counts.
- **Certified Interval**: Computes `[intervalEarliestNs, estimateNs, intervalLatestNs]` under `gstime` along with a monotonic `Past Watermark` (`gstime.pastWatermarkNs`, also exposed at `/api/v1/assure/watermark`).
- **Provenance Metadata**: Publishes `gstime.leapHistoryId` (`GSTL1`), canonical RFC 8785 `gstime.configId`, `gstime.assuranceEpochId`, `gstime.assuranceGeneration`, and `gstime.mappingGeneration`.
- **Tri-State Causality Predicates**:
  - `After(target)`: `CertainYes` iff `Earliest > target`, `CertainNo` iff `Latest <= target`, otherwise `Unknown`.
  - `Before(target)`: `CertainYes` iff `Latest < target`, `CertainNo` iff `Earliest >= target`, otherwise `Unknown`.
- **Operational States**: Transitions deterministically between `SYNCED`, `HOLDOVER`, `DESYNC`, and `UNANCHORED` based on upstream quorum health and local oscillator drift bounds.

---

## 2. Go WASM Client & End-to-End Assurance Composition

The browser client (`web/assets/app.js`) loads the stripped Go 1.27.4 WebAssembly module (`gstime.wasm`) via `wasm_exec.js` and verifies its SHA-256 digest against `/wasm.sha256` before calling `WebAssembly.instantiate`.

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

The frontend (`web/index.html`, `web/assets/styles.css`) implements the **Energy on Radical Simplicity** aesthetic:

### Grayscale Surface Framework
| Token | Light Mode | Dark Mode | Role |
| :--- | :--- | :--- | :--- |
| `--bg-page` | `#FFFFFF` | `#0B0E14` | Primary canvas |
| `--bg-surface` | `#F8F9FA` | `#131822` | Stage & section surfaces |
| `--bg-subtle` | `#F1F3F4` | `#1B2230` | Segmented tracks & hover surfaces |
| `--ink-primary` | `#1F1F1F` | `#F1F3F4` | Primary typography & numerals |
| `--ink-secondary` | `#5F6368` | `#9AA0A6` | Supporting labels & metadata |

### Hue-Shifted Luminous Chromatics ("1 + 1 = 3")
Instead of flat linear tints, overlapping translucent planes curve into neighboring hues—visible in both the top-bar geometric SVG emblem (Google Blue `#1A73E8` + Electric Cyan `#00C2FF` intersecting to spark Periwinkle/Violet `#6C8CFF` -> `#7C5CFF`) and the ambient clock stage energy aura:

| State (`data-state`) | Luminous Spectrum |
| :--- | :--- |
| `SYNCED` | `#1A73E8` -> `#00C2FF` -> `#18B87A` (blue-cyan-emerald) |
| `HOLDOVER` | `#EA8600` -> `#FBBC04` -> `#FFE066` (amber to incandescent yellow) |
| `DESYNC` / `UNANCHORED` | `#D93025` -> `#EA4335` -> `#FF5C8D` (coral-red to warm pink) |

### Typography & Motion Craft
- **Families**: `Google Sans Flex` for all UI and display numerals; `Roboto Mono` strictly for nanosecond timestamps, SHA-256 digests, and `curl` snippets.
- **Zero Digit Jitter**: `font-variant-numeric: tabular-nums` is applied across the main clock, milliseconds, world clock tiles, offsets, and interval readouts.
- **Unified Contours**: `28px` clock stage radius, `24px` section surfaces, `999px` interactive pill controls, and `1px` hairline borders—avoiding nested card-in-card layouts.
- **Accessibility**: Explicit property transitions only (no `transition: all`) and full `@media (prefers-reduced-motion: reduce)` support.
