// Package jvm implements AOT Java and Kotlin validator code generation for protoc-gen-easyvalidate.
package jvm

import (
	"fmt"
	"path"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	rtPkg           = "tech.easyp.validate.runtime"
	rtKotlinPkg     = "tech.easyp.validate.runtime.kotlin"
	rtState         = rtPkg + ".ValidationState"
	rtOptions       = rtPkg + ".ValidateOptions"
	rtFormats       = rtPkg + ".FormatValidators"
	rtGencodeVer    = rtPkg + ".GencodeVersion"
	rtKotlinBuilder = rtKotlinPkg + ".ValidateOptionsBuilder"
	rtKotlinDslFn   = rtKotlinPkg + ".validateOptions"
	pbByteString    = "com.google.protobuf.ByteString"
	javaPattern     = "java.util.regex.Pattern"
	javaInstant     = "java.time.Instant"
	javaDuration    = "java.time.Duration"
	javaObjects     = "java.util.Objects"
	javaList        = "java.util.List"
	javaMap         = "java.util.Map"
	javaArrays      = "java.util.Arrays"
	jvmStringType   = "String"
	jvmNullLit      = "null"
	jvmFalseLit     = "false"
	wktInt32Value   = "google.protobuf.Int32Value"
	wktUInt32Value  = "google.protobuf.UInt32Value"
	wktFloatValue   = "google.protobuf.FloatValue"
)

func javaPackage(fd protoreflect.FileDescriptor) string {
	if fd == nil {
		return ""
	}
	if opts, ok := fd.Options().(*descriptorpb.FileOptions); ok && opts != nil {
		if jpkg := opts.GetJavaPackage(); jpkg != "" {
			return jpkg
		}
	}

	return string(fd.Package())
}

func javaMultipleFiles(fd protoreflect.FileDescriptor) bool {
	if fd == nil {
		return false
	}
	if opts, ok := fd.Options().(*descriptorpb.FileOptions); ok && opts != nil {
		return opts.GetJavaMultipleFiles()
	}

	return false
}

func javaOuterClassname(fd protoreflect.FileDescriptor) string {
	if fd == nil {
		return ""
	}
	if opts, ok := fd.Options().(*descriptorpb.FileOptions); ok && opts != nil {
		if explicit := opts.GetJavaOuterClassname(); explicit != "" {
			return explicit
		}
	}
	base := stripProtoExt(path.Base(fd.Path()))
	className := protoCamelCase(base)
	if hasOuterClassNameConflict(fd, className) {
		return className + "OuterClass"
	}

	return className
}

func stripProtoExt(filename string) string {
	if trimmed, ok := strings.CutSuffix(filename, ".proto"); ok {
		return trimmed
	}
	if trimmed, ok := strings.CutSuffix(filename, ".protodevel"); ok {
		return trimmed
	}

	return filename
}

// protoCamelCase matches google/protobuf/compiler/java/helpers.cc UnderscoresToCamelCaseImpl(..., true).
func protoCamelCase(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	capNext := true
	for idx := range len(input) {
		ch := input[idx]
		outByte, nextCap, emit := transformCamelChar(ch, capNext)
		if emit {
			out.WriteByte(outByte)
		}
		capNext = nextCap
	}

	return out.String()
}

func transformCamelChar(ch byte, capNext bool) (byte, bool, bool) {
	if ch >= 'a' && ch <= 'z' {
		if capNext {
			return ch - 'a' + 'A', false, true
		}

		return ch, false, true
	}
	if ch >= 'A' && ch <= 'Z' {
		return ch, false, true
	}
	if ch >= '0' && ch <= '9' {
		return ch, true, true
	}

	return 0, true, false
}

func hasOuterClassNameConflict(fd protoreflect.FileDescriptor, candidate string) bool {
	if hasEnumNameConflict(fd.Enums(), candidate) || hasServiceNameConflict(fd.Services(), candidate) {
		return true
	}

	return hasMessageNameConflict(fd.Messages(), candidate)
}

func hasEnumNameConflict(enums protoreflect.EnumDescriptors, candidate string) bool {
	for idx := range enums.Len() {
		if string(enums.Get(idx).Name()) == candidate {
			return true
		}
	}

	return false
}

func hasServiceNameConflict(svcs protoreflect.ServiceDescriptors, candidate string) bool {
	for idx := range svcs.Len() {
		if string(svcs.Get(idx).Name()) == candidate {
			return true
		}
	}

	return false
}

func hasMessageNameConflict(msgs protoreflect.MessageDescriptors, candidate string) bool {
	for idx := range msgs.Len() {
		md := msgs.Get(idx)
		if string(md.Name()) == candidate {
			return true
		}
		if hasEnumNameConflict(md.Enums(), candidate) || hasMessageNameConflict(md.Messages(), candidate) {
			return true
		}
	}

	return false
}

