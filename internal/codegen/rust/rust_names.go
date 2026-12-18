package rust

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
)

const (
	fileHashBytes      = 3
	rustIndentUnit     = "    "
	gencodeVer         = 1
	rustPkgRuntimePath = "::easyvalidate_runtime"
	rustInlRuntimePath = "crate::easyvalidate_runtime"
	rustCodeConstPref  = "CODE_"
	rustEmptyCodeConst = "CODE_UNKNOWN"
	defaultEmptyPkg    = "_"
	validateRSSuffix   = ".validate.rs"
	rustSelfIdent      = "self"
	rustNoneExpr       = "::core::option::Option::None"
	rustThisIdent      = "this"
	rustZeroI64        = "0_i64"
	rustTypeBool       = "bool"
	rustTypeI64        = "i64"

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

	// Raw-escapable keywords matching prost-build/src/ident.rs exactly.
	prostRawKeywords = " as break const continue else enum false fn for if impl in let loop" +
		" match mod move mut pub ref return static struct trait true type unsafe use where while" +
		" dyn abstract become box do final macro override priv typeof unsized virtual yield" +
		" async await try gen "

	// Non-raw-escapable identifiers suffixed with "_" by prost-build/src/ident.rs.
	prostNonRawKeywords = " _ super self Self extern crate "
)

type heckWordMode uint8

const (
	heckModeBoundary heckWordMode = iota
	heckModeLower
	heckModeUpper
)

// SanitizeRustIdent escapes Rust keywords and leading digits identically to
// prost-build's `ident::sanitize_identifier`.
func SanitizeRustIdent(ident string) string {
	if ident == "" {
		return ""
	}
	if strings.Contains(prostRawKeywords, " "+ident+" ") {
		return "r#" + ident
	}
	if strings.Contains(prostNonRawKeywords, " "+ident+" ") {
		return ident + "_"
	}
	if first, ok := firstRune(ident); ok && unicode.IsDigit(first) {
		return "_" + ident
	}

	return ident
}

func firstRune(str string) (rune, bool) {
	for _, rn := range str {
		return rn, true
	}

	return 0, false
}

// ToProstSnake converts a protobuf identifier into a Rust snake_case identifier
// matching prost-build (`heck::ToSnakeCase` + `sanitize_identifier`) character-for-character.
func ToProstSnake(input string) string {
	words := splitHeckWords(input)
	if len(words) == 0 {
		return SanitizeRustIdent("")
	}
	var out strings.Builder
	for idx, word := range words {
		if idx > 0 {
			out.WriteByte('_')
		}
		writeHeckLower(&out, word)
	}

	return SanitizeRustIdent(out.String())
}

// ToProstUpperCamel converts a protobuf identifier into a Rust UpperCamelCase identifier
// matching prost-build (`heck::ToUpperCamelCase` + `sanitize_identifier`) character-for-character.
func ToProstUpperCamel(input string) string {
	words := splitHeckWords(input)
	if len(words) == 0 {
		return SanitizeRustIdent("")
	}
	var out strings.Builder
	for _, word := range words {
		writeHeckCapitalized(&out, word)
	}

	return SanitizeRustIdent(out.String())
}

// splitHeckWords implements heck 0.5.0's exact tri-state word segmentation algorithm.
func splitHeckWords(input string) []string {
	var words []string
	for _, chunk := range splitNonAlnum(input) {
		words = appendHeckChunkWords(words, chunk)
	}

	return words
}

func splitNonAlnum(input string) []string {
	var chunks []string
	start := -1
	for idx, rn := range input {
		if unicode.IsLetter(rn) || unicode.IsDigit(rn) {
			if start < 0 {
				start = idx
			}

			continue
		}
		if start >= 0 {
			chunks = append(chunks, input[start:idx])
			start = -1
		}
	}
	if start >= 0 {
		chunks = append(chunks, input[start:])
	}

	return chunks
}

type heckRunePos struct {
	byteIdx int
	rn      rune
}

