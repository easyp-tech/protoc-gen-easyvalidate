package pipeline

import (
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/cpp"
)

//nolint:gochecknoinits // Conflict-free per-language renderer registration matching Wave 1-3 targets.
func init() {
	RegisterRenderer(codegen.LangCPP, func() codegen.Renderer {
		return cpp.NewRenderer()
	})
}
