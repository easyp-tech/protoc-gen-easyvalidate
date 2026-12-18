#!/usr/bin/env sh
set -eu

SCRIPT_DIR="$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)"
REPO_ROOT="$(CDPATH='' cd -- "$SCRIPT_DIR/../.." && pwd)"
PLUGIN_BIN="${PLUGIN_BIN:-$REPO_ROOT/.tmp/bin/protoc-gen-easyvalidate}"

if [ ! -x "$PLUGIN_BIN" ]; then
    mkdir -p "$(dirname "$PLUGIN_BIN")"
    (cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$PLUGIN_BIN" ./cmd/protoc-gen-easyvalidate)
fi

rm -rf "$SCRIPT_DIR/gen"
mkdir -p "$SCRIPT_DIR/gen"

PROTO_ARGS="-I $REPO_ROOT/benchmarks/proto -I $REPO_ROOT/proto"
protoc $PROTO_ARGS \
    --python_out="$SCRIPT_DIR/gen" \
    bench/v1/bench.proto buf/validate/validate.proto
protoc $PROTO_ARGS \
    --pyi_out="$SCRIPT_DIR/gen" \
    bench/v1/bench.proto
protoc $PROTO_ARGS \
    --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
    --easyvalidate_out="lang=python,runtime=package:$SCRIPT_DIR/gen" \
    bench/v1/bench.proto