func javaFieldCamelName(fd protoreflect.FieldDescriptor) string {
	raw := string(fd.Name())
	if fd.Kind() == protoreflect.GroupKind && fd.Message() != nil {
		msgName := string(fd.Message().Name())
		if strings.EqualFold(raw, msgName) {
			raw = msgName
		}
	}
	camel := protoCamelCase(raw)
	if isJavaForbiddenFieldName(camel) {
		return camel + "_"
	}

	return camel
}

func javaOneofCamelName(od protoreflect.OneofDescriptor) string {
	camel := protoCamelCase(string(od.Name()))
	if isJavaForbiddenFieldName(camel) {
		return camel + "_"
	}

	return camel
}

func isJavaForbiddenFieldName(camel string) bool {
	return camel == "Class" || camel == "SerializedSize" || camel == "CachedSize"
}

func isEnumClosed(fd protoreflect.FieldDescriptor) bool {
	return fd != nil && fd.Enum() != nil && fd.Enum().IsClosed()
}

func javaMessageFQN(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return ""
	}
	parts := descriptorNestedChain(md)

	return formatJavaTypeFQN(md.ParentFile(), parts)
}

func javaEnumFQN(ed protoreflect.EnumDescriptor) string {
	if ed == nil {
		return ""
	}
	parts := descriptorNestedChain(ed)

	return formatJavaTypeFQN(ed.ParentFile(), parts)
}

func descriptorNestedChain(desc protoreflect.Descriptor) []string {
	var rev []string
	cur := desc
	for cur != nil {
		if _, isFile := cur.(protoreflect.FileDescriptor); isFile {
			break
		}
		rev = append(rev, string(cur.Name()))
		cur = cur.Parent()
	}
	parts := make([]string, len(rev))
	for idx := range rev {
		parts[idx] = rev[len(rev)-1-idx]
	}

	return parts
}

func formatJavaTypeFQN(fd protoreflect.FileDescriptor, typeChain []string) string {
	var segs []string
	if pkg := javaPackage(fd); pkg != "" {
		segs = append(segs, pkg)
	}
	if !javaMultipleFiles(fd) {
		segs = append(segs, javaOuterClassname(fd))
	}
	segs = append(segs, typeChain...)

	return strings.Join(segs, ".")
}

func kotlinEscapeFQN(fqn string) string {
	if fqn == "" {
		return ""
	}
	parts := strings.Split(fqn, ".")
	for idx, seg := range parts {
		if codegen.IsKeyword(seg, codegen.LangKotlin) {
			parts[idx] = "`" + seg + "`"
		}
	}

	return strings.Join(parts, ".")
}

func (em *jvmEmitter) typeFQN(md protoreflect.MessageDescriptor) string {
	fqn := javaMessageFQN(md)
	if em.isKotlin {
		return kotlinEscapeFQN(fqn)
	}

	return fqn
}

func (em *jvmEmitter) enumFQN(ed protoreflect.EnumDescriptor) string {
	fqn := javaEnumFQN(ed)
	if em.isKotlin {
		return kotlinEscapeFQN(fqn)
	}

	return fqn
}

func javaValidatorCallExpr(md protoreflect.MessageDescriptor, valVar string) string {
	fd := md.ParentFile()
	pkg := javaPackage(fd)
	if !javaMultipleFiles(fd) {
		outer := javaOuterClassname(fd) + "Validators"
		if pkg != "" {
			return pkg + "." + outer + ".validateWithState(" + valVar + ", st)"
		}

		return outer + ".validateWithState(" + valVar + ", st)"
	}

	chain := descriptorNestedChain(md)
	validatorChain := make([]string, len(chain))
	for idx, name := range chain {
		validatorChain[idx] = name + "Validator"
	}
	target := strings.Join(validatorChain, ".")
	if pkg != "" {
		target = pkg + "." + target
	}

	return target + ".validateWithState(" + valVar + ", st)"
}

func kotlinValidatorCallExpr(md protoreflect.MessageDescriptor, valVar string) string {
	fd := md.ParentFile()
	pkg := javaPackage(fd)
	objName := javaOuterClassname(fd) + "ValidateSupport"
	if pkg != "" {
		return kotlinEscapeFQN(pkg) + "." + objName + ".validateWithState(" + valVar + ", st)"
	}

	return objName + ".validateWithState(" + valVar + ", st)"
}

func javaValidatorFilePath(fd protoreflect.FileDescriptor, topMsg *valir.Message) string {
	pkgPath := strings.ReplaceAll(javaPackage(fd), ".", "/")
	fileName := javaOuterClassname(fd) + "Validators.java"
	if javaMultipleFiles(fd) && topMsg != nil {
		fileName = topMsg.ProtoName + "Validator.java"
	}
	if pkgPath == "" {
		return fileName
	}

	return path.Join(pkgPath, fileName)
}

