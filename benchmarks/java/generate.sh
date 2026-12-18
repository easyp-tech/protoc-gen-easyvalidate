#!/usr/bin/env sh
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../.." && pwd)
PLUGIN_BIN="$REPO_ROOT/.tmp/bin/protoc-gen-easyvalidate"

mkdir -p "$REPO_ROOT/.tmp/bin"
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$PLUGIN_BIN" ./cmd/protoc-gen-easyvalidate)

rm -rf "$SCRIPT_DIR/src/generated"
mkdir -p "$SCRIPT_DIR/src/generated/java"

protoc \
  -I "$REPO_ROOT/benchmarks/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --java_out="$SCRIPT_DIR/src/generated/java" \
  --easyvalidate_out="lang=java,runtime=package:$SCRIPT_DIR/src/generated/java" \
  bench/v1/bench.proto
