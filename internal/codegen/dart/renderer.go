package dart

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Renderer emits idiomatic, zero-reflection Dart validation files (*.validate.dart)
// targeting protoc-gen-dart (package:protobuf + package:fixnum).
type Renderer struct{}

// NewRenderer constructs the Dart codegen Renderer.
func NewRenderer() *Renderer { return &Renderer{} }

// Language implements codegen.Renderer.
func (*Renderer) Language() string { return codegen.LangDart }

// Render generates one *.validate.dart per eligible proto file, plus the embedded
// _easyvalidate_runtime.dart file once per request when runtime=inline.
func (r *Renderer) Render(ctx codegen.RenderContext, files []*valir.File) error {
	idx := buildRenderIndex(ctx, files)
	emittedAny := false

	for _, irFile := range files {
		if !shouldEmitFile(ctx, irFile) {
			continue
		}
		err := r.renderFile(ctx, irFile, idx)
		if err != nil {
			return err
		}
		emittedAny = true
	}

	if emittedAny && ctx.Options.Runtime == codegen.RuntimeInline {
		return emitInlineRuntime(ctx)
	}

	return nil
}

func emitInlineRuntime(ctx codegen.RenderContext) error {
	bundle, err := runtimeembed.DartBundle()
	if err != nil {
		return fmt.Errorf("load embedded dart runtime: %w", err)
	}
	for _, file := range bundle.Files {
		ctx.EmitFile(file.RelPath, string(file.Content))
	}

	return nil
}

func shouldEmitFile(ctx codegen.RenderContext, irFile *valir.File) bool {
	if len(irFile.Messages) == 0 {
		return false
	}
	if !ctx.Options.EmitEmpty && !fileHasAnyValidation(irFile) {
		return false
	}
	if ctx.Plugin != nil {
		for _, pf := range ctx.Plugin.Files {
			if pf.Desc.Path() == irFile.Path {
				return pf.Generate
			}
		}
	}

	return true
}

func fileHasAnyValidation(file *valir.File) bool {
	var walk func(msg *valir.Message) bool
	walk = func(msg *valir.Message) bool {
		if msg.HasValidation {
			return true
		}

		return slices.ContainsFunc(msg.Nested, walk)
	}

	return slices.ContainsFunc(file.Messages, walk)
}

type renderIndex struct {
	msgDescByFullName map[string]protoreflect.MessageDescriptor
	classByFullName   map[string]string
	fieldsByMsg       map[string]map[string]FieldNames
	oneofsByMsg       map[string]map[string]OneofNames
	irMsgByFullName   map[string]*valir.Message
	indexedFiles      map[string]bool
}

func buildRenderIndex(ctx codegen.RenderContext, files []*valir.File) *renderIndex {
	idx := &renderIndex{
		msgDescByFullName: make(map[string]protoreflect.MessageDescriptor),
		classByFullName:   make(map[string]string),
		fieldsByMsg:       make(map[string]map[string]FieldNames),
		oneofsByMsg:       make(map[string]map[string]OneofNames),
		irMsgByFullName:   make(map[string]*valir.Message),
		indexedFiles:      make(map[string]bool),
	}

	for _, fd := range ctx.FilesByPath {
		indexFileDescriptors(fd, idx)
	}
	for _, irFile := range files {
		if irFile.Descriptor != nil {
			indexFileDescriptors(irFile.Descriptor, idx)
		}
		indexIRMessages(irFile.Messages, idx.irMsgByFullName)
	}

	return idx
}

func indexFileDescriptors(fd protoreflect.FileDescriptor, idx *renderIndex) {
	if fd == nil || idx.indexedFiles[fd.Path()] {
		return
	}
	idx.indexedFiles[fd.Path()] = true

	meta := BuildFileMetadata(fd)
	if meta != nil {
		maps.Copy(idx.classByFullName, meta.ClassNames)
		maps.Copy(idx.fieldsByMsg, meta.Fields)
		maps.Copy(idx.oneofsByMsg, meta.Oneofs)
	}

	var walk func(msgs protoreflect.MessageDescriptors)
	walk = func(msgs protoreflect.MessageDescriptors) {
		for pos := range msgs.Len() {
			md := msgs.Get(pos)
			if md.IsMapEntry() {
				continue
			}
			idx.msgDescByFullName[string(md.FullName())] = md
			walk(md.Messages())
		}
	}
	walk(fd.Messages())
}

