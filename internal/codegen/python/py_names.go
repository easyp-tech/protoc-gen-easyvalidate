package python

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"path"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	pyIndentUnit      = "    "
	pyPackageRuntime  = "easyp_validate_runtime"
	pyInlineRuntime   = "_easyvalidate_runtime"
	hashPrefixBytes   = 3
	decimalBase       = 10
	float64BitSize    = 64
	nanosPerSecondInt = 1_000_000_000
	pyImportWrapLimit = 88
	pyGencodeVersion  = 1
	pyTrueLiteral     = "True"
	pyFalseLiteral    = "False"
	pyNoneLiteral     = "None"
	mapEntryFieldCnt  = 2
	celBinaryArgs     = 2
	celTernaryArgs    = 3
)

func protoBasePath(protoPath string) string {
	trimmed := protoPath
	switch {
	case strings.HasSuffix(trimmed, ".proto"):
		trimmed = strings.TrimSuffix(trimmed, ".proto")
	case strings.HasSuffix(trimmed, ".protodevel"):
		trimmed = strings.TrimSuffix(trimmed, ".protodevel")
	}

	return strings.ReplaceAll(trimmed, "-", "_")
}

func pyValidatePath(protoPath string) string {
	return protoBasePath(protoPath) + "_validate.py"
}

func pyStubPath(protoPath string) string {
	return protoBasePath(protoPath) + "_validate.pyi"
}

func pyModuleImport(basePath, suffix, alias string) string {
	dir := path.Dir(basePath)
	modName := path.Base(basePath) + suffix
	if dir == "." || dir == "" {
		return fmt.Sprintf("import %s as %s", modName, alias)
	}
	pkgPath := strings.ReplaceAll(dir, "/", ".")

	return fmt.Sprintf("from %s import %s as %s", pkgPath, modName, alias)
}

func pyPb2ImportStmt(protoPath string) string {
	return pyModuleImport(protoBasePath(protoPath), "_pb2", "_pb2")
}

func pyExtValidateModuleName(protoPath string) string {
	return strings.ReplaceAll(protoBasePath(protoPath), "/", ".") + "_validate"
}

func pyMessageQualName(msg *valir.Message) string {
	parts := []string{msg.ProtoName}
	for parent := msg.Parent; parent != nil; parent = parent.Parent {
		parts = append(parts, parent.ProtoName)
	}
	for left, right := 0, len(parts)-1; left < right; left, right = left+1, right-1 {
		parts[left], parts[right] = parts[right], parts[left]
	}

	return strings.Join(parts, ".")
}

func pyFieldAccess(recv, fieldName string) string {
	if codegen.IsKeyword(fieldName, codegen.LangPython) {
		return fmt.Sprintf("getattr(%s, %s)", recv, pyStringLit(fieldName))
	}

	return recv + "." + fieldName
}

func pyCodeConstName(code string) string {
	return "CODE_" + codegen.ToScreamingSnake(code)
}

func assignMessageSlugs(file *valir.File) map[string]string {
	slugs := make(map[string]string)
	used := make(map[string]int)

	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		base := codegen.ToSnake(msg.Name)
		if base == "" {
			base = "message"
		}
		if codegen.IsKeyword(base, codegen.LangPython) {
			base += "_"
		}
		slug := base
		if count := used[base]; count > 0 {
			slug = fmt.Sprintf("%s_%d", base, count+1)
		}
		used[base]++
		slugs[msg.FullName] = slug
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range file.Messages {
		walk(msg)
	}

	return slugs
}

func shortFileHash(filePath string) string {
	sum := sha256.Sum256([]byte(filePath))

	return hex.EncodeToString(sum[:hashPrefixBytes])
}

func pyStringLit(value string) string {
	return codegen.FormatStringLiteral(value, codegen.LangPython)
}

func pyBytesLit(raw []byte) string {
	return codegen.FormatBytesLiteral(raw, codegen.LangPython)
}

func pyBoolLit(val bool) string {
	if val {
		return pyTrueLiteral
	}

	return pyFalseLiteral
}

func pyFloatLit(val float64) string {
	switch {
	case math.IsNaN(val):
		return `float("nan")`
	case math.IsInf(val, 1):
		return `float("inf")`
	case math.IsInf(val, -1):
		return `float("-inf")`
	default:
		return strconv.FormatFloat(val, 'g', -1, float64BitSize)
	}
}

func pyNumericLit[T valir.NumericType](val T) string {
	switch typed := any(val).(type) {
	case float32:
		return pyFloatLit(float64(typed))
	case float64:
		return pyFloatLit(typed)
	case int32:
		return strconv.FormatInt(int64(typed), decimalBase)
	case int64:
		return strconv.FormatInt(typed, decimalBase)
	case uint32:
		return strconv.FormatUint(uint64(typed), decimalBase)
	case uint64:
		return strconv.FormatUint(typed, decimalBase)
	default:
		return fmt.Sprint(val)
	}
}

