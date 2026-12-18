package pipeline

import (
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/swift"
)

//nolint:gochecknoinits // Conflict-free per-language renderer registration matching register_go.go.
func init() {
	RegisterRenderer(codegen.LangSwift, func() codegen.Renderer {
		return swift.NewRenderer()
	})
}
