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
	ReadField(recv string, field *protogen.Field) string
	HasField(gen *protogen.GeneratedFile, recv string, field *protogen.Field) string
	HasOneof(recv string, oneof *protogen.Oneof) string
	HasOneofMember(gen *protogen.GeneratedFile, recv string, field *protogen.Field) string
}

// resolveAPILevel determines the effective Go protobuf API level for a file.
func resolveAPILevel(file *protogen.File, opt codegen.APILevel) codegen.APILevel {
	if opt != codegen.APILevelAuto {
		return opt
	}
	gf := extractGoFeatures(file)
	if gf == nil {
		return codegen.APILevelOpen
	}
	switch gf.GetApiLevel() {
	case gofeaturespb.GoFeatures_API_LEVEL_UNSPECIFIED, gofeaturespb.GoFeatures_API_OPEN:
		return codegen.APILevelOpen
	case gofeaturespb.GoFeatures_API_OPAQUE:
		return codegen.APILevelOpaque
	case gofeaturespb.GoFeatures_API_HYBRID:
		return codegen.APILevelHybrid
	}

	return codegen.APILevelOpen
}

func extractGoFeatures(file *protogen.File) *gofeaturespb.GoFeatures {
	if file == nil || file.Proto == nil {
		return nil
	}
	features := file.Proto.GetOptions().GetFeatures()
	if features == nil || !proto.HasExtension(features, gofeaturespb.E_Go) {
		return nil
	}
	gf, _ := proto.GetExtension(features, gofeaturespb.E_Go).(*gofeaturespb.GoFeatures)

	return gf
}

func newGoAccessor(level codegen.APILevel) GoAccessor {
	if level == codegen.APILevelOpaque || level == codegen.APILevelHybrid {
		return opaqueAccessor{}
	}

	return openAccessor{}
}

type opaqueAccessor struct{}

func (opaqueAccessor) IsOpaqueOrHybrid() bool { return true }

func (opaqueAccessor) ReadField(recv string, field *protogen.Field) string {
	return fmt.Sprintf("%s.Get%s()", recv, field.GoName)
}

func (opaqueAccessor) HasField(_ *protogen.GeneratedFile, recv string, field *protogen.Field) string {
	if field.Desc.IsMap() || field.Desc.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("len(%s.Get%s()) > 0", recv, field.GoName)
	}
	if field.Desc.HasPresence() {
		return fmt.Sprintf("%s.Has%s()", recv, field.GoName)
	}

	return nonZeroExpr(recv+".Get"+field.GoName+"()", field.Desc.Kind())
}

func (opaqueAccessor) HasOneof(recv string, oneof *protogen.Oneof) string {
	return fmt.Sprintf("%s.Has%s()", recv, oneof.GoName)
}

func (opaqueAccessor) HasOneofMember(_ *protogen.GeneratedFile, recv string, field *protogen.Field) string {
	return fmt.Sprintf("%s.Has%s()", recv, field.GoName)
}

type openAccessor struct{}

func (openAccessor) IsOpaqueOrHybrid() bool { return false }

func (openAccessor) ReadField(recv string, field *protogen.Field) string {
	return fmt.Sprintf("%s.Get%s()", recv, field.GoName)
}

func (openAccessor) HasField(gen *protogen.GeneratedFile, recv string, field *protogen.Field) string {
	if field.Desc.IsMap() || field.Desc.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("len(%s.Get%s()) > 0", recv, field.GoName)
	}
	if field.Oneof != nil && !field.Oneof.Desc.IsSynthetic() {
		return fmt.Sprintf(
			"func() bool { _, ok := %s.Get%s().(*%s); return ok }()",
			recv, field.Oneof.GoName, gen.QualifiedGoIdent(field.GoIdent),
		)
	}
	if field.Desc.Kind() == protoreflect.MessageKind || field.Desc.Kind() == protoreflect.GroupKind {
		return fmt.Sprintf("%s.Get%s() != nil", recv, field.GoName)
	}
	if field.Desc.HasPresence() {
		return fmt.Sprintf("%s.%s != nil", recv, field.GoName)
	}

	return nonZeroExpr(recv+".Get"+field.GoName+"()", field.Desc.Kind())
}

func (openAccessor) HasOneof(recv string, oneof *protogen.Oneof) string {
	return fmt.Sprintf("%s.Get%s() != nil", recv, oneof.GoName)
}

func (openAccessor) HasOneofMember(gen *protogen.GeneratedFile, recv string, field *protogen.Field) string {
	return fmt.Sprintf("func() bool { _, ok := %s.Get%s().(*%s); return ok }()", recv, field.Oneof.GoName, gen.QualifiedGoIdent(field.GoIdent))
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
