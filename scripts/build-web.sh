#!/usr/bin/env sh
set -eu

OUT_DIR="${1:-${OUT_DIR:-web/dist}}"
mkdir -p "$OUT_DIR"

OUT_DIR="$OUT_DIR" ./scripts/build-wasm.sh

if [ -f "web/index.html" ]; then
	cp "web/index.html" "$OUT_DIR/index.html"
fi

if [ -d "web/assets" ]; then
	mkdir -p "$OUT_DIR/assets"
	cp -R web/assets/. "$OUT_DIR/assets/"
fi

echo "Web bundle assembled in $OUT_DIR"
