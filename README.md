# protoc-gen-easyvalidate

[![CI](https://github.com/easyp-tech/protoc-gen-easyvalidate/actions/workflows/tests.yml/badge.svg)](https://github.com/easyp-tech/protoc-gen-easyvalidate/actions/workflows/tests.yml)
[![Release](https://img.shields.io/github/v/release/easyp-tech/protoc-gen-easyvalidate)](https://github.com/easyp-tech/protoc-gen-easyvalidate/releases/latest)
[![License](https://img.shields.io/github/license/easyp-tech/protoc-gen-easyvalidate?color=blue)](LICENSE)

Zero-allocation, ahead-of-time (AOT) Protobuf validation code generator for Go. Part of the [EasyP](https://github.com/easyp-tech/easyp) ecosystem.

`protoc-gen-easyvalidate` compiles validation rules from [`bufbuild/protovalidate`](https://github.com/bufbuild/protovalidate) (`v1.3.0`), legacy [`protoc-gen-validate`](https://github.com/bufbuild/protoc-gen-validate) (PGV), and a standalone vendor-neutral [`val.v1`](proto/val/v1/val.proto) schema into plain Go `Validate()` methods — with zero runtime CEL evaluation, zero reflection, and zero `buf.build` or `cel-go` dependencies in your service binary.

> **Status: v0.1.0.** Passes **2,885 / 2,886 (99.97%)** of the official `bufbuild/protovalidate v1.3.0` conformance suite (`--strict_error`). The Go library API (`valir` / `validateruntime`) may evolve before v1.

## Comparison

| Capability | `protoc-gen-easyvalidate` | `protovalidate-go` | `protoc-gen-validate` (PGV) |
| --- | --- | --- | --- |
| Execution model | AOT-generated Go code | Runtime CEL + reflection | AOT-generated Go code (archived) |
| Service runtime dependencies | `google.golang.org/protobuf` only | `cel-go`, `buf.build`, reflection | `envoyproxy/protoc-gen-validate` |
| Valid-message allocations | **0 B/op, 0 allocs/op** | Heap allocations on nested/CEL | Low (legacy proto API only) |
| CEL & regex error detection | **Compile time** | Runtime / startup | Compile time (no CEL) |
| Official `protovalidate v1.3.0` conformance | **2,885 / 2,886 (99.97%)** | Reference implementation | Incompatible |
| Dual error codes (`RuleID` + unique `Code`) | Yes (`const Code...`, compile-time unique) | `RuleID` only | No |
| `FieldMask`, `contexts`, `shadow`, `nested` | Built-in | Not built-in | Not built-in |
| Go Protobuf Open / Hybrid / Opaque API | Full (`-tags=protoopaque`) | Reflection-based | Open API only |
| `go-grpc-middleware/v2` drop-in | `Validate()` + `ValidateAll()` | Requires separate interceptor | `Validate()` + `ValidateAll()` |

## Benchmarks

Median of 3 runs on Apple M5 Pro (`darwin/arm64`, Go 1.27.5, `-benchtime=500ms -count=3`) in [`benchmarks/`](benchmarks/) against `buf.build/go/protovalidate v1.4.1`:

| Scenario | `protoc-gen-easyvalidate` | `protovalidate-go v1.4.1` | Speedup | Allocations |
| --- | ---: | ---: | ---: | ---: |
| **SmallUser** (5 fields: UUID, email, string, int32, enum) | **82.8 ns/op**, 0 B/op, **0 allocs** | 432.8 ns/op, 0 B/op, 0 allocs | **5.2×** | 0 vs 0 |
| **LargeBatch** (1,000 nested items + unique tags) | **100.6 µs/op**, 0 B/op, **0 allocs** | 484.8 µs/op, 146,688 B/op, 7,001 allocs | **4.8×** | **0 vs 7,001** |
| **Custom CEL** (2 cross-field rules + `all()` comprehension) | **30.7 ns/op**, 0 B/op, **0 allocs** | 2,355 ns/op, 409 B/op, 15 allocs | **76.8×** | **0 vs 15** |
| **NumericBulk** (10,000 `double` with `finite = true`) | **7.32 µs/op**, 0 B/op, **0 allocs** | 146.8 µs/op, 48 B/op, 1 alloc | **20.1×** | **0 vs 1** |

Reproduce locally:

```sh
cd benchmarks && go test -run='^$' -bench=. -benchmem -benchtime=500ms -count=3 .
```

## Installation

### EasyP remote registry (no local binary required)

```yaml
# easyp.gen.yaml
version: v1
plugins:
  - remote: plugins.easyp.tech/protocolbuffers/go:v1.36.12
    out: gen
    opts:
      paths: source_relative
  - remote: plugins.easyp.tech/easyp/validate:v0.1.0
    out: gen
    opts:
      paths: source_relative
```

### Prebuilt binary (Linux, macOS & CI/CD)

Installs into `~/.local/bin` with SHA-256 checksum verification:

```sh
curl -fsSL https://raw.githubusercontent.com/easyp-tech/protoc-gen-easyvalidate/main/scripts/install.sh | sh
```

Pin a specific release and destination directory:

```sh
curl -fsSL https://raw.githubusercontent.com/easyp-tech/protoc-gen-easyvalidate/main/scripts/install.sh | sh -s -- -b /usr/local/bin v0.1.0
```

### From source

```sh
go install github.com/easyp-tech/protoc-gen-easyvalidate/cmd/protoc-gen-easyvalidate@latest
```

## Quick Start

### 1. Annotate messages (`val.v1`, `buf.validate`, or PGV)

```protobuf
syntax = "proto3";

package orders.v1;

import "google/protobuf/field_mask.proto";
import "google/protobuf/timestamp.proto";
import "val/v1/val.proto";

option (val.v1.file).code_prefix = "ORD_";

message CreateOrderRequest {
  option (val.v1.message) = {
    field_mask_field: "update_mask"
    cel: {
      id: "order.delivery_window"
      code: "DELIVERY_WINDOW_INVALID"
      message: "deliver_by must be after created_at"
      expression: "!has(this.deliver_by) || !has(this.created_at) || this.deliver_by > this.created_at"
    }
  };

  string id = 1 [(val.v1.field) = {
    required: true
    code: "ID_INVALID"
    contexts: ["patch"]
    string: {uuid: true}
  }];

  string customer_email = 2 [(val.v1.field) = {
    required: true
    code: "CUSTOMER_EMAIL_INVALID"
    error_message: "Provide a valid customer email address"
    contexts: ["create"]
    string: {email: true}
  }];

  google.protobuf.Timestamp created_at = 3;
  google.protobuf.Timestamp deliver_by = 4;
  google.protobuf.FieldMask update_mask = 5;
}
```

### 2. Validate in Go

```go
// Fail-fast (0 allocs on valid messages)
if err := req.Validate(); err != nil {
    return err
}

// Collect all violations and match exported error codes without magic strings
if err := req.ValidateAll(); err != nil {
    var ve *validateruntime.ValidationError
    if errors.As(err, &ve) && ve.HasCode(ordersv1.CodeOrdCustomerEmailInvalid) {
        // Type-safe handling
    }
}

// Runtime contexts, FieldMask, skipped fields, shadow rules, custom clock
err := req.ValidateWithOptions(
    validateruntime.WithFailFast(false),
    validateruntime.WithContexts("patch"),
    validateruntime.WithFieldMask("id", "customer_email"),
    validateruntime.WithShadowRules(true),
)
```

See [`examples/basic_go/`](examples/basic_go/) for a complete runnable EasyP v1 project.

## Migrating Existing Schemas

### From `bufbuild/protovalidate` (zero `.proto` edits)

Keep all existing `(buf.validate.field)`, `(buf.validate.message)`, `(buf.validate.oneof)`, and `(buf.validate.predefined)` annotations untouched. Add `protoc-gen-easyvalidate` to your code generation pipeline and optionally remap `buf/validate/validate.proto` so generated `*.pb.go` files no longer import `buf.build/gen/go/...`:

```yaml
# easyp.gen.yaml
version: v1
plugins:
  - remote: plugins.easyp.tech/protocolbuffers/go:v1.36.12
    out: gen
    opts:
      paths: source_relative
      Mbuf/validate/validate.proto: github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate
  - remote: plugins.easyp.tech/easyp/validate:v0.1.0
    out: gen
    opts:
      paths: source_relative
```

You can also attach orthogonal `(val.v1.field)` metadata (`code`, `contexts`, `error_message`, `skipped_fields`, `shadow`) alongside existing `(buf.validate.field)` rules on the same field; conflicting constraints fail fast at code generation time.

### From legacy `protoc-gen-validate` (PGV)

Enable `compat_pgv: true` to read `(validate.rules)`, `(validate.required)`, `(validate.disabled)`, and `(validate.ignored)` without rewriting `.proto` files, and optionally remap `validate/validate.proto` to drop `envoyproxy/protoc-gen-validate`:

```yaml
# easyp.gen.yaml
version: v1
plugins:
  - remote: plugins.easyp.tech/protocolbuffers/go:v1.36.12
    out: gen
    opts:
      paths: source_relative
      Mvalidate/validate.proto: github.com/easyp-tech/protoc-gen-easyvalidate/valir/pgv
  - remote: plugins.easyp.tech/easyp/validate:v0.1.0
    out: gen
    opts:
      paths: source_relative
      compat_pgv: true
```

### Drop-in `go-grpc-middleware/v2` integration

Generated messages satisfy `Validator` (`Validate() error`) and `ValidatorAll` (`ValidateAll() error`) out of the box, including rule-less messages when `emit_empty=true` (the default):

```go
import (
    "github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/validator"
    "google.golang.org/grpc"
)

srv := grpc.NewServer(
    grpc.UnaryInterceptor(validator.UnaryServerInterceptor(validator.WithFailFast())),
    grpc.StreamInterceptor(validator.StreamServerInterceptor(validator.WithFailFast())),
)
```

Omit `validator.WithFailFast()` to collect all violations via `ValidateAll()`.

## Plugin Options

Pass via `opts` in `easyp.gen.yaml` or `--easyvalidate_opt=...`:

| Option | Values | Default | Description |
| --- | --- | --- | --- |
| `lang` | `go` | `go` | Target language renderer |
| `api_level` | `auto`, `open`, `hybrid`, `opaque` | `auto` | Go protobuf accessor mode (`auto` respects `features.(pb.go).api_level` and `default_api_level`) |
| `emit_empty` | `true`, `false` | `true` | Emit no-op `Validate()` / `ValidateAll()` on rule-less messages for uniform gRPC interceptor use |
| `compat_pgv` | `true`, `false` | `false` | Enable reading legacy PGV `(validate.rules)` / `(validate.required)` / `(validate.disabled)` / `(validate.ignored)` |
| `unique_codes` | `error`, `warn`, `off` | `error` | Enforce uniqueness of custom error codes across all files in the request |
| `code_prefix` | string | `""` | Global fallback prefix for generated error codes (overridden by `option (val.v1.file).code_prefix`) |

## Runtime API (`validateruntime`)

Every generated message implements:
- `Validate() error` — fail-fast validation (`validateruntime.Validator`)
- `ValidateAll() error` — collect all violations (`validateruntime.ValidatorAll`)
- `ValidateWithOptions(opts ...validateruntime.Option) error` — configurable validation (`validateruntime.ConfigurableValidator`)

Available options:
- `WithFailFast(bool)` — stop on first violation or collect all
- `WithFieldMask(paths ...string)` / `WithProtoFieldMask(*fieldmaskpb.FieldMask)` — validate only matching dot-separated paths and descendants
- `WithSkippedFields(paths ...string)` — skip specific dot-separated paths
- `WithContexts(names ...string)` — activate contextual rules (e.g. `"create"`, `"patch"`)
- `WithShadowRules(bool)` — include rules marked `shadow = true`
- `WithNow(time.Time)` — pin the clock for `lt_now` / `gt_now` / `within` and CEL `now`

Error inspection on `*validateruntime.ValidationError`:
- `Violations []*Violation` — each carries `RuleID`, `RulePath`, `Code`, `Message`, `FieldPath` (`FieldPathString()`), `ForKey`, `Shadow`
- `HasCode(code string) bool`, `HasRuleID(ruleID string) bool`, `Codes() []string`
- `FieldViolations() []FieldViolationDetail` — flat list matching `google.rpc.BadRequest.FieldViolation` (`Field`, `Description`, `Reason`)
- `Unwrap() []error` — works with `errors.Is` / `errors.As`

## IR Library (`valir`)

The `valir` submodule parses all three validation dialects (`val.v1`, `buf.validate`, PGV) into a single typed IR and detects breaking changes between schema revisions — with only `google.golang.org/protobuf` as a dependency:

```go
import "github.com/easyp-tech/protoc-gen-easyvalidate/valir"

files, diags := valir.ExtractFiles(targetDescriptors, valir.ExtractOptions{
    CompatPGV:   true,
    UniqueCodes: valir.UniqueCodesError,
}, allDescriptors...)

// Compare previous and current IR versions for breaking rule tightenings or code changes
findings := valir.Diff(prevFileIR, currFileIR)
```

## Modules

| Module | Min Go | Dependencies | Purpose |
| --- | --- | --- | --- |
| `github.com/easyp-tech/protoc-gen-easyvalidate` | `1.27.5` | `cel-go`, `easyprotoc`, `protobuf` | CLI plugin binary and AOT compiler |
| `github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime` | `1.26` | `google.golang.org/protobuf` only | Zero-alloc Go validation runtime |
| `github.com/easyp-tech/protoc-gen-easyvalidate/valir` | `1.26` | `google.golang.org/protobuf` only | Multi-dialect validation IR, `valir.Diff`, and zero-BSR proto packages (`valir/valv1`, `valir/bufvalidate`, `valir/pgv`) |

## Conformance & Verification

```sh
make lint            # golangci-lint across all 7 Go modules
make test            # unit, golden, compat, and example tests with -race
make test-opaque     # Go Protobuf Opaque API (-tags=protoopaque) tests
make conformance     # official bufbuild/protovalidate v1.3.0 suite (2,885 / 2,886 PASS)
make vuln            # govulncheck across root, valir, and validateruntime
sh scripts/check-install.sh
```

The single expected conformance skip in [`tools/conformance/expected_failures.yaml`](tools/conformance/expected_failures.yaml) is `custom_rules / runtime/dyn_incorrect_type` (`dyn(this).b == 'foo'`), which is intentionally rejected at compile time rather than failing at runtime.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