func indexIRMessages(msgs []*valir.Message, out map[string]*valir.Message) {
	for _, msg := range msgs {
		out[msg.FullName] = msg
		indexIRMessages(msg.Nested, out)
	}
}

type skipAsset struct {
	ID     string
	Fields []string
}

type bytesAsset struct {
	ID   string
	Data []byte
}

type int64Asset struct {
	ID   string
	Bits uint64
}

type bigIntAsset struct {
	ID    string
	Value string
}

type subValidatorImport struct {
	ProtoPath string
	FnName    string
	Alias     string
}

type translatedRegexAsset struct {
	ID         string
	Pattern    string
	IgnoreCase bool
	DotAll     bool
	Multiline  bool
}

type fileEmitter struct {
	wr             *codegen.TextWriter
	irFile         *valir.File
	opts           codegen.Options
	idx            *renderIndex
	skipVarByKey   map[string]string
	bytesAssets    []bytesAsset
	bytesVarByKey  map[string]string
	int64Assets    []int64Asset
	int64VarByBits map[uint64]string
	bigAssets      []bigIntAsset
	bigVarByVal    map[string]string
	subImports     map[string]subValidatorImport
	subAliasByPath map[string]string
	extPbAliases   map[string]string
	needsFixnum    bool
	needsTypedData bool
	usesLocalPb    bool
	fileHash       string
	rulePathPrefix string
	tmpCounter     int
}

func (e *fileEmitter) reVar(assetID string) string {
	return assetID + "_" + e.fileHash
}

func (e *fileEmitter) withRulePrefix(prefix string, fn func()) {
	prev := e.rulePathPrefix
	e.rulePathPrefix = prev + prefix
	fn()
	e.rulePathPrefix = prev
}

func (e *fileEmitter) nextVar(prefix string) string {
	e.tmpCounter++

	return fmt.Sprintf("%s%d", prefix, e.tmpCounter)
}

func (e *fileEmitter) internBytes(data []byte) string {
	e.needsTypedData = true
	key := string(data)
	if id, ok := e.bytesVarByKey[key]; ok {
		return id
	}
	id := fmt.Sprintf("_evBytes_%s_%d", e.fileHash, len(e.bytesAssets)+1)
	e.bytesVarByKey[key] = id
	e.bytesAssets = append(e.bytesAssets, bytesAsset{ID: id, Data: data})

	return id
}

func (e *fileEmitter) internInt64(bits uint64) string {
	e.needsFixnum = true
	switch bits {
	case 0:
		return dartFixnumAlias + ".Int64.ZERO"
	case 1:
		return dartFixnumAlias + ".Int64.ONE"
	case int64TwoBits:
		return dartFixnumAlias + ".Int64.TWO"
	case math.MaxInt64:
		return dartFixnumAlias + ".Int64.MAX_VALUE"
	case int64MinBits:
		return dartFixnumAlias + ".Int64.MIN_VALUE"
	}
	if id, ok := e.int64VarByBits[bits]; ok {
		return id
	}
	id := fmt.Sprintf("_evI64_%s_%d", e.fileHash, len(e.int64Assets)+1)
	e.int64VarByBits[bits] = id
	e.int64Assets = append(e.int64Assets, int64Asset{ID: id, Bits: bits})

	return id
}

func (e *fileEmitter) internBigInt(decimal string) string {
	switch decimal {
	case "0":
		return "BigInt.zero"
	case "1":
		return "BigInt.one"
	case "2":
		return "BigInt.two"
	}
	if id, ok := e.bigVarByVal[decimal]; ok {
		return id
	}
	id := fmt.Sprintf("_evBig_%s_%d", e.fileHash, len(e.bigAssets)+1)
	e.bigVarByVal[decimal] = id
	e.bigAssets = append(e.bigAssets, bigIntAsset{ID: id, Value: decimal})

	return id
}

func (e *fileEmitter) className(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return ""
	}
	if cls, ok := e.idx.classByFullName[string(md.FullName())]; ok {
		return cls
	}

	return avoidInitialUnderscore(string(md.Name()))
}

func (e *fileEmitter) fieldNames(fd protoreflect.FieldDescriptor) FieldNames {
	if fd == nil {
		return FieldNames{}
	}
	if parent, ok := fd.Parent().(protoreflect.MessageDescriptor); ok {
		if fMap, exists := e.idx.fieldsByMsg[string(parent.FullName())]; exists {
			if names, found := fMap[string(fd.Name())]; found {
				return names
			}
		}
	}
	suffix := fieldMethodSuffix(fd)

	return FieldNames{
		FieldName:       avoidInitialUnderscore(lowerCaseFirstLetter(suffix)),
		HasMethodName:   "has" + suffix,
		ClearMethodName: "clear" + suffix,
	}
}

