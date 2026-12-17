#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
export CGO_ENABLED=0
mkdir -p dist
for os in darwin linux; do
  for arch in arm64 amd64; do
    target="taskdeck_${os}_${arch}"
    echo "Building $target"
    GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false -ldflags="-s -w" -o "dist/$target/taskdeck" .
    tar -czf "dist/$target.tar.gz" -C "dist/$target" taskdeck
  done
done
cd dist
shasum -a 256 taskdeck_darwin_arm64.tar.gz taskdeck_darwin_amd64.tar.gz taskdeck_linux_arm64.tar.gz taskdeck_linux_amd64.tar.gz > SHA256SUMS
