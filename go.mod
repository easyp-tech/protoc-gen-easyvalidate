module github.com/easyp-tech/protoc-gen-easyvalidate

// 1.27.5 aligns CI/GoReleaser binaries with the Docker builder and includes stdlib CVE fixes
// (CVE-2026-97044..97053); library submodules valir and validateruntime stay on go 1.26.
go 1.27.5

require (
	cel.dev/cel-go v0.33.2
	github.com/easyp-tech/easyprotoc v0.3.0
	github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime v0.0.0-00010101000000-000000000000
	github.com/easyp-tech/protoc-gen-easyvalidate/valir v0.0.0
	google.golang.org/protobuf v1.36.12
)

require (
	cel.dev/expr v0.25.1 // indirect
	github.com/antlr4-go/antlr/v4 v4.13.1 // indirect
	go.yaml.in/yaml/v3 v3.0.4 // indirect
	golang.org/x/exp v0.0.0-20240823005443-9b4947da3948 // indirect
	golang.org/x/text v0.41.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20240826202546-f6391c0de4c7 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20240826202546-f6391c0de4c7 // indirect
)

replace (
	github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime => ./validateruntime
	github.com/easyp-tech/protoc-gen-easyvalidate/valir => ./valir
)
