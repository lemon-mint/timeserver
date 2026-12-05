#!/usr/bin/env sh
set -eu

# Deterministic, bit-for-bit reproducible stripped Go WASM build.
export TZ=UTC
export LC_ALL=C
export CGO_ENABLED=0
export GOOS=js
export GOARCH=wasm
export GOFLAGS=""

OUT_DIR="${1:-${OUT_DIR:-web/dist}}"
mkdir -p "$OUT_DIR"

go build \
	-trimpath \
	-buildvcs=false \
	-ldflags="-s -w -buildid=" \
	-o "$OUT_DIR/gstime.wasm" \
	./cmd/wasm

GOROOT_DIR="$(go env GOROOT)"
if [ -f "$GOROOT_DIR/lib/wasm/wasm_exec.js" ]; then
	cp "$GOROOT_DIR/lib/wasm/wasm_exec.js" "$OUT_DIR/wasm_exec.js"
elif [ -f "$GOROOT_DIR/misc/wasm/wasm_exec.js" ]; then
	cp "$GOROOT_DIR/misc/wasm/wasm_exec.js" "$OUT_DIR/wasm_exec.js"
else
	echo "error: wasm_exec.js not found under GOROOT=$GOROOT_DIR" >&2
	exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
	HASH="$(sha256sum "$OUT_DIR/gstime.wasm" | awk '{print tolower($1)}')"
elif command -v shasum >/dev/null 2>&1; then
	HASH="$(shasum -a 256 "$OUT_DIR/gstime.wasm" | awk '{print tolower($1)}')"
else
	echo "error: neither sha256sum nor shasum is installed" >&2
	exit 1
fi

printf '%s  gstime.wasm\n' "$HASH" > "$OUT_DIR/wasm.sha256"
echo "Built $OUT_DIR/gstime.wasm (sha256: $HASH)"
