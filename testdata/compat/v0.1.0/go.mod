module github.com/easyp-tech/protoc-gen-easyvalidate/testdata/compat/v0_1_0

go 1.26

require (
	github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime v0.0.0
	github.com/easyp-tech/protoc-gen-easyvalidate/valir v0.0.0
	google.golang.org/protobuf v1.36.12
)

replace (
	github.com/easyp-tech/protoc-gen-easyvalidate/validateruntime => ../../../validateruntime
	github.com/easyp-tech/protoc-gen-easyvalidate/valir => ../../../valir
)