func kotlinValidatorFilePath(fd protoreflect.FileDescriptor) string {
	pkgPath := strings.ReplaceAll(javaPackage(fd), ".", "/")
	fileName := javaOuterClassname(fd) + "ValidateKt.kt"
	if pkgPath == "" {
		return fileName
	}

	return path.Join(pkgPath, fileName)
}

func jvmCodeConstName(code string) string {
	screaming := codegen.ToScreamingSnake(code)
	if screaming == "" {
		return "CODE_UNKNOWN"
	}

	return "CODE_" + screaming
}

func javaFieldReadExpr(recv string, fd protoreflect.FieldDescriptor) string {
	camel := javaFieldCamelName(fd)
	if fd.IsMap() {
		if fd.MapValue().Kind() == protoreflect.EnumKind && !isEnumClosed(fd.MapValue()) {
			return recv + ".get" + camel + "ValueMap()"
		}

		return recv + ".get" + camel + "Map()"
	}
	if fd.Cardinality() == protoreflect.Repeated {
		if fd.Kind() == protoreflect.EnumKind && !isEnumClosed(fd) {
			return recv + ".get" + camel + "ValueList()"
		}

		return recv + ".get" + camel + "List()"
	}
	if fd.Kind() == protoreflect.EnumKind {
		if isEnumClosed(fd) {
			return recv + ".get" + camel + "().getNumber()"
		}

		return recv + ".get" + camel + "Value()"
	}

	return recv + ".get" + camel + "()"
}

func javaHasFieldExpr(recv string, fd protoreflect.FieldDescriptor) string {
	camel := javaFieldCamelName(fd)
	if fd.IsMap() || fd.Cardinality() == protoreflect.Repeated {
		return recv + ".get" + camel + "Count() > 0"
	}
	if od := fd.ContainingOneof(); od != nil && !od.IsSynthetic() {
		return fmt.Sprintf("%s.get%sCase().getNumber() == %d", recv, javaOneofCamelName(od), fd.Number())
	}
	if fd.HasPresence() {
		return recv + ".has" + camel + "()"
	}

	return jvmNonZeroExpr(javaFieldReadExpr(recv, fd), fd.Kind())
}

func javaHasOneofExpr(recv string, od protoreflect.OneofDescriptor) string {
	return fmt.Sprintf("%s.get%sCase().getNumber() != 0", recv, javaOneofCamelName(od))
}

func jvmNonZeroExpr(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return expr
	case protoreflect.StringKind, protoreflect.BytesKind:
		return "!" + expr + ".isEmpty()"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return expr + " != 0L"
	case protoreflect.FloatKind:
		return expr + " != 0.0f"
	case protoreflect.DoubleKind:
		return expr + " != 0.0"
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return expr + " != null"
	default:
		return expr + " != 0"
	}
}

func jvmScalarTypeName(kind protoreflect.Kind, isKotlin bool) string {
	if isKotlin {
		return kotlinScalarTypeName(kind)
	}

	return javaScalarTypeName(kind)
}

func javaScalarTypeName(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return "boolean"
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.EnumKind:
		return "int"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "long"
	case protoreflect.FloatKind:
		return "float"
	case protoreflect.DoubleKind:
		return "double"
	case protoreflect.StringKind:
		return jvmStringType
	case protoreflect.BytesKind:
		return pbByteString
	default:
		return "Object"
	}
}

func kotlinScalarTypeName(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return "Boolean"
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.EnumKind:
		return "Int"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "Long"
	case protoreflect.FloatKind:
		return "Float"
	case protoreflect.DoubleKind:
		return "Double"
	case protoreflect.StringKind:
		return jvmStringType
	case protoreflect.BytesKind:
		return pbByteString
	default:
		return "Any"
	}
}

func javaBoxedTypeName(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return "Boolean"
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.EnumKind:
		return "Integer"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "Long"
	case protoreflect.FloatKind:
		return "Float"
	case protoreflect.DoubleKind:
		return "Double"
	case protoreflect.StringKind:
		return jvmStringType
	case protoreflect.BytesKind:
		return pbByteString
	default:
		return "Object"
	}
}

func isMsgOrGroup(kind protoreflect.Kind) bool {
	return kind == protoreflect.MessageKind || kind == protoreflect.GroupKind
}

func isWKTLeaf(fullName string) bool {
	switch fullName {
	case "google.protobuf.Timestamp",
		"google.protobuf.Duration",
		"google.protobuf.Any",
		"google.protobuf.FieldMask",
		"google.protobuf.Empty",
		"google.protobuf.Struct",
		"google.protobuf.Value",
		"google.protobuf.ListValue":
		return true
	default:
		return false
	}
}
