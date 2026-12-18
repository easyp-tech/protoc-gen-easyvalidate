package pipeline

import (
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen/jvm"
)

//nolint:gochecknoinits // Conflict-free per-language renderer registration for Java and Kotlin targets.
func init() {
	RegisterRenderer(codegen.LangJava, func() codegen.Renderer {
		return jvm.NewJavaRenderer()
	})
	RegisterRenderer(codegen.LangKotlin, func() codegen.Renderer {
		return jvm.NewKotlinRenderer()
	})
}
