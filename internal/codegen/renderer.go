package codegen

import (
	"google.golang.org/protobuf/compiler/protogen"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// RenderContext supplies shared inputs to a target-language Renderer.
type RenderContext struct {
	Plugin  *protogen.Plugin
	Options Options
}

// Renderer transforms validated, CEL-lowered valir.File units into target code.
// Phase 1 ships Go; Phase 2 adds Rust, Swift, Kotlin, C#, TypeScript, Python, Java, and OpenAPI.
type Renderer interface {
	Language() string
	Render(ctx RenderContext, files []*valir.File) error
}
