#!/usr/bin/env sh
set -eu

SCRIPT_DIR="$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)"
REPO_ROOT="$(CDPATH='' cd -- "$SCRIPT_DIR/../.." && pwd)"
PLUGIN_BIN="${PLUGIN_BIN:-$REPO_ROOT/.tmp/bin/protoc-gen-easyvalidate}"

if [ ! -x "$PLUGIN_BIN" ]; then
    mkdir -p "$(dirname "$PLUGIN_BIN")"
    (cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$PLUGIN_BIN" ./cmd/protoc-gen-easyvalidate)
fi

rm -rf "$SCRIPT_DIR/gen_pkg" "$SCRIPT_DIR/gen_inline" "$SCRIPT_DIR/gen_no_empty"
mkdir -p "$SCRIPT_DIR/gen_pkg" "$SCRIPT_DIR/gen_inline" "$SCRIPT_DIR/gen_no_empty"

PROTO_ARGS="-I $SCRIPT_DIR/proto -I $REPO_ROOT/proto"
ALL_PROTOS="orders/v1/orders.proto val/v1/val.proto buf/validate/validate.proto validate/validate.proto"

# 1. runtime=package (imports published easyp_validate_runtime package)
protoc $PROTO_ARGS \
    --python_out="$SCRIPT_DIR/gen_pkg" \
    $ALL_PROTOS
protoc $PROTO_ARGS \
    --pyi_out="$SCRIPT_DIR/gen_pkg" \
    orders/v1/orders.proto
protoc $PROTO_ARGS \
    --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
    --easyvalidate_out="lang=python,runtime=package,compat_pgv=true,emit_empty=true:$SCRIPT_DIR/gen_pkg" \
    orders/v1/orders.proto

# 2. runtime=inline (emits self-contained _easyvalidate_runtime package)
protoc $PROTO_ARGS \
    --python_out="$SCRIPT_DIR/gen_inline" \
    $ALL_PROTOS
protoc $PROTO_ARGS \
    --pyi_out="$SCRIPT_DIR/gen_inline" \
    orders/v1/orders.proto
protoc $PROTO_ARGS \
    --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
    --easyvalidate_out="lang=python,runtime=inline,compat_pgv=true,emit_empty=true:$SCRIPT_DIR/gen_inline" \
    orders/v1/orders.proto

# 3. emit_empty=false (omits PingRequest validator)
protoc $PROTO_ARGS \
    --python_out="$SCRIPT_DIR/gen_no_empty" \
    $ALL_PROTOS
protoc $PROTO_ARGS \
    --pyi_out="$SCRIPT_DIR/gen_no_empty" \
    orders/v1/orders.proto
protoc $PROTO_ARGS \
    --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
    --easyvalidate_out="lang=python,runtime=package,compat_pgv=true,emit_empty=false:$SCRIPT_DIR/gen_no_empty" \
    orders/v1/orders.proto
