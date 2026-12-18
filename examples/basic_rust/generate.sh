#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
PLUGIN_BIN="${REPO_ROOT}/.tmp/bin/protoc-gen-easyvalidate"

mkdir -p "${REPO_ROOT}/.tmp/bin"
(cd "${REPO_ROOT}" && go build -o "${PLUGIN_BIN}" ./cmd/protoc-gen-easyvalidate)

rm -rf "${SCRIPT_DIR}/gen_pkg" "${SCRIPT_DIR}/gen_no_empty" "${SCRIPT_DIR}/inline_crate/gen_inline"
mkdir -p "${SCRIPT_DIR}/gen_pkg" "${SCRIPT_DIR}/gen_no_empty" "${SCRIPT_DIR}/inline_crate/gen_inline"

PROTO_ARGS=(
  -I "${SCRIPT_DIR}/proto"
  -I "${REPO_ROOT}/proto"
  --plugin="protoc-gen-easyvalidate=${PLUGIN_BIN}"
)

# 1. Package runtime mode (default emit_empty=true).
protoc "${PROTO_ARGS[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_pkg" \
  --easyvalidate_opt="lang=rust,runtime=package,compat_pgv=true" \
  orders/v1/orders.proto

# 2. Package runtime mode with emit_empty=false (omits AuditMarker impl).
protoc "${PROTO_ARGS[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/gen_no_empty" \
  --easyvalidate_opt="lang=rust,runtime=package,compat_pgv=true,emit_empty=false" \
  orders/v1/orders.proto

# 3. Inline runtime mode (zero external easyvalidate-runtime crate dependency).
protoc "${PROTO_ARGS[@]}" \
  --easyvalidate_out="${SCRIPT_DIR}/inline_crate/gen_inline" \
  --easyvalidate_opt="lang=rust,runtime=inline,compat_pgv=true" \
  orders/v1/orders.proto
