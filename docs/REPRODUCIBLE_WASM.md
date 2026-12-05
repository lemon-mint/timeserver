# Reproducible Stripped Go WebAssembly Pipeline

`timeserver` compiles its client-side Marzullo intersection and `GSTimeAssure` evaluator from Go (`cmd/wasm`) to WebAssembly (`web/dist/gstime.wasm`) using a **bit-for-bit reproducible, symbol-stripped Go 1.27.4 build**. Every browser client fetches both `/gstime.wasm` and `/wasm.sha256` and independently verifies the binary's SHA-256 digest before instantiating it.

---

## 1. Exact Build Specification

To guarantee identical output bytes across machines, operating systems, working directories, and build timestamps, the WASM build locks all environment variables and compiler/linker flags:

| Parameter | Value | Purpose |
| :--- | :--- | :--- |
| Go Toolchain | `go1.27.4` | Pinned compiler, standard library, and `wasm_exec.js` runtime |
| `GOOS` | `js` | JavaScript/WebAssembly target OS |
| `GOARCH` | `wasm` | WebAssembly 32-bit target architecture |
| `CGO_ENABLED` | `0` | Disables C toolchain variance |
| `TZ` | `UTC` | Eliminates local timezone metadata differences |
| `LC_ALL` | `C` | Eliminates locale-dependent sorting or formatting |
| `-trimpath` | enabled | Strips absolute filesystem paths from compiled binary and panic traces |
| `-buildvcs=false` | enabled | Prevents local git dirty/commit metadata from altering binary bytes |
| `-ldflags` | `"-s -w -buildid="` | Strips symbol table (`-s`), DWARF debug info (`-w`), and clears Go's internal build ID (`-buildid=`) |

### Canonical Build Command

```bash
GOOS=js GOARCH=wasm CGO_ENABLED=0 TZ=UTC LC_ALL=C \
  go build \
    -trimpath \
    -buildvcs=false \
    -ldflags="-s -w -buildid=" \
    -o web/dist/gstime.wasm \
    ./cmd/wasm
```

### Generating `wasm.sha256` and Pairing `wasm_exec.js`

The accompanying `wasm_exec.js` runtime **must** come from the exact same Go 1.27.4 toolchain used to build `gstime.wasm`:

```bash
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/dist/wasm_exec.js
printf '%s  gstime.wasm\n' "$(sha256sum web/dist/gstime.wasm | awk '{print tolower($1)}')" > web/dist/wasm.sha256
```

You can also run `make wasm` (or `make web` to assemble the full `web/dist/` bundle).

---

## 2. Automated Determinism Verification (`scripts/verify-reproducible-wasm.sh`)

The repository includes `scripts/verify-reproducible-wasm.sh` (also executed in CI) to prove bit-for-bit reproducibility:

1. **Isolated Build A**: Compiles `./cmd/wasm` with the canonical environment and flags into a temporary directory `A` and records `SHA256(A)`.
2. **Isolated Build B**: Compiles `./cmd/wasm` a second time from a distinct temporary output path `B` (verifying that `-trimpath` and `-buildid=` eliminate path and build-ID variance) and records `SHA256(B)`.
3. **Byte-for-Byte Equivalence**: Asserts `SHA256(A) == SHA256(B)` (and `cmp -s`).
4. **Embedded Manifest Check**: Verifies that the resulting digest matches the committed/generated `wasm.sha256` served by the HTTP server.

Run locally:

```bash
./scripts/verify-reproducible-wasm.sh
```

---

## 3. Client-Side Browser Verification

When `web/assets/app.js` boots in the browser:

1. It fetches `/gstime.wasm` and `/wasm.sha256` concurrently (`cache: 'no-cache'`).
2. It reads `/gstime.wasm` into an `ArrayBuffer` and hashes it in-browser via `crypto.subtle.digest('SHA-256', buf)`.
3. The computed 64-character lowercase hex digest is compared against `/wasm.sha256` **before** calling `WebAssembly.instantiate(buf, go.importObject)`:
   - **Match**: Instantiates the WASM module, awaits `gstime-wasm-ready`, queries `gstimeWasm.info()`, displays `Go <version> WASM · <12-char-sha> (verified)` in the Assurance Metric Strip, and displays the full 64-hex digest with `[MATCHES /wasm.sha256]` in the Developer API section.
   - **Mismatch**: Refuses to instantiate or execute the WASM binary, flags `[MISMATCH vs /wasm.sha256 — execution refused]`, and falls back to the pure-JS Marzullo implementation.
   - **Unavailable**: If WebAssembly or `wasm_exec.js` cannot load, the UI cleanly falls back to its pure-JavaScript Marzullo implementation and displays `JS Marzullo Fallback`.
