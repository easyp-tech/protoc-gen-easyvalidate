# protoc-gen-easyvalidate

Zero-allocation, strict ahead-of-time (AOT) Protobuf validation code generator — compatible with [`bufbuild/protovalidate`](https://github.com/bufbuild/protovalidate) (`v1.3.0`), legacy [`protoc-gen-validate`](https://github.com/bufbuild/protoc-gen-validate), and a standalone vendor-neutral `val.v1` schema.

- **Zero runtime CEL / zero reflection:** `cel-go` runs strictly at code generation time. Generated Go code and `validateruntime` depend only on `google.golang.org/protobuf` — zero `cel-go`, zero `buf.build`, zero `protoc-gen-validate` in your service binary.
- **0 B/op, 0 allocs/op on valid messages:** Stack-allocated validation cursor (`validateruntime.State`), hand-rolled zero-alloc format validators (`Email`, `UUID`, `TUUID`, `ULID`, `IP`/`CIDR`/`Prefix`, `URI`/`URIRef`, `Hostname`, `HostAndPort`, `ProtobufFQN`, HTTP headers), and hoisted compiled regexes.
- **Compile-time safety:** Invalid regexes, mismatched rule types, broken CEL syntax/field names/return types, duplicate custom error codes, and bad `nested` / `skipped_fields` / `field_mask_field` paths fail fast at codegen time instead of crashing in production.
- **Official conformance (`bufbuild/protovalidate v1.3.0`, `--strict_error`):** **2,885 / 2,886 (99.97%) PASS**, 0 unexpected failures, 1 intentional strict-AOT skip (`custom_rules / runtime/dyn_incorrect_type` because `dyn()` is rejected at compile time).
- **Dual error codes:** Every `Violation` carries both a `protovalidate`-compatible `RuleID` (e.g. `string.email`) and a unique machine-readable `Code` (default `VAL_*` or custom exported Go `const Code...`, enforced unique across the schema).
- **First-class runtime controls:** `FieldMask` (runtime `WithFieldMask` or declarative `field_mask_field`), `skipped_fields`, 64-bit bitmask validation `contexts` (`create`/`patch`/custom), `shadow` rules, `nested` rules, custom clock (`WithNow`), and full Go Protobuf Open / Hybrid / Opaque API (`-tags=protoopaque`) support.
- **Drop-in `go-grpc-middleware/v2` compatibility:** Every message implements `Validate() error` (fail-fast), `ValidateAll() error` (collect-all), and `ValidateWithOptions(opts ...validateruntime.Option) error`.
- **Reusable IR foundation (`valir`):** Public Go submodule `github.com/easyp-tech/protoc-gen-easyvalidate/valir` parses all three dialects into one typed IR with `valir.Diff` for breaking-change detection — zero `cel-go` and zero `buf.build` dependencies.

## Benchmarks

Measured on Apple M5 Pro (`darwin/arm64`, Go 1.26, `go test -bench=. -benchmem -benchtime=500ms -count=3 ./...` in [`benchmarks/`](benchmarks/)) against `buf.build/go/protovalidate v1.4.1`:

| Scenario | `protoc-gen-easyvalidate` | `protovalidate-go v1.4.1` | Speedup | Allocations |
| --- | ---: | ---: | ---: | ---: |
| **SmallUser** (5 fields: UUID, email, string, int32, enum) | **76.9 ns/op**, 0 B/op, **0 allocs** | 425.2 ns/op, 0 B/op, 0 allocs | **5.5×** | 0 vs 0 |
| **LargeBatch** (1,000 nested items + unique tags) | **92.9 µs/op**, 0 B/op, **0 allocs** | 475.0 µs/op, 146,539 B/op, 7,001 allocs | **5.1×** | **0 vs 7,001** |
| **Custom CEL** (2 cross-field rules + `all()` comprehension) | **35.4 ns/op**, 0 B/op, **0 allocs** | 2,555 ns/op, 409 B/op, 15 allocs | **72.2×** | **0 vs 15** |
| **NumericBulk** (10,000 `double` with `finite = true`) | **7.5 µs/op**, 0 B/op, **0 allocs** | 151.2 µs/op, 48 B/op, 1 alloc | **20.1×** | **0 vs 1** |

Reproduce locally:

```sh
cd benchmarks && go test -bench=. -benchmem -count=3 ./...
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

### Prebuilt binary

```sh
curl -fsSL https://raw.githubusercontent.com/easyp-tech/protoc-gen-easyvalidate/main/scripts/install.sh | sh
```

### From source

```sh
go install github.com/easyp-tech/protoc-gen-easyvalidate/cmd/protoc-gen-easyvalidate@latest
```

## Quick Start

### 1. Define rules (`val.v1`, `buf.validate`, or legacy PGV)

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

You can also keep existing `(buf.validate.*)` annotations as-is (zero proto edits) and optionally attach orthogonal `(val.v1.field)` metadata (`code`, `contexts`, `error_message`, `skipped_fields`, `shadow`) on the same field. To eliminate `buf.build/gen/go/...` from generated `*.pb.go` files when using `buf/validate/validate.proto`, pass `Mbuf/validate/validate.proto=github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate` to `protoc-gen-go`.

For legacy PGV schemas using `(validate.rules)`, enable `compat_pgv=true`.

### 2. Validate in Go

```go
// Fail-fast (0 allocs on valid messages; works with go-grpc-middleware/v2)
if err := req.Validate(); err != nil { ... }

// Collect all violations
if err := req.ValidateAll(); err != nil {
    var ve *validateruntime.ValidationError
    if errors.As(err, &ve) && ve.HasCode(ordersv1.CodeOrdCustomerEmailInvalid) {
        // Type-safe handling without magic strings
    }
}

// Runtime contexts, FieldMask, skipped fields, shadow mode, custom clock
err := req.ValidateWithOptions(
    validateruntime.WithFailFast(false),
    validateruntime.WithContexts("patch"),
    validateruntime.WithFieldMask("id", "customer_email"),
    validateruntime.WithShadowRules(true),
)
```

See [`examples/basic_go/`](examples/basic_go/) for a complete EasyP v1 working example.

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

## Modules

- `github.com/easyp-tech/protoc-gen-easyvalidate` — CLI plugin binary (`cmd/protoc-gen-easyvalidate`) and AOT compiler (`internal/celcompiler`, `internal/codegen`, `internal/pipeline`).
- `github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime` — Zero-alloc Go validation runtime (depends only on `google.golang.org/protobuf`).
- `github.com/easyp-tech/protoc-gen-easyvalidate/valir` — Shared multi-dialect validation IR, `valir.Diff` breaking-change detector, and zero-BSR protobuf packages (`valir/valv1`, `valir/bufvalidate`, `valir/pgv`; depends only on `google.golang.org/protobuf`).

## Development & Verification

```sh
make test            # unit tests with -race across valir, validateruntime, and compiler
make test-opaque     # Opaque API (-tags=protoopaque) verification
make conformance     # official bufbuild/protovalidate v1.3.0 conformance suite (2,886 tests)
sh scripts/check-install.sh
```

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
