#!/bin/sh
# Builds the WebAssembly module for the demo page and copies Go's JS loader next to it.
# Then serve this folder, e.g.: python3 -m http.server -d web 8080
set -e
cd "$(dirname "$0")/.."
GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o web/kindlegen.wasm ./cmd/kindlegen-wasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/
ls -l web/kindlegen.wasm