func (e *fileEmitter) oneofNames(od protoreflect.OneofDescriptor) OneofNames {
	if od == nil {
		return OneofNames{}
	}
	if parent, ok := od.Parent().(protoreflect.MessageDescriptor); ok {
		if oMap, exists := e.idx.oneofsByMsg[string(parent.FullName())]; exists {
			if names, found := oMap[string(od.Name())]; found {
				return names
			}
		}
	}
	camel := underscoresToCamelCase(string(od.Name()))

	return OneofNames{
		WhichMethodName: "which" + camel,
		ClearMethodName: "clear" + camel,
		EnumName:        camel,
	}
}

func (e *fileEmitter) registerSubValidator(subMD protoreflect.MessageDescriptor) string {
	subFull := string(subMD.FullName())
	fnName := "validate" + e.className(subMD) + "WithState"
	targetPath := subMD.ParentFile().Path()
	if targetPath == e.irFile.Path {
		return fnName
	}
	if imp, ok := e.subImports[subFull]; ok {
		return imp.Alias + "." + imp.FnName
	}
	alias, ok := e.subAliasByPath[targetPath]
	if !ok {
		alias = fmt.Sprintf("_sub%d", len(e.subAliasByPath)+1)
		e.subAliasByPath[targetPath] = alias
	}
	e.subImports[subFull] = subValidatorImport{
		ProtoPath: targetPath,
		FnName:    fnName,
		Alias:     alias,
	}

	return alias + "." + fnName
}

func (e *fileEmitter) dartMessageType(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return dartObjectType
	}
	cls := e.className(md)
	targetPath := md.ParentFile().Path()
	if targetPath == e.irFile.Path {
		e.usesLocalPb = true

		return dartPbAlias + "." + cls
	}
	alias, ok := e.extPbAliases[targetPath]
	if !ok {
		alias = fmt.Sprintf("_xpb%d", len(e.extPbAliases)+1)
		e.extPbAliases[targetPath] = alias
	}

	return alias + "." + cls
}

func (r *Renderer) renderFile(
	ctx codegen.RenderContext,
	irFile *valir.File,
	idx *renderIndex,
) error {
	fHash := shortFileHash(irFile.Path)
	skipAssets, skipVarByKey := collectSkipAssets(irFile, fHash)

	translatedRegexes, err := translateFileRegexes(irFile.Assets.Regexes)
	if err != nil {
		return err
	}

	emitter := &fileEmitter{
		wr:             codegen.NewTextWriter(dartIndentUnit),
		irFile:         irFile,
		opts:           ctx.Options,
		idx:            idx,
		skipVarByKey:   skipVarByKey,
		bytesVarByKey:  make(map[string]string),
		int64VarByBits: make(map[uint64]string),
		bigVarByVal:    make(map[string]string),
		subImports:     make(map[string]subValidatorImport),
		subAliasByPath: make(map[string]string),
		extPbAliases:   make(map[string]string),
		fileHash:       fHash,
	}

	for _, msg := range irFile.Messages {
		emitter.emitMessageTree(msg)
	}

	header := buildFileHeader(emitter, translatedRegexes, skipAssets)
	ctx.EmitFile(validateOutputPath(irFile.Path), header+emitter.wr.String())

	return nil
}

func translateFileRegexes(assets []valir.RegexAsset) ([]translatedRegexAsset, error) {
	out := make([]translatedRegexAsset, 0, len(assets))
	for _, asset := range assets {
		translated, err := codegen.TranslateRE2(asset.Pattern, codegen.DialectECMA)
		if err != nil {
			return nil, fmt.Errorf("translate regex %q for Dart: %w", asset.Pattern, err)
		}
		out = append(out, translatedRegexAsset{
			ID:         asset.ID,
			Pattern:    translated.Pattern,
			IgnoreCase: translated.IgnoreCase,
			DotAll:     translated.DotAll,
			Multiline:  translated.Multiline,
		})
	}

	return out, nil
}

