# protoc-gen-easyvalidate

[![CI](https://github.com/easyp-tech/protoc-gen-easyvalidate/actions/workflows/tests.yml/badge.svg)](https://github.com/easyp-tech/protoc-gen-easyvalidate/actions/workflows/tests.yml)
[![Release](https://img.shields.io/github/v/release/easyp-tech/protoc-gen-easyvalidate)](https://github.com/easyp-tech/protoc-gen-easyvalidate/releases/latest)
[![License](https://img.shields.io/github/license/easyp-tech/protoc-gen-easyvalidate?color=blue)](LICENSE)

Polyglot, ahead-of-time (AOT) Protobuf validation code generator for **10 languages**: Go, Python, TypeScript, Java, Kotlin, Swift, Dart, Rust, C#, and C++20. Part of the [EasyP](https://github.com/easyp-tech/easyp) ecosystem.

`protoc-gen-easyvalidate` compiles validation rules from [`bufbuild/protovalidate`](https://github.com/bufbuild/protovalidate) (`v1.3.0`), legacy [`protoc-gen-validate`](https://github.com/bufbuild/protoc-gen-validate) (PGV), and a standalone vendor-neutral [`val.v1`](proto/val/v1/val.proto) schema into idiomatic native validators — with zero runtime CEL evaluation, zero reflection, and zero `buf.build` or `cel-go` dependencies in your service binaries.

> **Conformance across all 10 languages:** Every target (Go, Python, TypeScript, Java, Kotlin, Swift, Dart, Rust, C#, C++20) passes **2,885 / 2,886 (99.97%)** of the official `bufbuild/protovalidate v1.3.0` conformance suite (`--strict_error`) and **665 / 665** shared RFC format and UTF-8 test vectors in [`runtime/spec/format_vectors.json`](runtime/spec/format_vectors.json).

## Comparison

| Capability | `protoc-gen-easyvalidate` | `protovalidate` | `protoc-gen-validate` (PGV) |
| --- | --- | --- | --- |
| Execution model | AOT-generated native code (10 languages) | Runtime CEL + reflection | AOT-generated code (archived) |
| Service runtime dependencies | Target Protobuf SDK only (`runtime=package` or zero-package `runtime=inline`) | CEL engine + reflection + `buf.build` | `envoyproxy/protoc-gen-validate` |
| Valid-message allocations | **0 B/op, 0 allocs/op** (Go, Rust, C#, C++20; 0 B retained in Swift) | Heap allocations on nested/CEL | Low (legacy proto API only) |
| CEL & regex error detection | **Compile time** | Runtime / startup | Compile time (no CEL) |
| Official `protovalidate v1.3.0` conformance | **2,885 / 2,886 (99.97%)** across all 10 targets | Reference implementation | Incompatible |
| Shared RFC format & UTF-8 vectors | **665 / 665** across all 10 targets | Per-language implementations | Partial |
| Dual error codes (`RuleID` + unique `Code`) | Yes (compile-time unique constants in every target) | `RuleID` only | No |
| `FieldMask`, `contexts`, `shadow`, `nested`, `skipped_fields`, `WithNow` | Built-in across all 10 languages | Not built-in | Not built-in |
| Go Protobuf Open / Hybrid / Opaque API | Full (`-tags=protoopaque`) | Reflection-based | Open API only |
| RPC middleware integration | Go (`go-grpc-middleware/v2`), Python (`grpcio`), TypeScript (`Connect-ES`), Java/Kotlin (`grpc-api`), Rust (`tonic`) | Separate interceptors | Go `Validate()` / `ValidateAll()` |

## Supported Languages

All 9 non-Go targets support both `runtime=package` (importing the thin native runtime library) and `runtime=inline` (emitting a self-contained runtime file directly alongside generated validators with zero external runtime package dependency).

| Language | Protobuf SDK Target | `lang=` (aliases) | Idiomatic API | Runtime (`runtime=package` / `runtime=inline`) | Conformance | Benchmark Highlights (Valid) |
| --- | --- | --- | --- | --- | :---: | --- |
| **Go** | `google.golang.org/protobuf` (Open / Hybrid / Opaque) | `go` (default) | `msg.Validate()`, `ValidateAll()`, `ValidateWithOptions(...)` | `validateruntime` Go module | 2,885 / 2,886 | SmallUser **82.8 ns** (0 B, 5.2×), CEL **30.7 ns** (76.8×) |
| **Python** | `protobuf >= 5.26` (`.py` + `.pyi` stubs) | `python` (`py`) | `validate(msg)`, `validate_all(msg)`, `validate_with_options(msg, opts)` | `easyp-validate-runtime` / `_easyvalidate_runtime/` | 2,885 / 2,886 | SmallUser **1.44 µs**, CEL **1.52 µs** (2.8×) |
| **TypeScript** | `@bufbuild/protobuf` v2 (`protobuf-es`) | `typescript` (`ts`) | `validate<Msg>(msg)`, `validateAll<Msg>(msg)`, `validate<Msg>WithOptions(msg, opts)` | `@easyp-tech/validate-runtime` / `_easyvalidate_runtime.ts` | 2,885 / 2,886 | SmallUser **150.9 ns** (3.2×), CEL **291.1 ns** (26.5×) |
| **Java** | `protobuf-java` (JDK 17+) | `java` | `<Msg>Validator.validate(msg)`, `validateAll(msg)`, `validate(msg, opts)` | `tech.easyp:easyvalidate-runtime` / embedded Java sources | 2,885 / 2,886 | SmallUser **101.1 ns** (11.1×), CEL **38.5 ns** (134.6×) |
| **Kotlin** | `protobuf-kotlin` (JDK 17+) | `kotlin` (`kt`) | `msg.validate()`, `msg.validateAll()`, `msg.validate { ... }` DSL | `tech.easyp:easyvalidate-runtime-kotlin` / embedded JVM sources | 2,885 / 2,886 | Shares JVM AOT bytecode engine with Java |
| **Swift** | `apple/swift-protobuf` (Swift 6) | `swift` | `try msg.validate()`, `validateAll()`, `validate(options:)` | `EasyValidateRuntime` (SwiftPM) / `EasyValidateRuntime.swift` | 2,885 / 2,886 | SmallUser **226.8 ns** (0 B retained), CEL **63.9 ns** |
| **Dart** | `protobuf` + `fixnum` (VM, AOT, Flutter, Web) | `dart` | `msg.validate()`, `validateAll()`, `validateWithOptions(opts)` | `easyvalidate_runtime` / `_easyvalidate_runtime.dart` | 2,885 / 2,886 | SmallUser **114.3 ns** JIT / **130.7 ns** AOT, Bulk **15.58 µs** AOT |
| **Rust** | `prost` 0.14 + optional `tonic` (MSRV 1.85) | `rust` (`rs`) | `msg.validate()`, `validate_all()`, `validate_with_options(&opts)` (`Validatable`) | `easyvalidate-runtime` / `easyvalidate_runtime.rs` | 2,885 / 2,886 | SmallUser **53.8 ns** (0 allocs), CEL **21.3 ns** (0 allocs) |
| **C#** | `Google.Protobuf` (.NET 8+, NativeAOT) | `csharp` (`cs`) | `msg.Validate()`, `ValidateAll()`, `ValidateWithOptions(opts)` (`IValidatable`) | `EasyP.Validate.Runtime` / `EasyP.Validate.Runtime.g.cs` | 2,885 / 2,886 | SmallUser **90.4 ns** (0 B), CEL **35.9 ns** (0 B) |
| **C++20** | `libprotobuf` (RE2 or `-DEASYVALIDATE_NO_RE2`, `-fno-exceptions -fno-rtti`) | `cpp` | `Validate(msg)`, `ValidateAll(msg)`, `Validate(msg, opts)` | `easyvalidate::runtime` (CMake) / `easyvalidate_runtime.h` | 2,885 / 2,886 | SmallUser **58.5 ns** (0 allocs), CEL **26.7 ns** (0 allocs) |

Runnable end-to-end projects covering `runtime=package`, `runtime=inline`, `val.v1`, `buf.validate`, PGV, dual error codes, `FieldMask`, `contexts`, `shadow`, `nested`, `skipped_fields`, and `WithNow` are available under [`examples/`](examples/) (`basic_go`, `basic_python`, `basic_ts`, `basic_jvm`, `basic_swift`, `basic_dart`, `basic_rust`, `basic_csharp`, `basic_cpp`).

## Benchmarks

### Go vs `protovalidate-go`

Median of 3 runs on Apple Silicon (`darwin/arm64`, Go 1.27.5, `-benchtime=500ms -count=3`) in [`benchmarks/`](benchmarks/) against `buf.build/go/protovalidate v1.4.1`:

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

### Polyglot Benchmark Suite

Measured across the same 4 valid-message scenarios on Apple Silicon (`arm64`, release builds) in [`benchmarks/`](benchmarks/):

| Language (Toolchain & Baseline) | SmallUser | LargeBatch (1,000) | Custom CEL | NumericBulk (10,000) | Valid Allocations |
| --- | ---: | ---: | ---: | ---: | ---: |
| **Rust** (`rustc 1.97.1 --release`) | **53.8 ns** | **37.68 µs** | **21.3 ns** | **6.99 µs** | **0 B, 0 allocs** |
| **C++20** (`clang++ 23.1.6 -O3`) | **58.5 ns** | **51.37 µs** | **26.7 ns** | **8.43 µs** | **0 B, 0 allocs** |
| **Go** (`go 1.27.5`, vs `protovalidate-go v1.4.1`) | **82.8 ns** (5.2×) | **100.60 µs** (4.8×) | **30.7 ns** (76.8×) | **7.32 µs** (20.1×) | **0 B, 0 allocs** |
| **C#** (`.NET 8.0.34 -c Release`) | **90.4 ns** | **105.69 µs** | **35.9 ns** | **9.98 µs** | **0 B** |
| **Java / Kotlin** (`JDK 21` JMH, vs `build.buf:protovalidate 1.4.0`) | **101.1 ns** (11.1×) | **98.60 µs** (27.0×) | **38.5 ns** (134.6×) | **15.01 µs** (172.6×) | JVM steady-state |
| **Dart VM JIT** (`Dart 3.13.2`) | **114.3 ns** | **185.45 µs** | **391.4 ns** | **17.02 µs** | Dart VM |
| **Dart AOT** (`Dart 3.13.2`, `dart compile exe`) | **130.7 ns** | **194.82 µs** | **406.1 ns** | **15.58 µs** | Native AOT |
| **TypeScript** (`Node 22.23.1`, vs `@bufbuild/protovalidate v1.3.2`) | **150.9 ns** (3.2×) | **136.29 µs** (6.9×) | **291.1 ns** (26.5×) | **22.66 µs** (34.7×) | V8 JIT |
| **Swift** (`Swift 6.4 -c release`) | **226.8 ns** | **384.22 µs** | **63.9 ns** | **81.60 µs** | **0 B retained** |
| **Python** (`Python 3.13.15`, vs `protovalidate 2.2.0` Rust/CEL) | **1.44 µs** | **2,344 µs** | **1.52 µs** (2.8×) | **968.9 µs** | CPython |

## Installation

### EasyP remote registry (no local binary required)

```yaml
# easyp.gen.yaml
version: v1
plugins:
  - remote: plugins.easyp.tech/protocolbuffers/go
    version: v1.36.12
    out: gen
    opts:
      paths: source_relative
  - remote: plugins.easyp.tech/easyp/validate
    version: v0.2.0
    out: gen
    opts:
      paths: source_relative
```

To target another language (with either `runtime: package` or self-contained `runtime: inline`), set `lang`:

```yaml
  - remote: plugins.easyp.tech/easyp/validate
    version: v0.2.0
    out: gen/ts
    opts:
      lang: typescript
      runtime: inline
```

### Prebuilt binary (Linux, macOS & CI/CD)

Installs into `~/.local/bin` with SHA-256 checksum verification:

```sh
curl -fsSL https://raw.githubusercontent.com/easyp-tech/protoc-gen-easyvalidate/main/scripts/install.sh | sh
```

Pin a specific release and destination directory:

```sh
curl -fsSL https://raw.githubusercontent.com/easyp-tech/protoc-gen-easyvalidate/main/scripts/install.sh | sh -s -- -b /usr/local/bin v0.2.0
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

See [`examples/`](examples/) for complete runnable examples in all 10 languages (`basic_go`, `basic_python`, `basic_ts`, `basic_jvm`, `basic_swift`, `basic_dart`, `basic_rust`, `basic_csharp`, `basic_cpp`).

## Migrating Existing Schemas

### From `bufbuild/protovalidate` (zero `.proto` edits)

Keep all existing `(buf.validate.field)`, `(buf.validate.message)`, `(buf.validate.oneof)`, and `(buf.validate.predefined)` annotations untouched. Add `protoc-gen-easyvalidate` to your code generation pipeline and optionally remap `buf/validate/validate.proto` so generated Go `*.pb.go` files no longer import `buf.build/gen/go/...`:

```yaml
# easyp.gen.yaml
version: v1
plugins:
  - remote: plugins.easyp.tech/protocolbuffers/go
    version: v1.36.12
    out: gen
    opts:
      paths: source_relative
      Mbuf/validate/validate.proto: github.com/easyp-tech/protoc-gen-easyvalidate/valir/bufvalidate
  - remote: plugins.easyp.tech/easyp/validate
    version: v0.2.0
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
  - remote: plugins.easyp.tech/protocolbuffers/go
    version: v1.36.12
    out: gen
    opts:
      paths: source_relative
      Mvalidate/validate.proto: github.com/easyp-tech/protoc-gen-easyvalidate/valir/pgv
  - remote: plugins.easyp.tech/easyp/validate
    version: v0.2.0
    out: gen
    opts:
      paths: source_relative
      compat_pgv: true
```

### Drop-in `go-grpc-middleware/v2` integration

Generated Go messages satisfy `Validator` (`Validate() error`) and `ValidatorAll` (`ValidateAll() error`) out of the box, including rule-less messages when `emit_empty=true` (the default):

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
| `lang` | `go`, `python` (`py`), `typescript` (`ts`), `java`, `kotlin` (`kt`), `swift`, `dart`, `rust` (`rs`), `csharp` (`cs`), `cpp` | `go` | Target language renderer |
| `runtime` | `package`, `inline` | `package` | Import the published native runtime (`package`) or emit a self-contained runtime file alongside generated validators (`inline`) for non-Go targets |
| `api_level` | `auto`, `open`, `hybrid`, `opaque` | `auto` | Go protobuf accessor mode (`auto` respects `features.(pb.go).api_level` and `default_api_level`) |
| `emit_empty` | `true`, `false` | `true` | Emit no-op validators on rule-less messages for uniform middleware/interceptor use |
| `compat_pgv` | `true`, `false` | `false` | Enable reading legacy PGV `(validate.rules)` / `(validate.required)` / `(validate.disabled)` / `(validate.ignored)` |
| `unique_codes` | `error`, `warn`, `off` | `error` | Enforce uniqueness of custom error codes across all files in the request |
| `code_prefix` | string | `""` | Global fallback prefix for generated error codes (overridden by `option (val.v1.file).code_prefix`) |
| `ts_target` | `protobuf-es` | `protobuf-es` | TypeScript Protobuf SDK target (`lang=typescript`) |
| `ts_import_ext` | `.js`, `.ts`, `none` | `.js` | Import file extension emitted in generated TypeScript validators (`lang=typescript`) |
| `swift_visibility` | `public`, `internal` | `public` | Access modifier emitted on generated Swift validator extensions and codes (`lang=swift`) |
| `cpp_header_ext` | `.h`, `.hpp` | `.h` | Header file extension emitted for generated C++20 validator headers (`lang=cpp`) |
| `csharp_file_ext` | `*.cs` suffix | `.Validate.g.cs` | Output file suffix for generated C# validator partial classes (`lang=csharp`) |

## Runtime API (`validateruntime`)

Every generated Go message implements (with idiomatic equivalents in all other 9 runtimes):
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

## Modules & Runtimes

| Module / Package | Path | Dependencies | Purpose |
| --- | --- | --- | --- |
| `github.com/easyp-tech/protoc-gen-easyvalidate` | `.` | `cel-go`, `easyprotoc`, `protobuf` | CLI plugin binary and polyglot AOT compiler (Go 1.27.5+) |
| `github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime` | `validateruntime/` | `google.golang.org/protobuf` only | Zero-alloc Go validation runtime (Go 1.26+) |
| `github.com/easyp-tech/protoc-gen-easyvalidate/valir` | `valir/` | `google.golang.org/protobuf` only | Multi-dialect validation IR, `valir.Diff`, and zero-BSR proto packages (`valir/valv1`, `valir/bufvalidate`, `valir/pgv`) |
| `easyp-validate-runtime` | `runtime/python/` | `protobuf >= 5.26` (optional `grpcio`) | Python 3.10+ runtime |
| `@easyp-tech/validate-runtime` | `runtime/typescript/` | Zero runtime deps (peer `@bufbuild/protobuf ^2.0.0`) | TypeScript / Node 22+ runtime |
| `tech.easyp:easyvalidate-runtime` / `-kotlin` | `runtime/jvm/` | `protobuf-java` / `protobuf-kotlin` (optional `grpc-api`) | Java 17+ and Kotlin 2.1+ runtimes |
| `EasyValidateRuntime` | `Package.swift`, `runtime/swift/` | `apple/swift-protobuf` | Swift 6 runtime (SwiftPM) |
| `easyvalidate_runtime` | `runtime/dart/` | `protobuf`, `fixnum` (pure Dart, zero FFI/`dart:io`) | Dart 3.5+ / Flutter / Web runtime |
| `easyvalidate-runtime` | `runtime/rust/` | `prost`, `prost-types`, `regex` (optional `tonic`) | Rust edition 2024 (MSRV 1.85) runtime |
| `EasyP.Validate.Runtime` | `runtime/csharp/` | `Google.Protobuf` | .NET 8+ NativeAOT-compatible runtime |
| `easyvalidate::runtime` | `runtime/cpp/` | Header-only C++20 (`re2` or `-DEASYVALIDATE_NO_RE2`) | C++20 CMake runtime (`-fno-exceptions -fno-rtti` compatible) |

## Conformance & Verification

```sh
make lint                     # golangci-lint across all 7 Go modules
make test                     # Go unit, golden, compat, and example tests with -race
make test-opaque              # Go Protobuf Opaque API (-tags=protoopaque) tests
make vuln                     # govulncheck across root, valir, and validateruntime
sh scripts/check-install.sh   # offline verification of scripts/install.sh

# Official bufbuild/protovalidate v1.3.0 conformance (--strict_error, 2,885 / 2,886 PASS per target):
make conformance              # Go
make conformance-python       # Python
make conformance-typescript   # TypeScript
make conformance-java         # Java
make conformance-kotlin       # Kotlin
make conformance-swift        # Swift
make conformance-dart         # Dart
make conformance-rust         # Rust
make conformance-csharp       # C# (.NET 8)
make conformance-cpp          # C++20
make conformance-all          # All 10 languages
```

All 10 runtimes are additionally verified against the shared 665-vector RFC format and UTF-8 test suite in [`runtime/spec/format_vectors.json`](runtime/spec/format_vectors.json) (email, hostname, IPv4/IPv6/CIDR, URI/URI-ref, UUID/TUUID, ULID, HTTP header names/values, host-and-port, protobuf FQN, UTF-8 validity and code-point/byte lengths).

The single expected conformance skip in [`tools/conformance/expected_failures.yaml`](tools/conformance/expected_failures.yaml) is `custom_rules / runtime/dyn_incorrect_type` (`dyn(this).b == 'foo'`), which is intentionally rejected at compile time rather than failing at runtime.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
