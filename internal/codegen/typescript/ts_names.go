package typescript

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

const (
	fileHashBytes    = 3
	protoFileSuffix  = ".proto"
	validateTSSuffix = "_validate.ts"
	tsExt            = ".ts"
	tsRuntimePkg     = "@easyp-tech/validate-runtime"
	tsRuntimeAlias   = "_ev"
	tsCodeConstPref  = "CODE_"
	tsEmptyCodeConst = "CODE_UNKNOWN"
	tsUndefinedLit   = "undefined"

	wktTimestamp   = "google.protobuf.Timestamp"
	wktDuration    = "google.protobuf.Duration"
	wktAny         = "google.protobuf.Any"
	wktFieldMask   = "google.protobuf.FieldMask"
	wktEmpty       = "google.protobuf.Empty"
	wktStruct      = "google.protobuf.Struct"
	wktValue       = "google.protobuf.Value"
	wktListValue   = "google.protobuf.ListValue"
	wktBoolValue   = "google.protobuf.BoolValue"
	wktInt32Value  = "google.protobuf.Int32Value"
	wktInt64Value  = "google.protobuf.Int64Value"
	wktUInt32Value = "google.protobuf.UInt32Value"
	wktUInt64Value = "google.protobuf.UInt64Value"
	wktFloatValue  = "google.protobuf.FloatValue"
	wktDoubleValue = "google.protobuf.DoubleValue"
	wktStringValue = "google.protobuf.StringValue"
	wktBytesValue  = "google.protobuf.BytesValue"

	fnIsEmail    = "isEmail"
	fnIsHostname = "isHostname"
	fnIsURI      = "isUri"
	fnIsURIRef   = "isUriRef"

	// Space-delimited reserved identifiers escaped with "$" by @bufbuild/protoplugin.
	bufReservedIdentifiers = " break case catch class const continue debugger default delete do else" +
		" export extends false finally for function if import in instanceof new null return super" +
		" switch this throw true try typeof var void while with yield enum implements interface" +
		" let package private protected public static Object bigint number boolean string object" +
		" globalThis Uint8Array Partial "

	// Space-delimited JS Object properties escaped with "$" by @bufbuild/protobuf.
	bufReservedObjectProps = " constructor toString toJSON valueOf "
)

// protoCamelCase converts a snake_case proto name into lowerCamelCase matching
// @bufbuild/protobuf's protoCamelCase algorithm character-for-character.
func protoCamelCase(snake string) string {
	var buf strings.Builder
	buf.Grow(len(snake))
	capNext := false
	for idx := range len(snake) {
		ch := snake[idx]
		switch {
		case ch == '_':
			capNext = true
		case ch >= '0' && ch <= '9':
			buf.WriteByte(ch)
			capNext = false
		default:
			if capNext && ch >= 'a' && ch <= 'z' {
				ch -= 'a' - 'A'
			}
			capNext = false
			buf.WriteByte(ch)
		}
	}

	return buf.String()
}

// safeObjectProperty escapes ECMAScript built-in object property names with "$",
// matching @bufbuild/protobuf's safeObjectProperty.
func safeObjectProperty(name string) string {
	if name == "" {
		return ""
	}
	if strings.Contains(bufReservedObjectProps, " "+name+" ") {
		return name + "$"
	}

	return name
}

// safeTSIdentifier escapes ECMAScript/TypeScript identifiers with "$",
// matching @bufbuild/protoplugin's safeIdentifier.
func safeTSIdentifier(name string) string {
	if name == "" {
		return ""
	}
	if strings.Contains(bufReservedIdentifiers, " "+name+" ") {
		return name + "$"
	}

	return name
}