func appendHeckChunkWords(words []string, chunk string) []string {
	chars := collectChunkRunes(chunk)
	if len(chars) == 0 {
		return words
	}

	initPos := 0
	mode := heckModeBoundary
	for idx := range chars {
		if idx+1 >= len(chars) {
			return append(words, chunk[initPos:])
		}
		cur, next := chars[idx], chars[idx+1]
		nextMode := advanceHeckMode(mode, cur.rn)
		splitAt, split := heckBoundaryAt(mode, nextMode, cur, next)
		if split {
			words = append(words, chunk[initPos:splitAt])
			initPos = splitAt
			mode = heckModeBoundary
		} else {
			mode = nextMode
		}
	}

	return words
}

func collectChunkRunes(chunk string) []heckRunePos {
	chars := make([]heckRunePos, 0, len(chunk))
	for idx, rn := range chunk {
		chars = append(chars, heckRunePos{byteIdx: idx, rn: rn})
	}

	return chars
}

func heckBoundaryAt(mode, nextMode heckWordMode, cur, next heckRunePos) (int, bool) {
	if nextMode == heckModeLower && unicode.IsUpper(next.rn) {
		return next.byteIdx, true
	}
	if mode == heckModeUpper && unicode.IsUpper(cur.rn) && unicode.IsLower(next.rn) {
		return cur.byteIdx, true
	}

	return 0, false
}

func advanceHeckMode(cur heckWordMode, rn rune) heckWordMode {
	switch {
	case unicode.IsLower(rn):
		return heckModeLower
	case unicode.IsUpper(rn):
		return heckModeUpper
	default:
		return cur
	}
}

func writeHeckLower(out *strings.Builder, word string) {
	runes := []rune(word)
	for idx, rn := range runes {
		if rn == 'Σ' && idx == len(runes)-1 {
			out.WriteRune('ς')
		} else {
			out.WriteRune(unicode.ToLower(rn))
		}
	}
}

func writeHeckCapitalized(out *strings.Builder, word string) {
	runes := []rune(word)
	if len(runes) == 0 {
		return
	}
	out.WriteRune(unicode.ToUpper(runes[0]))
	if len(runes) > 1 {
		writeHeckLower(out, string(runes[1:]))
	}
}

// PackageModuleParts converts a protobuf package name into prost-build's snake_case
// Rust module path components.
func PackageModuleParts(pkg string) []string {
	if pkg == "" {
		return nil
	}
	raw := strings.Split(pkg, ".")
	parts := make([]string, 0, len(raw))
	for _, seg := range raw {
		if seg == "" {
			continue
		}
		parts = append(parts, ToProstSnake(seg))
	}

	return parts
}

// PackageValidateFileName returns prost-compatible `<pkg>.validate.rs` (or `_.validate.rs`
// for the empty protobuf package).
func PackageValidateFileName(pkg string) string {
	parts := PackageModuleParts(pkg)
	if len(parts) == 0 {
		return defaultEmptyPkg + validateRSSuffix
	}

	return strings.Join(parts, ".") + validateRSSuffix
}

// MessageLocalRustPath returns the Rust type path of md relative to its own package module
// (e.g. `Outer` for top-level, `outer::Inner` for nested messages).
func MessageLocalRustPath(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return ""
	}
	parts := messageAncestryNames(md)
	if len(parts) == 1 {
		return ToProstUpperCamel(parts[0])
	}
	segs := make([]string, len(parts))
	for idx := range len(parts) - 1 {
		segs[idx] = ToProstSnake(parts[idx])
	}
	segs[len(parts)-1] = ToProstUpperCamel(parts[len(parts)-1])

	return strings.Join(segs, "::")
}

// MessageRustPathFromPackage resolves md's Rust type path relative to currentPkg,
// matching prost-build's `resolve_ident` module navigation rules.
func MessageRustPathFromPackage(currentPkg string, md protoreflect.MessageDescriptor) string {
	if md == nil {
		return ""
	}
	full := string(md.FullName())
	if wkt, ok := prostWKTPath(full); ok {
		return wkt
	}

	targetPkg := string(md.ParentFile().Package())
	local := MessageLocalRustPath(md)
	if targetPkg == currentPkg {
		return local
	}

	curParts := PackageModuleParts(currentPkg)
	tgtParts := PackageModuleParts(targetPkg)
	common := 0
	for common < len(curParts) && common < len(tgtParts) && curParts[common] == tgtParts[common] {
		common++
	}

	segs := make([]string, 0, (len(curParts)-common)+(len(tgtParts)-common)+1)
	for range len(curParts) - common {
		segs = append(segs, "super")
	}
	segs = append(segs, tgtParts[common:]...)
	segs = append(segs, local)

	return strings.Join(segs, "::")
}

