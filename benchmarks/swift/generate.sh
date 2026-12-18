#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
PLUGIN_BIN="$REPO_ROOT/.tmp/bin/protoc-gen-easyvalidate"

mkdir -p "$REPO_ROOT/.tmp/bin"
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$PLUGIN_BIN" ./cmd/protoc-gen-easyvalidate)

PROTOC_GEN_SWIFT="$(command -v protoc-gen-swift || echo "$REPO_ROOT/.tmp/bin/protoc-gen-swift")"
if [[ ! -x "$PROTOC_GEN_SWIFT" ]]; then
  echo "error: protoc-gen-swift not found on PATH or at $REPO_ROOT/.tmp/bin/protoc-gen-swift" >&2
  exit 1
fi

GEN_DIR="$SCRIPT_DIR/Sources/BenchSwift/Gen"
rm -rf "$GEN_DIR"
mkdir -p "$GEN_DIR"

protoc \
  -I "$REPO_ROOT/benchmarks/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-swift=$PROTOC_GEN_SWIFT" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --swift_out="Visibility=Internal:$GEN_DIR" \
  --easyvalidate_out="lang=swift,runtime=package,swift_visibility=internal:$GEN_DIR" \
  bench/v1/bench.proto
