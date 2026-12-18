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

rm -rf "${SCRIPT_DIR}/gen_pkg" "${SCRIPT_DIR}/gen_inline" "${SCRIPT_DIR}/gen_no_empty"
mkdir -p "${SCRIPT_DIR}/gen_pkg" "${SCRIPT_DIR}/gen_inline" "${SCRIPT_DIR}/gen_no_empty"

COMMON_PROTOC=(
  protoc
  -I "${SCRIPT_DIR}/proto"
  -I "${REPO_ROOT}/proto"
  "--plugin=protoc-gen-es=${PROTOC_GEN_ES}"
  "--plugin=protoc-gen-easyvalidate=${PLUGIN_BIN}"
)

ES_PROTOS=(
  orders/v1/orders.proto
  buf/validate/validate.proto
  val/v1/val.proto
  validate/validate.proto
)

# 1. runtime=package (imports @easyp-tech/validate-runtime)
"${COMMON_PROTOC[@]}" \
  --es_out="${SCRIPT_DIR}/gen_pkg" \
  --es_opt=target=ts,import_extension=.js \
  "${ES_PROTOS[@]}"
"${COMMON_PROTOC[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_pkg" \
  --easyvalidate_opt=lang=typescript,runtime=package,compat_pgv=true,ts_import_ext=.js \
  orders/v1/orders.proto

# 2. runtime=inline (emits self-contained _easyvalidate_runtime.ts)
"${COMMON_PROTOC[@]}" \
  --es_out="${SCRIPT_DIR}/gen_inline" \
  --es_opt=target=ts,import_extension=.js \
  "${ES_PROTOS[@]}"
"${COMMON_PROTOC[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_inline" \
  --easyvalidate_opt=lang=typescript,runtime=inline,compat_pgv=true,ts_import_ext=.js \
  orders/v1/orders.proto

# 3. emit_empty=false (omits validators for rule-free messages like AuditMarker)
"${COMMON_PROTOC[@]}" \
  --es_out="${SCRIPT_DIR}/gen_no_empty" \
  --es_opt=target=ts,import_extension=.js \
  "${ES_PROTOS[@]}"
"${COMMON_PROTOC[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_no_empty" \
  --easyvalidate_opt=lang=typescript,runtime=package,compat_pgv=true,emit_empty=false,ts_import_ext=.js \
  orders/v1/orders.proto
