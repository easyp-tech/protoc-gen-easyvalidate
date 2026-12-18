package pipeline

import (
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/dart"
)

//nolint:gochecknoinits // Conflict-free per-language renderer registration matching register_go.go.
func init() {
	RegisterRenderer(codegen.LangDart, func() codegen.Renderer {
		return dart.NewRenderer()
	})
}
