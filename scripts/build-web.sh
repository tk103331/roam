#!/bin/sh
# Builds the landing page into DIR (web by default) and the WASM client
# into DIR/app. Serve it with `roam serve --web DIR`.
set -eu
cd "$(dirname "$0")/.."
out=${1:-web}
mkdir -p "$out/app"
GOOS=js GOARCH=wasm go build -o "$out/app/app.wasm" ./cmd/roam-app
install -m 0644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/app/wasm_exec.js"
cp internal/app/roam-mark.svg "$out/roam-mark.svg"
cp internal/app/roam-mark.svg "$out/app/roam-mark.svg"
out_abs=$(cd "$out" && pwd -P)
source_abs=$(cd web && pwd -P)
if [ "$out_abs" != "$source_abs" ]; then
  cp web/index.html "$out/index.html"
  cp web/ridge.webp "$out/ridge.webp"
  cp web/app/index.html "$out/app/index.html"
fi
for file in \
  "$out/index.html" \
  "$out/roam-mark.svg" \
  "$out/app/index.html" \
  "$out/app/wasm_exec.js" \
  "$out/app/roam-mark.svg" \
  "$out/app/app.wasm"
do
  gzip -9 -n -c "$file" > "$file.gz"
done
echo "built $out"
