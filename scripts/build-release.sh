#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

OUT="$ROOT/artifacts/release"
GOOS=${GOOS:-linux}
GOARCH=${GOARCH:-amd64}

go test ./...
(cd web && npm run build)

rm -rf "$OUT"
mkdir -p "$OUT/bin" "$OUT/web" "$ROOT/.gq/bin"
cp -R web/dist "$OUT/web/dist"

for name in general-quarters gqbot gqcli; do
  package="./cmd/server"
  if [[ "$name" != "general-quarters" ]]; then
    package="./cmd/$name"
  fi
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
    go build -trimpath -ldflags='-s -w' -o "$OUT/bin/$name" "$package"
done

go build -trimpath -o "$ROOT/.gq/bin/gqcli" ./cmd/gqcli
printf 'release built: %s (%s/%s)\n' "$OUT" "$GOOS" "$GOARCH"
