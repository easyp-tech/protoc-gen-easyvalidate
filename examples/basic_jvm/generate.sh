#!/usr/bin/env sh
set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/../.." && pwd)
PLUGIN_BIN="$REPO_ROOT/.tmp/bin/protoc-gen-easyvalidate"

# Ensure the plugin binary is built from the current tree.
mkdir -p "$REPO_ROOT/.tmp/bin"
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$PLUGIN_BIN" ./cmd/protoc-gen-easyvalidate)

PROTOS="orders/v1/orders.proto legacy/v1/legacy.proto"
OPTION_PROTOS="val/v1/val.proto buf/validate/validate.proto validate/validate.proto"

# 1. Generate package-mode (Java + Kotlin, runtime=package, compat_pgv=true, emit_empty=true)
rm -rf "$SCRIPT_DIR/package-mode/src/generated"
mkdir -p "$SCRIPT_DIR/package-mode/src/generated/java" "$SCRIPT_DIR/package-mode/src/generated/kotlin"
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --java_out="$SCRIPT_DIR/package-mode/src/generated/java" \
  $OPTION_PROTOS
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --java_out="$SCRIPT_DIR/package-mode/src/generated/java" \
  --kotlin_out="$SCRIPT_DIR/package-mode/src/generated/kotlin" \
  --easyvalidate_out="lang=java,runtime=package,compat_pgv=true,emit_empty=true:$SCRIPT_DIR/package-mode/src/generated/java" \
  $PROTOS
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --easyvalidate_out="lang=kotlin,runtime=package,compat_pgv=true,emit_empty=true:$SCRIPT_DIR/package-mode/src/generated/kotlin" \
  $PROTOS

# 2. Generate inline-mode (Java + Kotlin, runtime=inline, compat_pgv=true, emit_empty=true)
# Note: Kotlin inline bundle embeds both the Java core runtime and Kotlin DSL files;
# Java inline bundle embeds the Java core runtime. We place Java sources in java/ and Kotlin sources in kotlin/.
rm -rf "$SCRIPT_DIR/inline-mode/src/generated"
mkdir -p "$SCRIPT_DIR/inline-mode/src/generated/java" "$SCRIPT_DIR/inline-mode/src/generated/kotlin"
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --java_out="$SCRIPT_DIR/inline-mode/src/generated/java" \
  $OPTION_PROTOS
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --java_out="$SCRIPT_DIR/inline-mode/src/generated/java" \
  --kotlin_out="$SCRIPT_DIR/inline-mode/src/generated/kotlin" \
  --easyvalidate_out="lang=java,runtime=inline,compat_pgv=true,emit_empty=true:$SCRIPT_DIR/inline-mode/src/generated/java" \
  $PROTOS
TMP_KT_INLINE=$(mktemp -d)
trap 'rm -rf "$TMP_KT_INLINE"' EXIT
protoc \
  -I "$SCRIPT_DIR/proto" \
  -I "$REPO_ROOT/proto" \
  --plugin="protoc-gen-easyvalidate=$PLUGIN_BIN" \
  --easyvalidate_out="lang=kotlin,runtime=inline,compat_pgv=true,emit_empty=true:$TMP_KT_INLINE" \
  $PROTOS
# Copy generated .kt files (validators + Kotlin inline DSL) into kotlin/ source dir.
(cd "$TMP_KT_INLINE" && find . -name '*.kt' -exec sh -c 'mkdir -p "$1/$(dirname "$2")" && cp "$2" "$1/$2"' _ "$SCRIPT_DIR/inline-mode/src/generated/kotlin" {} \;)
