# AGENTS.md

Repository guide for AI coding agents working on `easyp-tech/protoc-gen-easyvalidate`.

## Module Architecture

- Root module (`go.mod`): plugin CLI (`cmd/protoc-gen-easyvalidate`), strict AOT CEL compiler (`internal/celcompiler`), Go renderer (`internal/codegen/golang`), 6-phase orchestrator (`internal/pipeline`), and conformance generator (`tools/conformance/genconformance`). Build-time `cel.dev/cel-go` lives **only** here.
- `valir/` (`valir/go.mod`): shared zero-CEL, zero-BSR intermediate representation (`valir.ExtractFiles`, `valir.Diff`, `valir/valv1`, `valir/bufvalidate`, `valir/pgv`). Must depend **only** on `google.golang.org/protobuf`.
- `validateruntime/` (`validateruntime/go.mod`): zero-allocation Go runtime imported by generated `*.validate.pb.go` files. Must depend **only** on `google.golang.org/protobuf`.
- `compat/` (`compat/go.mod`): isolated backward-compatibility test suite (`rapid` differential oracle vs `buf.build/go/protovalidate v1.4.1`, `go-grpc-middleware/v2` unary/stream tests, legacy PGV parity).
- `testdata/compat/v0.1.0/` (`go.mod`): frozen `v0.1.0` generated code verified against current `validateruntime`.
- `benchmarks/` (`benchmarks/go.mod`): isolated reproducible benchmarks against `buf.build/go/protovalidate v1.4.1`.

## Invariants

1. **Zero `cel-go` and zero `buf.build` in `valir` and `validateruntime`:** verify with `go list -m all`.
2. **0 B/op, 0 allocs/op on valid hot path:** all format helpers and `validateruntime.State` path/skip operations must stay allocation-free; verify with `go test -race ./internal/testproto/... ./validateruntime/...`.
3. **Go Protobuf Opaque API safety:** generated code must compile and pass with `-tags=protoopaque`.
4. **Deterministic output:** `CodeGeneratorResponse` files, regex vars, skip tables, and exported code constants must be deterministically sorted.
5. **Conformance hygiene:** run `make conformance` (`--strict_error`) after changing any extraction, CEL lowering, format validation, or Go emission logic. Only genuinely dynamic non-AOT constructs belong in `tools/conformance/expected_failures.yaml`.
6. **Public repository hygiene:** do not commit internal planning notes or unpublished scratch files.