// FileShapeNames computes the exported TypeScript shape name for every message
// and enum in fd, resolving collisions identically to @bufbuild/protoplugin's
// generatedShapeName / allNames algorithm.
func FileShapeNames(fd protoreflect.FileDescriptor) map[string]string {
	if fd == nil {
		return nil
	}
	pkg := string(fd.Package())
	taken := make(map[string]struct{})
	out := make(map[string]string)

	var walkMsgs func(msgs protoreflect.MessageDescriptors)
	walkMsgs = func(msgs protoreflect.MessageDescriptors) {
		for idx := range msgs.Len() {
			md := msgs.Get(idx)
			if md.IsMapEntry() {
				continue
			}
			fullName := string(md.FullName())
			base := protoTypeIdentifier(pkg, fullName)
			name := claimUniqueShapeName(base, taken)
			out[fullName] = name

			walkMsgs(md.Messages())
			claimNestedEnumShapes(pkg, md.Enums(), taken, out)
		}
	}

	walkMsgs(fd.Messages())
	claimNestedEnumShapes(pkg, fd.Enums(), taken, out)

	return out
}

func claimNestedEnumShapes(
	pkg string,
	enums protoreflect.EnumDescriptors,
	taken map[string]struct{},
	out map[string]string,
) {
	for idx := range enums.Len() {
		ed := enums.Get(idx)
		fullName := string(ed.FullName())
		base := protoTypeIdentifier(pkg, fullName)
		out[fullName] = claimUniqueShapeName(base, taken)
	}
}

func protoTypeIdentifier(pkg, fullName string) string {
	trimmed := fullName
	if pkg != "" && strings.HasPrefix(fullName, pkg+".") {
		trimmed = fullName[len(pkg)+1:]
	}

	return strings.ReplaceAll(trimmed, ".", "_")
}

func claimUniqueShapeName(base string, taken map[string]struct{}) string {
	for attempt := 0; ; attempt++ {
		var salt string
		switch attempt {
		case 0:
			salt = ""
		case 1:
			salt = "$"
		default:
			salt = "$" + strconv.Itoa(attempt-1)
		}
		cand := safeTSIdentifier(base + salt)
		if _, exists := taken[cand]; !exists {
			taken[cand] = struct{}{}

			return cand
		}
	}
}

func validateOutputPath(protoPath string) string {
	return strings.TrimSuffix(protoPath, protoFileSuffix) + validateTSSuffix
}

func pbRelPath(protoPath, pbSuffix string) string {
	return strings.TrimSuffix(protoPath, protoFileSuffix) + pbSuffix + tsExt
}

func relativeImportPath(fromProtoPath, targetTSPath, importExt string) string {
	fromDir := path.Dir(fromProtoPath)
	rel := posixRel(fromDir, targetTSPath)
	rel = strings.TrimSuffix(rel, tsExt) + importExt
	if !strings.HasPrefix(rel, "./") && !strings.HasPrefix(rel, "../") {
		rel = "./" + rel
	}

	return rel
}

func posixRel(fromDir, targetPath string) string {
	cleanFrom := path.Clean(fromDir)
	cleanTarget := path.Clean(targetPath)
	if cleanFrom == "." || cleanFrom == "" {
		return cleanTarget
	}
	fromParts := strings.Split(cleanFrom, "/")
	targetParts := strings.Split(cleanTarget, "/")

	common := 0
	for common < len(fromParts) && common < len(targetParts) && fromParts[common] == targetParts[common] {
		common++
	}

	upCount := len(fromParts) - common
	segments := make([]string, 0, upCount+len(targetParts)-common)
	for range upCount {
		segments = append(segments, "..")
	}
	segments = append(segments, targetParts[common:]...)

	return strings.Join(segments, "/")
}

func tsCodeConstName(code string) string {
	scream := codegen.ToScreamingSnake(code)
	if scream == "" {
		return tsEmptyCodeConst
	}

	return tsCodeConstPref + scream
}

func shortFileHash(protoPath string) string {
	sum := sha256.Sum256([]byte(protoPath))

	return hex.EncodeToString(sum[:fileHashBytes])
}
