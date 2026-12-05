#!/usr/bin/env sh
set -eu

TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "$TMP_ROOT"' EXIT INT TERM

TMP1="$TMP_ROOT/out1"
TMP2="$TMP_ROOT/out2"
CACHE1="$TMP_ROOT/gocache1"
CACHE2="$TMP_ROOT/gocache2"

mkdir -p "$TMP1" "$TMP2" "$CACHE1" "$CACHE2"

echo "==> Build 1 (clean GOCACHE)"
GOCACHE="$CACHE1" OUT_DIR="$TMP1" ./scripts/build-wasm.sh

echo "==> Build 2 (clean GOCACHE)"
GOCACHE="$CACHE2" OUT_DIR="$TMP2" ./scripts/build-wasm.sh

HASH1="$(awk '{print $1}' "$TMP1/wasm.sha256")"
HASH2="$(awk '{print $1}' "$TMP2/wasm.sha256")"
SIZE_BYTES="$(wc -c < "$TMP1/gstime.wasm" | tr -d ' ')"

echo "==> Checking SHA-256 and byte-for-byte identity"
if [ "$HASH1" != "$HASH2" ]; then
	echo "FAIL: SHA-256 mismatch!" >&2
	echo "  Build 1: $HASH1" >&2
	echo "  Build 2: $HASH2" >&2
	exit 1
fi

if ! cmp -s "$TMP1/gstime.wasm" "$TMP2/gstime.wasm"; then
	echo "FAIL: gstime.wasm binaries differ byte-for-byte!" >&2
	exit 1
fi

echo "==> Checking for local absolute path leaks"
check_leak() {
	PATTERN="$1"
	if [ -z "$PATTERN" ] || [ "$PATTERN" = "/" ]; then
		return 0
	fi
	if command -v strings >/dev/null 2>&1; then
		if strings "$TMP1/gstime.wasm" | grep -F -q -- "$PATTERN"; then
			echo "FAIL: leaked path pattern found in gstime.wasm: $PATTERN" >&2
			exit 1
		fi
	else
		if grep -a -F -q -- "$PATTERN" "$TMP1/gstime.wasm"; then
			echo "FAIL: leaked path pattern found in gstime.wasm: $PATTERN" >&2
			exit 1
		fi
	fi
}

check_leak "${HOME:-}"
check_leak "${PWD:-}"
check_leak "/Users/"


if [ -f "web/dist/wasm.sha256" ]; then
	echo "==> Verifying web/dist/wasm.sha256 matches reproducible build"
	DIST_HASH="$(awk '{print $1}' "web/dist/wasm.sha256")"
	if [ "$DIST_HASH" != "$HASH1" ]; then
		echo "FAIL: web/dist/wasm.sha256 ($DIST_HASH) does not match reproducible build ($HASH1)!" >&2
		exit 1
	fi
fi
echo "PASS: Reproducible stripped WASM build verified!"
echo "  File:   gstime.wasm"
echo "  Size:   ${SIZE_BYTES} bytes"
echo "  SHA256: ${HASH1}"
