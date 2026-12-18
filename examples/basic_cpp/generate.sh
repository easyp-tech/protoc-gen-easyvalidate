#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
PLUGIN_BIN="${REPO_ROOT}/.tmp/bin/protoc-gen-easyvalidate"

mkdir -p "${REPO_ROOT}/.tmp/bin"
(cd "${REPO_ROOT}" && go build -o "${PLUGIN_BIN}" ./cmd/protoc-gen-easyvalidate)

rm -rf "${SCRIPT_DIR}/gen_pkg" "${SCRIPT_DIR}/gen_no_empty" "${SCRIPT_DIR}/gen_inline" "${SCRIPT_DIR}/gen_hpp"
mkdir -p "${SCRIPT_DIR}/gen_pkg" "${SCRIPT_DIR}/gen_no_empty" "${SCRIPT_DIR}/gen_inline" "${SCRIPT_DIR}/gen_hpp"

PROTO_ARGS=(
  -I "${SCRIPT_DIR}/proto"
  -I "${REPO_ROOT}/proto"
  --plugin="protoc-gen-easyvalidate=${PLUGIN_BIN}"
)

# 1. Package runtime mode (default emit_empty=true, .h header).
protoc "${PROTO_ARGS[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_pkg" \
  --easyvalidate_opt="lang=cpp,runtime=package,compat_pgv=true" \
  orders/v1/orders.proto

# 2. Package runtime mode with emit_empty=false (omits AuditMarker validators).
protoc "${PROTO_ARGS[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_no_empty" \
  --easyvalidate_opt="lang=cpp,runtime=package,compat_pgv=true,emit_empty=false" \
  orders/v1/orders.proto

# 3. Inline runtime mode (zero external easyvalidate or RE2 dependency).
protoc "${PROTO_ARGS[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_inline" \
  --easyvalidate_opt="lang=cpp,runtime=inline,compat_pgv=true" \
  orders/v1/orders.proto

# 4. Package runtime mode with custom .hpp header extension.
protoc "${PROTO_ARGS[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_hpp" \
  --easyvalidate_opt="lang=cpp,runtime=package,compat_pgv=true,cpp_header_ext=.hpp" \
  orders/v1/orders.proto