func pyNumericLits[T valir.NumericType](vals []T) []string {
	out := make([]string, len(vals))
	for idx, val := range vals {
		out[idx] = pyNumericLit(val)
	}

	return out
}

func pyTimestampNanosLit(ts time.Time) string {
	sec := big.NewInt(ts.Unix())
	nanos := big.NewInt(int64(ts.Nanosecond()))
	total := new(big.Int).Mul(sec, big.NewInt(nanosPerSecondInt))
	total.Add(total, nanos)

	return total.String()
}

func pyDurationNanosLit(dur time.Duration) string {
	return strconv.FormatInt(int64(dur), decimalBase)
}

func pyDurationNanosList(durs []time.Duration) []string {
	out := make([]string, len(durs))
	for idx, dur := range durs {
		out[idx] = pyDurationNanosLit(dur)
	}

	return out
}

func pyQuotedList(items []string) []string {
	out := make([]string, len(items))
	for idx, item := range items {
		out[idx] = pyStringLit(item)
	}

	return out
}

func pyTupleLit(items []string) string {
	if len(items) == 0 {
		return "()"
	}
	if len(items) == 1 {
		return "(" + items[0] + ",)"
	}

	return "(" + strings.Join(items, ", ") + ")"
}

func pySetLit(items []string) string {
	if len(items) == 0 {
		return "()"
	}
	if len(items) == 1 {
		return "(" + items[0] + ",)"
	}

	return "{" + strings.Join(items, ", ") + "}"
}

func pyRegexFlagsExpr(translated codegen.TranslatedRegex) string {
	var flags []string
	if translated.IgnoreCase {
		flags = append(flags, "re.IGNORECASE")
	}
	if translated.Multiline {
		flags = append(flags, "re.MULTILINE")
	}
	if translated.DotAll {
		flags = append(flags, "re.DOTALL")
	}
	if len(flags) == 0 {
		return ""
	}

	return ", " + strings.Join(flags, " | ")
}

func pyNonZeroExpr(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return expr
	case protoreflect.StringKind:
		return expr + ` != ""`
	case protoreflect.BytesKind:
		return "len(" + expr + ") > 0"
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return expr + " is not None"
	default:
		return expr + " != 0"
	}
}

func pyFieldPresenceExpr(recv string, fld *valir.Field) string {
	switch {
	case fld.IsMap || fld.Cardinality == protoreflect.Repeated:
		return "len(" + pyFieldAccess(recv, fld.Name) + ") > 0"
	case fld.OneofName != "":
		return fmt.Sprintf("%s.WhichOneof(%s) == %s", recv, pyStringLit(fld.OneofName), pyStringLit(fld.Name))
	case fld.HasPresence:
		return fmt.Sprintf("%s.HasField(%s)", recv, pyStringLit(fld.Name))
	default:
		return pyNonZeroExpr(pyFieldAccess(recv, fld.Name), fld.Kind)
	}
}

func pyFieldAbsentExpr(recv string, fld *valir.Field) string {
	switch {
	case fld.IsMap || fld.Cardinality == protoreflect.Repeated:
		return "len(" + pyFieldAccess(recv, fld.Name) + ") == 0"
	case fld.OneofName != "":
		return fmt.Sprintf("%s.WhichOneof(%s) != %s", recv, pyStringLit(fld.OneofName), pyStringLit(fld.Name))
	case fld.HasPresence:
		return fmt.Sprintf("not %s.HasField(%s)", recv, pyStringLit(fld.Name))
	default:
		return pyZeroExpr(pyFieldAccess(recv, fld.Name), fld.Kind)
	}
}

func pyZeroExpr(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return "not " + expr
	case protoreflect.StringKind:
		return expr + ` == ""`
	case protoreflect.BytesKind:
		return "len(" + expr + ") == 0"
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return expr + " is None"
	default:
		return expr + " == 0"
	}
}

func isWrapperMessage(fullName string) (protoreflect.Kind, bool) {
	wrapperKinds := map[string]protoreflect.Kind{
		"google.protobuf.DoubleValue": protoreflect.DoubleKind,
		"google.protobuf.FloatValue":  protoreflect.FloatKind,
		"google.protobuf.Int64Value":  protoreflect.Int64Kind,
		"google.protobuf.UInt64Value": protoreflect.Uint64Kind,
		"google.protobuf.Int32Value":  protoreflect.Int32Kind,
		"google.protobuf.UInt32Value": protoreflect.Uint32Kind,
		"google.protobuf.BoolValue":   protoreflect.BoolKind,
		"google.protobuf.StringValue": protoreflect.StringKind,
		"google.protobuf.BytesValue":  protoreflect.BytesKind,
	}
	kind, ok := wrapperKinds[fullName]

	return kind, ok
}
