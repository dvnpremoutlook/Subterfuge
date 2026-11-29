#!/usr/bin/env sh
# Builds the engine to WebAssembly for the replay viewer (cmd/tidewasm) and
# copies Go's JavaScript glue next to it. Needs Go; run from ui/.
set -e
cd "$(dirname "$0")/.."
GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o static/tidebound.wasm ../cmd/tidewasm
root="$(go env GOROOT)"
if [ -f "$root/lib/wasm/wasm_exec.js" ]; then cp "$root/lib/wasm/wasm_exec.js" static/; else cp "$root/misc/wasm/wasm_exec.js" static/; fi
echo "built static/tidebound.wasm ($(du -h static/tidebound.wasm | cut -f1))"
