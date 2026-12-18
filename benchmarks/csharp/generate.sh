#!/usr/bin/env sh
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../.." && pwd)
PLUGIN_BIN="$REPO_ROOT/.tmp/bin/protoc-gen-easyvalidate"

mkdir -p "$REPO_ROOT/.tmp/bin"
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$PLUGIN_BIN" ./cmd/protoc-gen-easyvalidate)

rm -rf "$SCRIPT_DIR/Generated"
mkdir -p "$SCRIPT_DIR/Generated"

# Generate option descriptor binding for buf.validate (referenced by BenchReflection.Descriptor).
protoc \
  -I "$REPO_ROOT/proto" \
  --csharp_out="$SCRIPT_DIR/Generated" \
  --csharp_opt=base_namespace= \
  buf/validate/validate.proto

# Generate protobuf bindings + easyvalidate partial-class validators for bench.proto.
protoc \
  -I "$REPO_ROOT/benchmarks/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --csharp_out="$SCRIPT_DIR/Generated" \
  --csharp_opt=base_namespace= \
  --easyvalidate_out="lang=csharp,runtime=package:$SCRIPT_DIR/Generated" \
  bench/v1/bench.proto
