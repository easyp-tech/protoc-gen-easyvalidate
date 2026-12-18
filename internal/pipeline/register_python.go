package pipeline

import (
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/python"
)

//nolint:gochecknoinits // Conflict-free per-language renderer registration matching register_go.go.
func init() {
	RegisterRenderer(codegen.LangPython, func() codegen.Renderer {
		return python.NewRenderer()
	})
}
