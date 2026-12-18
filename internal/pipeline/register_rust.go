package pipeline

import (
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/rust"
)

//nolint:gochecknoinits // Conflict-free per-language renderer registration; Wave 1-3 targets follow this pattern.
func init() {
	RegisterRenderer(codegen.LangRust, func() codegen.Renderer {
		return rust.NewRenderer()
	})
}
