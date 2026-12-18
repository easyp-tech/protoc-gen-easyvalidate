package typescript

import (
	"fmt"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

// TargetSDK abstracts TypeScript Protobuf SDK conventions (message type names,
// property naming, explicit presence, oneof discrimination, wrapper unwrapping,
// and well-known type access) so rule and CEL emission stay decoupled from a
// single generator (protobuf-es v2 today, ts-proto in the future).
type TargetSDK interface {
	Name() string
	ProtoFileSuffix() string
	FieldPropName(fd protoreflect.FieldDescriptor) string
	OneofPropName(od protoreflect.OneofDescriptor) string
	ReadField(recv string, fd protoreflect.FieldDescriptor) string
	HasField(recv string, fd protoreflect.FieldDescriptor) string
	HasOneof(recv string, od protoreflect.OneofDescriptor) string
	UnwrapWrapper(expr string, fd protoreflect.FieldDescriptor, inCollection bool) string
	WKTExpr(wktFullName, expr string) string
}

// ProtobufESv2SDK implements TargetSDK for @bufbuild/protobuf v2 (_pb.ts).
type ProtobufESv2SDK struct{}

// NewProtobufESv2SDK returns the @bufbuild/protobuf v2 TargetSDK implementation.
func NewProtobufESv2SDK() *ProtobufESv2SDK {
	return &ProtobufESv2SDK{}
}

// Name implements TargetSDK.
func (*ProtobufESv2SDK) Name() string { return codegen.DefaultTSTarget }

// ProtoFileSuffix implements TargetSDK.
func (*ProtobufESv2SDK) ProtoFileSuffix() string { return "_pb" }

// FieldPropName implements TargetSDK.
func (*ProtobufESv2SDK) FieldPropName(fd protoreflect.FieldDescriptor) string {
	camel := protoCamelCase(string(fd.Name()))
	if isRealOneofMember(fd) {
		return camel
	}

	return safeObjectProperty(camel)
}

// OneofPropName implements TargetSDK.
func (*ProtobufESv2SDK) OneofPropName(od protoreflect.OneofDescriptor) string {
	return safeObjectProperty(protoCamelCase(string(od.Name())))
}

// ReadField implements TargetSDK.
func (s *ProtobufESv2SDK) ReadField(recv string, fd protoreflect.FieldDescriptor) string {
	if isRealOneofMember(fd) {
		return recv + "." + s.OneofPropName(fd.ContainingOneof()) + ".value"
	}

	return recv + "." + s.FieldPropName(fd)
}

// HasField implements TargetSDK.
func (s *ProtobufESv2SDK) HasField(recv string, fd protoreflect.FieldDescriptor) string {
	if fd.IsMap() {
		return fmt.Sprintf("Object.keys(%s.%s).length > 0", recv, s.FieldPropName(fd))
	}
	if fd.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("%s.%s.length > 0", recv, s.FieldPropName(fd))
	}
	if isRealOneofMember(fd) {
		return fmt.Sprintf("%s.%s.case === %s",
			recv, s.OneofPropName(fd.ContainingOneof()),
			codegen.FormatStringLiteral(s.FieldPropName(fd), codegen.LangTypeScript))
	}
	prop := s.FieldPropName(fd)
	if isMsgOrGroup(fd.Kind()) || isSyntheticOptional(fd) {
		return fmt.Sprintf("%s.%s !== undefined", recv, prop)
	}
	if fd.HasPresence() {
		return fmt.Sprintf("%s.hasOwnField(%s, %s)",
			tsRuntimeAlias, recv, codegen.FormatStringLiteral(prop, codegen.LangTypeScript))
	}

	return tsNonZeroExpr(recv+"."+prop, fd.Kind())
}

// HasOneof implements TargetSDK.
func (s *ProtobufESv2SDK) HasOneof(recv string, od protoreflect.OneofDescriptor) string {
	return fmt.Sprintf("%s.%s.case !== undefined", recv, s.OneofPropName(od))
}

// UnwrapWrapper implements TargetSDK.
// In @bufbuild/protobuf v2, singular non-oneof wrapper fields are unwrapped
// directly onto the message property (e.g. `val?: number | undefined`).
func (*ProtobufESv2SDK) UnwrapWrapper(expr string, fd protoreflect.FieldDescriptor, inCollection bool) string {
	if !inCollection && fd != nil && !fd.IsMap() && fd.Cardinality() != protoreflect.Repeated && !isRealOneofMember(fd) {
		return expr
	}

	return expr + ".value"
}

// WKTExpr implements TargetSDK for well-known type field extraction.
func (*ProtobufESv2SDK) WKTExpr(wktFullName, expr string) string {
	switch wktFullName {
	case wktTimestamp:
		return fmt.Sprintf("%s.timestampToNanos(%s)", tsRuntimeAlias, expr)
	case wktDuration:
		return fmt.Sprintf("%s.durationToNanos(%s)", tsRuntimeAlias, expr)
	case wktAny:
		return expr + ".typeUrl"
	case wktFieldMask:
		return expr + ".paths"
	default:
		return expr
	}
}

func isRealOneofMember(fd protoreflect.FieldDescriptor) bool {
	return fd != nil && fd.ContainingOneof() != nil && !fd.ContainingOneof().IsSynthetic()
}

func isSyntheticOptional(fd protoreflect.FieldDescriptor) bool {
	return fd != nil && fd.ContainingOneof() != nil && fd.ContainingOneof().IsSynthetic()
}

func tsNonZeroExpr(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return expr
	case protoreflect.StringKind:
		return expr + ` !== ""`
	case protoreflect.BytesKind:
		return expr + ".length > 0"
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return expr + " !== undefined"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return expr + " !== 0n"
	default:
		return expr + " !== 0"
	}
}

func tsZeroLiteral(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return "false"
	case protoreflect.StringKind:
		return `""`
	case protoreflect.BytesKind:
		return "new Uint8Array(0)"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "0n"
	default:
		return "0"
	}
}
