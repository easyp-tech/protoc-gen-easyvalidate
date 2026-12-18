package golang

import (
	"fmt"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/gofeaturespb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

// GoAccessor abstracts Open, Hybrid, and Opaque Go protobuf field access so
// rule emission code remains identical across API levels.
type GoAccessor interface {
	IsOpaqueOrHybrid() bool
	ReadField(recv string, f *protogen.Field) string
	HasField(g *protogen.GeneratedFile, recv string, f *protogen.Field) string
	HasOneof(recv string, o *protogen.Oneof) string
	HasOneofMember(g *protogen.GeneratedFile, recv string, f *protogen.Field) string
}

// resolveAPILevel determines the effective Go protobuf API level for a file.
func resolveAPILevel(file *protogen.File, opt codegen.APILevel) codegen.APILevel {
	if opt != codegen.APILevelAuto {
		return opt
	}
	if file != nil && file.Proto != nil && file.Proto.Options != nil && file.Proto.Options.Features != nil {
		if proto.HasExtension(file.Proto.Options.Features, gofeaturespb.E_Go) {
			if gf, ok := proto.GetExtension(file.Proto.Options.Features, gofeaturespb.E_Go).(*gofeaturespb.GoFeatures); ok && gf != nil {
				switch gf.GetApiLevel() {
				case gofeaturespb.GoFeatures_API_OPAQUE:
					return codegen.APILevelOpaque
				case gofeaturespb.GoFeatures_API_HYBRID:
					return codegen.APILevelHybrid
				case gofeaturespb.GoFeatures_API_OPEN:
					return codegen.APILevelOpen
				}
			}
		}
	}
	return codegen.APILevelOpen
}

func newGoAccessor(level codegen.APILevel) GoAccessor {
	if level == codegen.APILevelOpaque || level == codegen.APILevelHybrid {
		return opaqueAccessor{}
	}
	return openAccessor{}
}

type opaqueAccessor struct{}

func (opaqueAccessor) IsOpaqueOrHybrid() bool { return true }

func (opaqueAccessor) ReadField(recv string, f *protogen.Field) string {
	return fmt.Sprintf("%s.Get%s()", recv, f.GoName)
}

func (opaqueAccessor) HasField(_ *protogen.GeneratedFile, recv string, f *protogen.Field) string {
	if f.Desc.IsMap() || f.Desc.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("len(%s.Get%s()) > 0", recv, f.GoName)
	}
	if f.Desc.HasPresence() {
		return fmt.Sprintf("%s.Has%s()", recv, f.GoName)
	}
	return nonZeroExpr(recv+".Get"+f.GoName+"()", f.Desc.Kind())
}

func (opaqueAccessor) HasOneof(recv string, o *protogen.Oneof) string {
	return fmt.Sprintf("%s.Has%s()", recv, o.GoName)
}

func (opaqueAccessor) HasOneofMember(_ *protogen.GeneratedFile, recv string, f *protogen.Field) string {
	return fmt.Sprintf("%s.Has%s()", recv, f.GoName)
}

type openAccessor struct{}

func (openAccessor) IsOpaqueOrHybrid() bool { return false }

func (openAccessor) ReadField(recv string, f *protogen.Field) string {
	return fmt.Sprintf("%s.Get%s()", recv, f.GoName)
}

func (openAccessor) HasField(g *protogen.GeneratedFile, recv string, f *protogen.Field) string {
	if f.Desc.IsMap() || f.Desc.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("len(%s.Get%s()) > 0", recv, f.GoName)
	}
	if f.Oneof != nil && !f.Oneof.Desc.IsSynthetic() {
		return fmt.Sprintf("func() bool { _, ok := %s.Get%s().(*%s); return ok }()", recv, f.Oneof.GoName, g.QualifiedGoIdent(f.GoIdent))
	}
	if f.Desc.Kind() == protoreflect.MessageKind || f.Desc.Kind() == protoreflect.GroupKind {
		return fmt.Sprintf("%s.Get%s() != nil", recv, f.GoName)
	}
	if f.Desc.HasPresence() {
		return fmt.Sprintf("%s.%s != nil", recv, f.GoName)
	}
	return nonZeroExpr(recv+".Get"+f.GoName+"()", f.Desc.Kind())
}

func (openAccessor) HasOneof(recv string, o *protogen.Oneof) string {
	return fmt.Sprintf("%s.Get%s() != nil", recv, o.GoName)
}

func (openAccessor) HasOneofMember(g *protogen.GeneratedFile, recv string, f *protogen.Field) string {
	return fmt.Sprintf("func() bool { _, ok := %s.Get%s().(*%s); return ok }()", recv, f.Oneof.GoName, g.QualifiedGoIdent(f.GoIdent))
}

func nonZeroExpr(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return expr
	case protoreflect.StringKind:
		return expr + ` != ""`
	case protoreflect.BytesKind:
		return "len(" + expr + ") > 0"
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return expr + " != nil"
	default:
		return expr + " != 0"
	}
}
