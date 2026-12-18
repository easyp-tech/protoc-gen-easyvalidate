#!/usr/bin/env sh
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../.." && pwd)
PLUGIN_BIN="$REPO_ROOT/.tmp/bin/protoc-gen-easyvalidate"

# Build the plugin binary from the current working tree.
mkdir -p "$REPO_ROOT/.tmp/bin"
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$PLUGIN_BIN" ./cmd/protoc-gen-easyvalidate)

PROTOS="orders/v1/orders.proto legacy/v1/legacy.proto"
OPTION_PROTOS="val/v1/val.proto buf/validate/validate.proto validate/validate.proto"

# 1. Generate shared option descriptor bindings once.
rm -rf "$SCRIPT_DIR/OptionProtos/Generated"
mkdir -p "$SCRIPT_DIR/OptionProtos/Generated"
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --csharp_out="$SCRIPT_DIR/OptionProtos/Generated" \
  --csharp_opt=base_namespace= \
  $OPTION_PROTOS

# 2. Generate PackageMode (runtime=package, compat_pgv=true, emit_empty=true).
rm -rf "$SCRIPT_DIR/PackageMode/Generated"
mkdir -p "$SCRIPT_DIR/PackageMode/Generated"
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --csharp_out="$SCRIPT_DIR/PackageMode/Generated" \
  --csharp_opt=base_namespace= \
  --easyvalidate_out="lang=csharp,runtime=package,compat_pgv=true,emit_empty=true:$SCRIPT_DIR/PackageMode/Generated" \
  $PROTOS

# 3. Generate InlineMode (runtime=inline, compat_pgv=true, emit_empty=true; zero EasyP.Validate.Runtime ref).
rm -rf "$SCRIPT_DIR/InlineMode/Generated"
mkdir -p "$SCRIPT_DIR/InlineMode/Generated"
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --csharp_out="$SCRIPT_DIR/InlineMode/Generated" \
  --csharp_opt=base_namespace= \
  --easyvalidate_out="lang=csharp,runtime=inline,compat_pgv=true,emit_empty=true:$SCRIPT_DIR/InlineMode/Generated" \
  $PROTOS
