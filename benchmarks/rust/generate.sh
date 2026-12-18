#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
PLUGIN_BIN="${REPO_ROOT}/.tmp/bin/protoc-gen-easyvalidate"

mkdir -p "${REPO_ROOT}/.tmp/bin"
(cd "${REPO_ROOT}" && go build -o "${PLUGIN_BIN}" ./cmd/protoc-gen-easyvalidate)

rm -rf "${SCRIPT_DIR}/gen"
mkdir -p "${SCRIPT_DIR}/gen"

protoc \
  -I "${REPO_ROOT}/benchmarks/proto" \
  -I "${REPO_ROOT}/proto" \
  --plugin="protoc-gen-easyvalidate=${PLUGIN_BIN}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen" \
  --easyvalidate_opt="lang=rust,runtime=package" \
  bench/v1/bench.proto
