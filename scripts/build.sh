#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
exec goreleaser release --snapshot --clean
