package cpp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	cppIndentUnit      = "  "
	fileHashBytes      = 3
	gencodeVer         = 1
	cppRuntimeNS       = "::easyvalidate"
	cppPkgHeaderPath   = "easyvalidate/runtime.hpp"
	cppInlineBaseName  = "easyvalidate_runtime"
	cppFalseLit        = "false"
	cppTrueLit         = "true"
	cppNullLit         = "nullptr"
	cppZeroI64         = "INT64_C(0)"
	cppZeroU64         = "UINT64_C(0)"
	cppThisIdent       = "this"
	cppMsgParam        = "msg"
	protoSuffix        = ".proto"
	cppPBSuffix        = ".pb"
	cppValidatePBSuf   = ".validate.pb"
	cppSourceExt       = ".cc"
	wktTimestamp       = "google.protobuf.Timestamp"
	wktDuration        = "google.protobuf.Duration"
	wktAny             = "google.protobuf.Any"
	wktFieldMask       = "google.protobuf.FieldMask"
	wktEmpty           = "google.protobuf.Empty"
	wktStruct          = "google.protobuf.Struct"
	wktValue           = "google.protobuf.Value"
	wktListValue       = "google.protobuf.ListValue"
	wktBoolValue       = "google.protobuf.BoolValue"
	wktInt32Value      = "google.protobuf.Int32Value"
	wktInt64Value      = "google.protobuf.Int64Value"
	wktUInt32Value     = "google.protobuf.UInt32Value"
	wktUInt64Value     = "google.protobuf.UInt64Value"
	wktFloatValue      = "google.protobuf.FloatValue"
	wktDoubleValue     = "google.protobuf.DoubleValue"
	wktStringValue     = "google.protobuf.StringValue"
	wktBytesValue      = "google.protobuf.BytesValue"
	cppTypeBool        = "bool"
	cppTypeInt64       = "std::int64_t"
	cppTypeUint64      = "std::uint64_t"
	cppTypeDouble      = "double"
	cppTypeString      = "std::string"
	cppTypeNanoTime    = "::easyvalidate::NanoTime"
	celBinaryArgs      = 2
	celTernaryArgs     = 3
	decimalBase        = 10
	float32BitSize     = 32
	float64BitSize     = 64
	cppEmptyCodeConst  = "kCodeUnknown"
	cppCodeConstPrefix = "k"

	// Protobuf C++ compiler reserved names beyond standard C++20 keywords
	// (matching protobuf/src/google/protobuf/compiler/cpp/helpers.cc kKeywords).
	protobufCPPExtraKeywords = " NULL DOMAIN IN OUT TRUE FALSE OVERFLOW UNDERFLOW" +
		" INFINITY NAN descriptor default_instance final override" +
		" GetMetadata GetReflection SetCachedSize ByteSizeLong" +
		" InternalSerialize SerializeWithCachedSizes CopyFrom MergeFrom" +
		" Clear IsInitialized CheckTypeAndMergeFrom New Swap "
)

// ResolveCPPKeyword escapes name with a trailing "_" if it collides with a C++20
// keyword or a protobuf C++ compiler reserved identifier.
func ResolveCPPKeyword(name string) string {
	if name == "" {
		return ""
	}
	if codegen.IsKeyword(name, codegen.LangCPP) || strings.Contains(protobufCPPExtraKeywords, " "+name+" ") {
		return name + "_"
	}

	return name
}

// ProtoBasePath strips a trailing ".proto" suffix from a proto file path.
func ProtoBasePath(protoPath string) string {
	return strings.TrimSuffix(protoPath, protoSuffix)
}

// ProtoHeaderPath returns the protobuf C++ header include path (`<base>.pb.h`).
func ProtoHeaderPath(protoPath string) string {
	return ProtoBasePath(protoPath) + cppPBSuffix + codegen.DefaultCPPHeaderExt
}

// ValidateHeaderPath returns the generated validator header path respecting cppHeaderExt.
func ValidateHeaderPath(protoPath, cppHeaderExt string) string {
	ext := normalizeHeaderExt(cppHeaderExt)

	return ProtoBasePath(protoPath) + cppValidatePBSuf + ext
}

// ValidateSourcePath returns the generated validator implementation path (`<base>.validate.pb.cc`).
func ValidateSourcePath(protoPath string) string {
	return ProtoBasePath(protoPath) + cppValidatePBSuf + cppSourceExt
}

// InlineRuntimeHeaderPath returns `easyvalidate_runtime.h` or `easyvalidate_runtime.hpp`.
func InlineRuntimeHeaderPath(cppHeaderExt string) string {
	return cppInlineBaseName + normalizeHeaderExt(cppHeaderExt)
}

func normalizeHeaderExt(ext string) string {
	if ext == ".hpp" {
		return ".hpp"
	}

	return codegen.DefaultCPPHeaderExt
}

// PackageNamespaceParts splits a protobuf package name into keyword-escaped C++ namespace segments.
func PackageNamespaceParts(pkg string) []string {
	if pkg == "" {
		return nil
	}
	raw := strings.Split(pkg, ".")
	parts := make([]string, 0, len(raw))
	for _, seg := range raw {
		if seg == "" {
			continue
		}
		parts = append(parts, ResolveCPPKeyword(seg))
	}

	return parts
}

// PackageNamespace returns the C++ nested namespace path (e.g. "foo::bar::v1") or "" for empty package.
func PackageNamespace(pkg string) string {
	return strings.Join(PackageNamespaceParts(pkg), "::")
}

