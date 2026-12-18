#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
PLUGIN_BIN="${REPO_ROOT}/.tmp/bin/protoc-gen-easyvalidate"

# Build latest protoc-gen-easyvalidate plugin binary.
(cd "${REPO_ROOT}" && go build -o "${PLUGIN_BIN}" ./cmd/protoc-gen-easyvalidate)

PROTO_INC=(
  "-I" "${SCRIPT_DIR}/proto"
  "-I" "${REPO_ROOT}/proto"
)

# 1. runtime=package (public visibility, emit_empty=true, compat_pgv=true)
PKG_OUT="${SCRIPT_DIR}/Sources/OrdersPackage"
rm -rf "${PKG_OUT}"
mkdir -p "${PKG_OUT}"
protoc "${PROTO_INC[@]}" \
  --swift_out="${PKG_OUT}" \
  --swift_opt=Visibility=Public \
  --plugin="protoc-gen-easyvalidate=${PLUGIN_BIN}" \
  --easyvalidate_out="${PKG_OUT}" \
  --easyvalidate_opt=lang=swift,runtime=package,compat_pgv=true,swift_visibility=public,emit_empty=true \
  orders/v1/orders.proto

# 2. runtime=inline (self-contained EasyValidateRuntime.swift, zero external runtime dependency)
INLINE_OUT="${SCRIPT_DIR}/Sources/OrdersInline"
rm -rf "${INLINE_OUT}"
mkdir -p "${INLINE_OUT}"
protoc "${PROTO_INC[@]}" \
  --swift_out="${INLINE_OUT}" \
  --swift_opt=Visibility=Public \
  --plugin="protoc-gen-easyvalidate=${PLUGIN_BIN}" \
  --easyvalidate_out="${INLINE_OUT}" \
  --easyvalidate_opt=lang=swift,runtime=inline,compat_pgv=true,swift_visibility=public,emit_empty=true \
  orders/v1/orders.proto

# 3. swift_prefix + swift_visibility=internal + emit_empty=false
INT_OUT="${SCRIPT_DIR}/Sources/CustomPrefixInternal"
rm -rf "${INT_OUT}"
mkdir -p "${INT_OUT}"
protoc "${PROTO_INC[@]}" \
  --swift_out="${INT_OUT}" \
  --swift_opt=Visibility=Internal \
  --plugin="protoc-gen-easyvalidate=${PLUGIN_BIN}" \
  --easyvalidate_out="${INT_OUT}" \
  --easyvalidate_opt=lang=swift,runtime=package,swift_visibility=internal,emit_empty=false \
  custom_prefix/v1/item.proto

echo "Generated Swift examples into OrdersPackage, OrdersInline, and CustomPrefixInternal."