func prostWKTPath(fullName string) (string, bool) {
	wktPaths := map[string]string{
		wktTimestamp:   "::prost_types::Timestamp",
		wktDuration:    "::prost_types::Duration",
		wktAny:         "::prost_types::Any",
		wktFieldMask:   "::prost_types::FieldMask",
		wktEmpty:       "()",
		wktBoolValue:   rustTypeBool,
		wktInt32Value:  "i32",
		wktInt64Value:  rustTypeI64,
		wktUInt32Value: "u32",
		wktUInt64Value: "u64",
		wktFloatValue:  "f32",
		wktDoubleValue: "f64",
		wktStringValue: "::prost::alloc::string::String",
		wktBytesValue:  "::prost::alloc::vec::Vec<u8>",
	}
	path, ok := wktPaths[fullName]

	return path, ok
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

// OneofEnumRustPath computes the Rust path of a real oneof enum relative to its package module,
// including prost-build's `OneOf` disambiguation suffix when colliding with nested messages/enums.
func OneofEnumRustPath(parentMD protoreflect.MessageDescriptor, od protoreflect.OneofDescriptor) string {
	ancestry := messageAncestryNames(parentMD)
	modSegs := make([]string, len(ancestry)+1)
	for idx, name := range ancestry {
		modSegs[idx] = ToProstSnake(name)
	}
	enumName := ToProstUpperCamel(string(od.Name()))
	if hasOneofTypeConflict(parentMD, enumName) {
		enumName += "OneOf"
	}
	modSegs[len(ancestry)] = enumName

	return strings.Join(modSegs, "::")
}

func hasOneofTypeConflict(parentMD protoreflect.MessageDescriptor, camelName string) bool {
	nestedMsgs := parentMD.Messages()
	for idx := range nestedMsgs.Len() {
		sub := nestedMsgs.Get(idx)
		if sub.IsMapEntry() {
			continue
		}
		if ToProstUpperCamel(string(sub.Name())) == camelName {
			return true
		}
	}
	nestedEnums := parentMD.Enums()
	for idx := range nestedEnums.Len() {
		if ToProstUpperCamel(string(nestedEnums.Get(idx).Name())) == camelName {
			return true
		}
	}

	return false
}

func prostFieldName(fd protoreflect.FieldDescriptor) string {
	return ToProstSnake(string(fd.Name()))
}

func prostOneofFieldName(od protoreflect.OneofDescriptor) string {
	return ToProstSnake(string(od.Name()))
}

func prostOneofVariantName(fd protoreflect.FieldDescriptor) string {
	return ToProstUpperCamel(string(fd.Name()))
}

func isRealOneofMember(fd protoreflect.FieldDescriptor) bool {
	od := fd.ContainingOneof()

	return od != nil && !od.IsSynthetic()
}

// isRustOptionField reports whether prost emits `Option<T>` for a non-repeated,
// non-map, non-oneof field descriptor across proto2, proto3, and editions.
func isRustOptionField(fd protoreflect.FieldDescriptor) bool {
	if fd.IsList() || fd.IsMap() || isRealOneofMember(fd) {
		return false
	}

	return fd.HasPresence() && fd.Cardinality() != protoreflect.Required
}

func rustCodeConstName(code string) string {
	scream := codegen.ToScreamingSnake(code)
	if scream == "" {
		return rustEmptyCodeConst
	}

	return rustCodeConstPref + scream
}

func rustQuote(str string) string {
	return codegen.FormatStringLiteral(str, codegen.LangRust)
}

func rustBytesLit(raw []byte) string {
	return codegen.FormatBytesLiteral(raw, codegen.LangRust)
}

func rustQuotedCSV(items []string) string {
	parts := make([]string, len(items))
	for idx, item := range items {
		parts[idx] = rustQuote(item)
	}

	return strings.Join(parts, ", ")
}

func shortPkgHash(key string) string {
	sum := sha256.Sum256([]byte(key))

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
