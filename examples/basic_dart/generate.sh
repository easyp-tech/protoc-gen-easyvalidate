#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
PUB_CACHE_DIR="${REPO_ROOT}/.tmp/dart-tools/pub-cache"
PLUGIN_BIN="${REPO_ROOT}/.tmp/dart-tools/protoc-gen-easyvalidate"
PROTOC_GEN_DART="${PUB_CACHE_DIR}/bin/protoc-gen-dart"

if [[ ! -x "${PROTOC_GEN_DART}" ]]; then
  if command -v protoc-gen-dart >/dev/null 2>&1; then
    PROTOC_GEN_DART="$(command -v protoc-gen-dart)"
  else
    mkdir -p "${PUB_CACHE_DIR}"
    PUB_CACHE="${PUB_CACHE_DIR}" dart pub global activate protoc_plugin
  fi
fi

mkdir -p "$(dirname "${PLUGIN_BIN}")"
(cd "${REPO_ROOT}" && go build -o "${PLUGIN_BIN}" ./cmd/protoc-gen-easyvalidate)

rm -rf "${SCRIPT_DIR}/lib/gen_pkg" "${SCRIPT_DIR}/lib/gen_inline" "${SCRIPT_DIR}/lib/gen_no_empty"
mkdir -p "${SCRIPT_DIR}/lib/gen_pkg" "${SCRIPT_DIR}/lib/gen_inline" "${SCRIPT_DIR}/lib/gen_no_empty"

COMMON_PROTOC=(
  protoc
  -I "${SCRIPT_DIR}/proto"
  -I "${REPO_ROOT}/proto"
  "--plugin=protoc-gen-dart=${PROTOC_GEN_DART}"
  "--plugin=protoc-gen-easyvalidate=${PLUGIN_BIN}"
)

# 1. runtime=package (imports package:easyvalidate_runtime/easyvalidate_runtime.dart)
"${COMMON_PROTOC[@]}" \
  --dart_out="${SCRIPT_DIR}/lib/gen_pkg" \
  --easyvalidate_out="${SCRIPT_DIR}/lib/gen_pkg" \
  --easyvalidate_opt=lang=dart,runtime=package,compat_pgv=true \
  orders/v1/orders.proto

# 2. runtime=inline (emits self-contained _easyvalidate_runtime.dart)
"${COMMON_PROTOC[@]}" \
  --dart_out="${SCRIPT_DIR}/lib/gen_inline" \
  --easyvalidate_out="${SCRIPT_DIR}/lib/gen_inline" \
  --easyvalidate_opt=lang=dart,runtime=inline,compat_pgv=true \
  orders/v1/orders.proto

# 3. emit_empty=false (omits validators for rule-free messages like AuditMarker)
"${COMMON_PROTOC[@]}" \
  --dart_out="${SCRIPT_DIR}/lib/gen_no_empty" \
  --easyvalidate_out="${SCRIPT_DIR}/lib/gen_no_empty" \
  --easyvalidate_opt=lang=dart,runtime=package,compat_pgv=true,emit_empty=false \
  orders/v1/orders.proto
