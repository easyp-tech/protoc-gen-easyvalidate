#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
PLUGIN_BIN="${REPO_ROOT}/.tmp/ts-tools/protoc-gen-easyvalidate"
PROTOC_GEN_ES="${SCRIPT_DIR}/node_modules/.bin/protoc-gen-es"

if [[ ! -x "${PROTOC_GEN_ES}" ]]; then
  PROTOC_GEN_ES="${REPO_ROOT}/.tmp/ts-tools/node_modules/.bin/protoc-gen-es"
fi

mkdir -p "$(dirname "${PLUGIN_BIN}")"
(cd "${REPO_ROOT}" && go build -o "${PLUGIN_BIN}" ./cmd/protoc-gen-easyvalidate)

rm -rf "${SCRIPT_DIR}/gen"
mkdir -p "${SCRIPT_DIR}/gen"

protoc \
  -I "${REPO_ROOT}/benchmarks/proto" \
  -I "${REPO_ROOT}/proto" \
  "--plugin=protoc-gen-es=${PROTOC_GEN_ES}" \
  --es_out="${SCRIPT_DIR}/gen" \
  --es_opt=target=ts,import_extension=.js \
  bench/v1/bench.proto \
  buf/validate/validate.proto

protoc \
  -I "${REPO_ROOT}/benchmarks/proto" \
  -I "${REPO_ROOT}/proto" \
  "--plugin=protoc-gen-easyvalidate=${PLUGIN_BIN}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen" \
  --easyvalidate_opt=lang=typescript,runtime=package,ts_import_ext=.js \
  bench/v1/bench.proto