func buildFileHeader(
	emitter *fileEmitter,
	regexes []translatedRegexAsset,
	skipAssets []skipAsset,
) string {
	hdr := codegen.NewTextWriter(dartIndentUnit)
	hdr.Line("// Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	hdr.Linef("// source: %s", emitter.irFile.Path)
	hdr.Line("// ignore_for_file: no_leading_underscores_for_local_identifiers, no_leading_underscores_for_library_prefixes")
	hdr.Line("// ignore_for_file: non_constant_identifier_names, constant_identifier_names, unused_local_variable")
	hdr.Line("// ignore_for_file: prefer_single_quotes, unnecessary_parenthesis, dead_code, unused_element")
	hdr.Line("// ignore_for_file: unnecessary_non_null_assertion, unused_import, camel_case_extensions, camel_case_types")
	hdr.Line("// ignore_for_file: prefer_is_empty, prefer_is_not_empty")
	hdr.Blank()

	emitDartImports(hdr, emitter)
	hdr.Line("bool _evVersionVerified = false;")
	hdr.Line("void _evEnsureVersion() {")
	hdr.Indent()
	hdr.Line("if (!_evVersionVerified) {")
	hdr.Indent()
	hdr.Linef("%s.enforceGencodeVersion(%d);", dartRuntimeAlias, gencodeVer)
	hdr.Line("_evVersionVerified = true;")
	hdr.Dedent()
	hdr.Line("}")
	hdr.Dedent()
	hdr.Line("}")
	hdr.Blank()

	emitExportedCodes(hdr, emitter.irFile)
	emitHoistedAssets(hdr, emitter, regexes, skipAssets)

	return hdr.String()
}

func emitDartImports(hdr *codegen.TextWriter, emitter *fileEmitter) {
	if emitter.needsTypedData {
		hdr.Linef("import '%s' as %s;", dartTypedDataPkg, dartTypedDataAlias)
		hdr.Blank()
	}

	hasPkgImports := false
	if emitter.opts.Runtime == codegen.RuntimePackage {
		hdr.Linef("import '%s' as %s;", dartRuntimePkg, dartRuntimeAlias)
		hasPkgImports = true
	}
	if emitter.needsFixnum {
		hdr.Linef("import '%s' as %s;", dartFixnumPkg, dartFixnumAlias)
		hasPkgImports = true
	}
	if hasPkgImports {
		hdr.Blank()
	}

	if emitter.opts.Runtime == codegen.RuntimeInline {
		rel := relativeImportPath(emitter.irFile.Path, runtimeembed.DartInlineFileName)
		hdr.Linef("import '%s' as %s;", rel, dartRuntimeAlias)
	}
	if emitter.usesLocalPb {
		pbPath := relativeImportPath(emitter.irFile.Path, pbRelPath(emitter.irFile.Path))
		hdr.Linef("import '%s' as %s;", pbPath, dartPbAlias)
	}
	emitExternalPbImports(hdr, emitter)
	emitSubValidatorImports(hdr, emitter)
	hdr.Blank()
}

func emitExternalPbImports(hdr *codegen.TextWriter, emitter *fileEmitter) {
	if len(emitter.extPbAliases) == 0 {
		return
	}
	paths := codegen.SortedKeys(emitter.extPbAliases)
	for _, protoPath := range paths {
		impPath := dartPbImportURI(emitter.irFile.Path, protoPath)
		hdr.Linef("import '%s' as %s;", impPath, emitter.extPbAliases[protoPath])
	}
}

func dartPbImportURI(fromProtoPath, targetProtoPath string) string {
	if isDartPackageWKT(targetProtoPath) {
		noExt := strings.TrimSuffix(targetProtoPath, protoFileSuffix)

		return "package:protobuf/well_known_types/" + noExt + pbDartSuffix
	}

	return relativeImportPath(fromProtoPath, pbRelPath(targetProtoPath))
}

func isDartPackageWKT(protoPath string) bool {
	switch protoPath {
	case "google/protobuf/any.proto",
		"google/protobuf/api.proto",
		"google/protobuf/duration.proto",
		"google/protobuf/empty.proto",
		"google/protobuf/field_mask.proto",
		"google/protobuf/source_context.proto",
		"google/protobuf/struct.proto",
		"google/protobuf/timestamp.proto",
		"google/protobuf/type.proto",
		"google/protobuf/wrappers.proto":
		return true
	default:
		return false
	}
}

func emitSubValidatorImports(hdr *codegen.TextWriter, emitter *fileEmitter) {
	if len(emitter.subAliasByPath) == 0 {
		return
	}
	paths := codegen.SortedKeys(emitter.subAliasByPath)
	for _, protoPath := range paths {
		rel := relativeImportPath(emitter.irFile.Path, validateOutputPath(protoPath))
		hdr.Linef("import '%s' as %s;", rel, emitter.subAliasByPath[protoPath])
	}
}

func emitExportedCodes(hdr *codegen.TextWriter, irFile *valir.File) {
	if len(irFile.ExportedCodes) == 0 {
		return
	}
	clsName := codesClassName(irFile.Path)
	hdr.Linef("/// Exported unique validation error codes declared in %s.", irFile.Path)
	hdr.Linef("abstract final class %s {", clsName)
	hdr.Indent()
	usedMembers := make(map[string]int, len(irFile.ExportedCodes))
	memberNames := make([]string, len(irFile.ExportedCodes))
	for idx, cd := range irFile.ExportedCodes {
		member := uniqueCodeIdent(dartCodeMemberName(cd.Code), usedMembers)
		memberNames[idx] = member
		hdr.Linef("static const String %s = %s;", member, dartQuote(cd.Code))
	}
	hdr.Dedent()
	hdr.Line("}")
	hdr.Blank()

	usedTop := make(map[string]int, len(irFile.ExportedCodes))
	for idx, cd := range irFile.ExportedCodes {
		topName := uniqueCodeIdent(dartTopCodeConstName(cd.Code), usedTop)
		hdr.Linef("const String %s = %s.%s;", topName, clsName, memberNames[idx])
	}
	hdr.Blank()
}

func uniqueCodeIdent(base string, used map[string]int) string {
	count := used[base]
	used[base] = count + 1
	if count == 0 {
		return base
	}

	return base + "_" + strconv.Itoa(count+1)
}

func emitHoistedAssets(
	hdr *codegen.TextWriter,
	emitter *fileEmitter,
	regexes []translatedRegexAsset,
	skipAssets []skipAsset,
) {
	if !hasHoistedAssets(emitter, regexes, skipAssets) {
		return
	}
	emitHoistedRegexAndSkipAssets(hdr, emitter, regexes, skipAssets)
	emitHoistedScalarAssets(hdr, emitter)
	hdr.Blank()
}

func hasHoistedAssets(
	emitter *fileEmitter,
	regexes []translatedRegexAsset,
	skipAssets []skipAsset,
) bool {
	return len(regexes) > 0 || len(skipAssets) > 0 ||
		len(emitter.bytesAssets) > 0 || len(emitter.int64Assets) > 0 || len(emitter.bigAssets) > 0
}

func emitHoistedRegexAndSkipAssets(
	hdr *codegen.TextWriter,
	emitter *fileEmitter,
	regexes []translatedRegexAsset,
	skipAssets []skipAsset,
) {
	for _, ra := range regexes {
		hdr.Linef(
			"final RegExp %s = RegExp(%s, multiLine: %t, caseSensitive: %t, unicode: true, dotAll: %t);",
			emitter.reVar(ra.ID), dartQuote(ra.Pattern), ra.Multiline, !ra.IgnoreCase, ra.DotAll,
		)
	}
	for _, sa := range skipAssets {
		hdr.Linef("const List<String> %s = <String>[%s];", sa.ID, dartQuotedCSV(sa.Fields))
	}
}

func emitHoistedScalarAssets(hdr *codegen.TextWriter, emitter *fileEmitter) {
	for _, ba := range emitter.bytesAssets {
		hdr.Linef("final %s.Uint8List %s = %s;", dartTypedDataAlias, ba.ID, formatDartBytesAsset(ba.Data))
	}
	for _, ia := range emitter.int64Assets {
		hi := uint32((ia.Bits >> shift32Bits) & mask32Bits)
		lo := uint32(ia.Bits & mask32Bits)
		hdr.Linef("final %s.Int64 %s = %s.Int64.fromInts(0x%08x, 0x%08x);",
			dartFixnumAlias, ia.ID, dartFixnumAlias, hi, lo)
	}
	for _, big := range emitter.bigAssets {
		hdr.Linef("final BigInt %s = BigInt.parse(%s);", big.ID, dartQuote(big.Value))
	}
}

func formatDartBytesAsset(data []byte) string {
	if len(data) == 0 {
		return dartTypedDataAlias + ".Uint8List(0)"
	}

	return dartTypedDataAlias + "." + codegen.FormatBytesLiteral(data, codegen.LangDart)
}

func (e *fileEmitter) emitMessageTree(msg *valir.Message) {
	e.emitMessage(msg)
	for _, nested := range msg.Nested {
		e.emitMessageTree(nested)
	}
}

func (e *fileEmitter) emitMessage(msg *valir.Message) {
	if !msg.HasValidation && !e.opts.EmitEmpty {
		return
	}

	dartCls := e.className(msg.Descriptor)
	e.usesLocalPb = true
	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored

	e.emitContextTables(msg, dartCls)
	e.emitPublicExtension(dartCls, noRules)
	e.emitValidateWithState(msg, dartCls, noRules)
}

func (e *fileEmitter) emitContextTables(msg *valir.Message, dartCls string) {
	if len(msg.ContextNames) == 0 {
		return
	}
	e.wr.Linef("const List<String> _evCtx_%s = <String>[%s];", dartCls, dartQuotedCSV(msg.ContextNames))
	if len(msg.DefaultContexts) > 0 {
		e.wr.Linef("const List<String> _evDefCtx_%s = <String>[%s];", dartCls, dartQuotedCSV(msg.DefaultContexts))
	}
	e.wr.Blank()
}

func (e *fileEmitter) emitPublicExtension(dartCls string, noRules bool) {
	e.wr.Linef("extension %sValidation on %s.%s {", dartCls, dartPbAlias, dartCls)
	e.wr.Indent()
	e.emitExtensionMethod(
		"void validate()",
		dartRuntimeAlias+".ValidationState.fromOptions(null, defaultFailFast: true)",
		dartCls, noRules,
	)
	e.emitExtensionMethod(
		"void validateAll()",
		dartRuntimeAlias+".ValidationState.fromOptions(null, defaultFailFast: false)",
		dartCls, noRules,
	)
	e.emitExtensionMethod(
		fmt.Sprintf("void validateWithOptions(%s.ValidateOptions options)", dartRuntimeAlias),
		dartRuntimeAlias+".ValidationState.fromOptions(options, defaultFailFast: true)",
		dartCls, noRules,
	)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Blank()
}

func (e *fileEmitter) emitExtensionMethod(sig, stateExpr, dartCls string, noRules bool) {
	e.wr.Line(sig + " {")
	e.wr.Indent()
	e.wr.Line("_evEnsureVersion();")
	if !noRules {
		e.wr.Linef("final st = %s;", stateExpr)
		e.wr.Linef("validate%sWithState(this, st);", dartCls)
		e.wr.Line("st.throwIfError();")
	}
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitValidateWithState(msg *valir.Message, dartCls string, noRules bool) {
	e.wr.Linef("void validate%sWithState(%s.%s m, %s.ValidationState st) {",
		dartCls, dartPbAlias, dartCls, dartRuntimeAlias)
	if noRules {
		e.wr.Line("}")
		e.wr.Blank()

		return
	}

	e.wr.Indent()
	e.wr.Line("if (st.stop()) { return; }")

	fieldByName, oneofByName := indexMessageDescriptors(msg.Descriptor)
	hasFM := e.emitFieldMaskOpen(msg, fieldByName)
	ctxIndex := e.emitContextMaskSetup(msg, dartCls)

	e.emitOneofRequiredRules(msg, oneofByName, ctxIndex)
	msgOneofFields := e.emitMessageOneofRules(msg, fieldByName)
	e.emitMessageBodyRules(msg, fieldByName, ctxIndex, msgOneofFields)

	if hasFM {
		e.wr.Dedent()
		e.wr.Line("} finally {")
		e.wr.Indent()
		e.wr.Line("st.cfg.fieldMask = _prevFM;")
		e.wr.Dedent()
		e.wr.Line("}")
	}

	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Blank()
}

func indexMessageDescriptors(
	md protoreflect.MessageDescriptor,
) (map[string]protoreflect.FieldDescriptor, map[string]protoreflect.OneofDescriptor) {
	fields := make(map[string]protoreflect.FieldDescriptor, md.Fields().Len())
	for idx := range md.Fields().Len() {
		fd := md.Fields().Get(idx)
		fields[string(fd.Name())] = fd
	}
	oneofs := make(map[string]protoreflect.OneofDescriptor, md.Oneofs().Len())
	for idx := range md.Oneofs().Len() {
		od := md.Oneofs().Get(idx)
		if !od.IsSynthetic() {
			oneofs[string(od.Name())] = od
		}
	}

	return fields, oneofs
}

func (e *fileEmitter) emitFieldMaskOpen(
	msg *valir.Message,
	fieldByName map[string]protoreflect.FieldDescriptor,
) bool {
	if msg.FieldMaskField == "" {
		return false
	}
	fmf := fieldByName[msg.FieldMaskField]
	if fmf == nil {
		return false
	}
	names := e.fieldNames(fmf)
	e.wr.Line("final _prevFM = st.cfg.fieldMask;")
	e.wr.Linef("if (st.cfg.fieldMask.isEmpty && m.%s() && m.%s.paths.isNotEmpty) {",
		names.HasMethodName, names.FieldName)
	e.wr.Indent()
	e.wr.Linef("st.cfg.fieldMask = m.%s.paths;", names.FieldName)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("try {")
	e.wr.Indent()

	return true
}

func (e *fileEmitter) emitContextMaskSetup(msg *valir.Message, dartCls string) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, cn := range msg.ContextNames {
		ctxIndex[cn] = uint(idx)
	}
	if len(msg.ContextNames) > 0 {
		defExpr := dartNullLiteral
		if len(msg.DefaultContexts) > 0 {
			defExpr = "_evDefCtx_" + dartCls
		}
		e.wr.Linef("final _ctxMask = %s.resolveContextMask(st.cfg.contexts, %s, _evCtx_%s);",
			dartRuntimeAlias, defExpr, dartCls)
	}

	return ctxIndex
}

func (e *fileEmitter) emitOneofRequiredRules(
	msg *valir.Message,
	oneofByName map[string]protoreflect.OneofDescriptor,
	ctxIndex map[string]uint,
) {
	for _, oneof := range msg.Oneofs {
		if !oneof.Required {
			continue
		}
		od := oneofByName[oneof.Name]
		if od == nil {
			continue
		}
		e.emitContextWrapper(ctxIndex, oneof.Contexts, oneof.SkipContexts, false, func() {
			code := oneof.Code
			if code == "" {
				code, _ = valir.ResolveCode(e.irFile.CodePrefix, "", nil, "oneof.required")
			}
			errMsg := oneof.ErrorMessage
			if errMsg == "" {
				errMsg = "exactly one field is required in oneof"
			}
			hasExpr := e.hasOneofExpr("m", od)
			e.wr.Linef("if (!st.shouldSkipField(%s) && !(%s)) {", dartQuote(oneof.Name), hasExpr)
			e.wr.Indent()
			e.wr.Linef("st.pushField(0, %s, 0);", dartQuote(oneof.Name))
			e.wr.Linef("final _stop = st.addViolation(\"required\", \"\", %s, %s, false, false);",
				dartQuote(code), dartQuote(errMsg))
			e.wr.Line("st.popField();")
			e.wr.Line("if (_stop) { return; }")
			e.wr.Dedent()
			e.wr.Line("}")
		})
	}
}

func (e *fileEmitter) hasOneofExpr(recv string, od protoreflect.OneofDescriptor) string {
	oNames := e.oneofNames(od)
	var expr strings.Builder
	fmt.Fprintf(&expr, "%s.%s() != %s.%s.notSet", recv, oNames.WhichMethodName, dartPbAlias, oNames.EnumName)
	flds := od.Fields()
	for idx := range flds.Len() {
		fd := flds.Get(idx)
		if fd.Kind() == protoreflect.EnumKind {
			fmt.Fprintf(&expr, " || %s.hasUnknownVarint(%s, %d)", dartRuntimeAlias, recv, fd.Number())
		}
	}

	return expr.String()
}

func (e *fileEmitter) emitMessageOneofRules(
	msg *valir.Message,
	fieldByName map[string]protoreflect.FieldDescriptor,
) map[string]bool {
	msgOneofFields := make(map[string]bool)
	for _, mo := range msg.MessageOneofs {
		cntVar := e.nextVar("_moCnt")
		e.wr.Linef("var %s = 0;", cntVar)
		for _, fn := range mo.Fields {
			msgOneofFields[fn] = true
			fd := fieldByName[fn]
			if fd == nil {
				continue
			}
			e.wr.Linef("if (%s) { %s++; }", e.fieldPresentExpr("m", fd), cntVar)
		}
		e.emitMessageOneofCheck(cntVar, " > 1", mo, "message.oneof", "only one of the fields may be set")
		if mo.Required {
			e.emitMessageOneofCheck(cntVar, " == 0", mo, "message.oneof.required", "at least one of the fields must be set")
		}
	}

	return msgOneofFields
}

func (e *fileEmitter) emitMessageOneofCheck(
	cntVar, cmp string,
	mo *valir.MessageOneofRule,
	codeRuleID, defMsg string,
) {
	code := mo.Code
	if code == "" {
		code, _ = valir.ResolveCode(e.irFile.CodePrefix, "", nil, codeRuleID)
	}
	errMsg := mo.ErrorMessage
	if errMsg == "" {
		errMsg = defMsg
	}
	e.wr.Linef("if (%s%s) {", cntVar, cmp)
	e.wr.Indent()
	e.wr.Linef("if (st.addViolation(\"message.oneof\", \"\", %s, %s, false, false)) { return; }",
		dartQuote(code), dartQuote(errMsg))
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitMessageBodyRules(
	msg *valir.Message,
	fieldByName map[string]protoreflect.FieldDescriptor,
	ctxIndex map[string]uint,
	msgOneofFields map[string]bool,
) {
	for _, fld := range msg.Fields {
		fd := fieldByName[fld.Name]
		if fd == nil {
			continue
		}
		e.emitFieldOnRecv("m", fld, fd, ctxIndex, msgOneofFields[fld.Name])
	}
	for _, nr := range msg.NestedRules {
		e.emitNestedFieldRule(nr, ctxIndex)
	}
	for _, cr := range msg.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitContextWrapper(ctxIndex, cr.Contexts, cr.SkipContexts, cr.Shadow, func() {
			e.emitCELCheck("m", msg.Descriptor, nil, cr, false)
		})
	}
}

func (e *fileEmitter) emitContextWrapper(
	ctxIndex map[string]uint,
	reqCtxs, skipCtxs []string,
	shadow bool,
	body func(),
) {
	reqMask := computeContextMask(ctxIndex, reqCtxs)
	skipMask := computeContextMask(ctxIndex, skipCtxs)
	if reqMask == 0 && skipMask == 0 && !shadow {
		body()

		return
	}
	cond := ""
	if shadow {
		cond = "st.cfg.includeShadow"
	}
	if reqMask != 0 || skipMask != 0 {
		allowsExpr := fmt.Sprintf("%s.contextAllows(_ctxMask, %s, %s)",
			dartRuntimeAlias, e.internInt64(reqMask), e.internInt64(skipMask))
		if cond != "" {
			cond += " && " + allowsExpr
		} else {
			cond = allowsExpr
		}
	}
	e.wr.Linef("if (%s) {", cond)
	e.wr.Indent()
	body()
	e.wr.Dedent()
	e.wr.Line("}")
}

func computeContextMask(ctxIndex map[string]uint, names []string) uint64 {
	var mask uint64
	for _, name := range names {
		if bit, ok := ctxIndex[name]; ok {
			mask |= 1 << bit
		}
	}

	return mask
}

func (e *fileEmitter) emitNestedFieldRule(nr *valir.NestedFieldRule, ctxIndex map[string]uint) {
	if nr.Rules == nil || len(nr.Steps) == 0 {
		return
	}
	curRecv := "m"
	pushed := 0
	openBlocks := 0

	for idx := range len(nr.Steps) - 1 {
		stepDesc := nr.Steps[idx]
		stepNames := e.fieldNames(stepDesc)
		vName := e.nextVar("_nr")
		e.wr.Linef("if (%s.%s()) {", curRecv, stepNames.HasMethodName)
		e.wr.Indent()
		openBlocks++
		e.wr.Linef("final %s = %s.%s;", vName, curRecv, stepNames.FieldName)
		e.wr.Linef("st.pushField(%d, %s, %d);",
			stepDesc.Number(), dartQuote(string(stepDesc.Name())), int32(stepDesc.Kind()))
		pushed++
		curRecv = vName
	}

	leafDesc := nr.Steps[len(nr.Steps)-1]
	e.emitFieldOnRecv(curRecv, buildSyntheticField(leafDesc, nr.Rules), leafDesc, ctxIndex, false)

	for range pushed {
		e.wr.Line("st.popField();")
	}
	for range openBlocks {
		e.wr.Dedent()
		e.wr.Line("}")
	}
}

func buildSyntheticField(leafDesc protoreflect.FieldDescriptor, rules *valir.FieldRules) *valir.Field {
	synthField := &valir.Field{
		Name:        string(leafDesc.Name()),
		Number:      int32(leafDesc.Number()),
		Kind:        leafDesc.Kind(),
		Cardinality: leafDesc.Cardinality(),
		HasPresence: leafDesc.HasPresence(),
		IsMap:       leafDesc.IsMap(),
		Descriptor:  leafDesc,
		Rules:       rules,
	}
	if leafDesc.Kind() == protoreflect.MessageKind && leafDesc.Message() != nil {
		synthField.MessageName = string(leafDesc.Message().FullName())
	}

	return synthField
}
