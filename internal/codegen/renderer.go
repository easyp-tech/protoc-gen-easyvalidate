package codegen

import (
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// RenderContext supplies shared inputs to a target-language Renderer.
type RenderContext struct {
	Plugin      *protogen.Plugin
	Options     Options
	FilesByPath map[string]protoreflect.FileDescriptor
}

// EmitFile writes a generated file verbatim into the plugin response using a
// language-neutral output path without requiring Go import metadata.
func (c RenderContext) EmitFile(relPath, content string) {
	if c.Plugin == nil {
		return
	}
	gen := c.Plugin.NewGeneratedFile(relPath, "")
	_, err := gen.Write([]byte(content))
	if err != nil {
		c.Plugin.Error(err)
	}
}

// Renderer transforms validated, CEL-lowered valir.File units into target code.
type Renderer interface {
	Language() string
	Render(ctx RenderContext, files []*valir.File) error
}

// RendererFactory constructs a Renderer instance for a registered target language.
type RendererFactory func() Renderer