// QualifiedNamespacePrefix returns "::foo::bar::v1::" or "::" for empty package.
func QualifiedNamespacePrefix(pkg string) string {
	ns := PackageNamespace(pkg)
	if ns == "" {
		return "::"
	}

	return "::" + ns + "::"
}

// MessageLocalCPPName returns the protobuf C++ class name inside its package namespace
// (e.g. `Outer` for top-level, `Outer_Inner` for nested messages, matching protoc --cpp_out).
func MessageLocalCPPName(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return ""
	}
	parts := messageAncestryNames(md)
	if len(parts) == 1 {
		return ResolveCPPKeyword(parts[0])
	}

	return strings.Join(parts, "_")
}

// MessageQualifiedCPPName returns the globally qualified C++ type name (e.g. `::foo::bar::Outer_Inner`).
func MessageQualifiedCPPName(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return ""
	}
	pkg := string(md.ParentFile().Package())

	return QualifiedNamespacePrefix(pkg) + MessageLocalCPPName(md)
}

func messageAncestryNames(md protoreflect.MessageDescriptor) []string {
	var rev []string
	cur := md
	for cur != nil {
		rev = append(rev, string(cur.Name()))
		parentMsg, ok := cur.Parent().(protoreflect.MessageDescriptor)
		if !ok {
			break
		}
		cur = parentMsg
	}
	for left, right := 0, len(rev)-1; left < right; left, right = left+1, right-1 {
		rev[left], rev[right] = rev[right], rev[left]
	}

	return rev
}

// FieldName converts a protobuf field descriptor name into its protoc --cpp_out
// lowercased and keyword-escaped method identifier (e.g. `const` -> `const_`).
func FieldName(fd protoreflect.FieldDescriptor) string {
	lower := strings.ToLower(string(fd.Name()))

	return ResolveCPPKeyword(lower)
}

// HasFieldMethod returns the `has_<field>` method name for a field with presence.
func HasFieldMethod(fd protoreflect.FieldDescriptor) string {
	return "has_" + FieldName(fd)
}

// OneofCaseMethod returns the `<oneof>_case` method name matching protoc --cpp_out.
func OneofCaseMethod(od protoreflect.OneofDescriptor) string {
	return strings.ToLower(string(od.Name())) + "_case"
}

// CodeConstName converts a machine-readable error code (e.g. `ORD_EMAIL_INVALID`)
// into an idiomatic C++ constant name (`kCodeOrdEmailInvalid`).
func CodeConstName(code string) string {
	goName := valir.GoConstName(code)
	if goName == "" {
		return cppEmptyCodeConst
	}

	return cppCodeConstPrefix + goName
}

// HeaderIncludeGuard derives a deterministic C++ header guard macro from a file path.
func HeaderIncludeGuard(relPath string) string {
	var out strings.Builder
	out.WriteString("EASYVALIDATE_GEN_")
	for idx := range len(relPath) {
		ch := relPath[idx]
		switch {
		case ch >= 'a' && ch <= 'z':
			out.WriteByte(ch - 'a' + 'A')
		case (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9'):
			out.WriteByte(ch)
		default:
			out.WriteByte('_')
		}
	}
	out.WriteByte('_')

	return out.String()
}

func cppStringViewLit(str string) string {
	return fmt.Sprintf("std::string_view(%s, %d)", codegen.FormatStringLiteral(str, codegen.LangCPP), len(str))
}

func cppBytesViewLit(raw []byte) string {
	return codegen.FormatBytesLiteral(raw, codegen.LangCPP)
}

func cppStringViewCSV(items []string) string {
	parts := make([]string, len(items))
	for idx, item := range items {
		parts[idx] = cppStringViewLit(item)
	}

	return strings.Join(parts, ", ")
}

func shortFileHash(path string) string {
	sum := sha256.Sum256([]byte(path))

	return hex.EncodeToString(sum[:fileHashBytes])
}

func isMsgOrGroup(kind protoreflect.Kind) bool {
	return kind == protoreflect.MessageKind || kind == protoreflect.GroupKind
}

func isWKTLeaf(msgName string) bool {
	switch msgName {
	case wktTimestamp, wktDuration, wktAny, wktFieldMask,
		wktEmpty, wktStruct, wktValue, wktListValue:
		return true
	default:
		return false
	}
}

func isWrapperMsgName(msgName string) bool {
	switch msgName {
	case wktBoolValue, wktInt32Value, wktInt64Value, wktUInt32Value, wktUInt64Value,
		wktFloatValue, wktDoubleValue, wktStringValue, wktBytesValue:
		return true
	default:
		return false
	}
}

func wrapperScalarKind(msgName string) protoreflect.Kind {
	kindByName := map[string]protoreflect.Kind{
		wktBoolValue:   protoreflect.BoolKind,
		wktInt32Value:  protoreflect.Int32Kind,
		wktInt64Value:  protoreflect.Int64Kind,
		wktUInt32Value: protoreflect.Uint32Kind,
		wktUInt64Value: protoreflect.Uint64Kind,
		wktFloatValue:  protoreflect.FloatKind,
		wktDoubleValue: protoreflect.DoubleKind,
		wktStringValue: protoreflect.StringKind,
		wktBytesValue:  protoreflect.BytesKind,
	}
	if kind, ok := kindByName[msgName]; ok {
		return kind
	}

	return protoreflect.MessageKind
}

func isSystemProtoPath(protoPath string) bool {
	return strings.HasPrefix(protoPath, "google/protobuf/") ||
		strings.HasPrefix(protoPath, "buf/validate/validate.proto") ||
		strings.HasPrefix(protoPath, "val/v1/") ||
		strings.HasPrefix(protoPath, "validate/validate.proto")
}
