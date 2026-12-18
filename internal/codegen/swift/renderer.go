package swift

import (
	"fmt"
	"slices"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Renderer emits Swift 6 strict-concurrency validation extensions (*.validate.swift)
// targeting apple/swift-protobuf and EasyValidateRuntime.
type Renderer struct{}

// NewRenderer constructs the Swift codegen Renderer.
func NewRenderer() *Renderer { return &Renderer{} }

// Language implements codegen.Renderer.
func (*Renderer) Language() string { return codegen.LangSwift }

// Render generates one *.validate.swift per eligible proto file, plus the embedded
// EasyValidateRuntime.swift file once per request when runtime=inline.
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
	bundle, err := runtimeembed.SwiftBundle()
	if err != nil {
		return fmt.Errorf("load embedded swift runtime: %w", err)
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
	irMsgByFullName   map[string]*valir.Message
}

func buildRenderIndex(ctx codegen.RenderContext, files []*valir.File) *renderIndex {
	idx := &renderIndex{
		msgDescByFullName: make(map[string]protoreflect.MessageDescriptor),
		irMsgByFullName:   make(map[string]*valir.Message),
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
	if fd == nil {
		return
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

type translatedRegexAsset struct {
	ID         string
	Pattern    string
	IgnoreCase bool
	DotAll     bool
	Multiline  bool
}

type stringListAsset struct {
	ID    string
	Items []string
}

type bytesAsset struct {
	ID   string
	Data []byte
}

type fileEmitter struct {
	wr             *codegen.TextWriter
	irFile         *valir.File
	opts           codegen.Options
	idx            *renderIndex
	rtPrefix       string
	visPrefix      string
	assetsEnum     string
	fileHash       string
	strListAssets  []stringListAsset
	strListByKey   map[string]string
	bytesAssets    []bytesAsset
	bytesVarByKey  map[string]string
	rulePathPrefix string
	tmpCounter     int
}

func (e *fileEmitter) rt(sym string) string {
	return e.rtPrefix + sym
}

func (e *fileEmitter) reExpr(assetID string) string {
	return e.assetsEnum + "." + assetID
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
	key := string(data)
	if id, ok := e.bytesVarByKey[key]; ok {
		return e.assetsEnum + "." + id
	}
	id := fmt.Sprintf("_evBytes_%d", len(e.bytesAssets)+1)
	e.bytesVarByKey[key] = id
	e.bytesAssets = append(e.bytesAssets, bytesAsset{ID: id, Data: data})

	return e.assetsEnum + "." + id
}

func (e *fileEmitter) internStringList(items []string) string {
	key := swiftQuotedCSV(items)
	if id, ok := e.strListByKey[key]; ok {
		return e.assetsEnum + "." + id
	}
	id := fmt.Sprintf("_evStrs_%d", len(e.strListAssets)+1)
	e.strListByKey[key] = id
	copied := make([]string, len(items))
	copy(copied, items)
	e.strListAssets = append(e.strListAssets, stringListAsset{ID: id, Items: copied})

	return e.assetsEnum + "." + id
}

func (r *Renderer) renderFile(ctx codegen.RenderContext, irFile *valir.File, idx *renderIndex) error {
	fHash := shortFileHash(irFile.Path)
	translatedRegexes, err := translateFileRegexes(irFile.Assets.Regexes)
	if err != nil {
		return err
	}

	rtPrefix := swiftRuntimeModule + "."
	if ctx.Options.Runtime == codegen.RuntimeInline {
		rtPrefix = ""
	}
	visPrefix := "public "
	if ctx.Options.SwiftVisibility == "internal" {
		visPrefix = "internal "
	}

	emitter := &fileEmitter{
		wr:            codegen.NewTextWriter(swiftIndentUnit),
		irFile:        irFile,
		opts:          ctx.Options,
		idx:           idx,
		rtPrefix:      rtPrefix,
		visPrefix:     visPrefix,
		assetsEnum:    "_EVAssets_" + fHash,
		fileHash:      fHash,
		strListByKey:  make(map[string]string),
		bytesVarByKey: make(map[string]string),
	}

	for _, msg := range irFile.Messages {
		emitter.emitMessageTree(msg)
	}

	header := buildFileHeader(emitter, translatedRegexes)
	ctx.EmitFile(OutputPath(irFile.Path), header+emitter.wr.String())

	return nil
}

func translateFileRegexes(assets []valir.RegexAsset) ([]translatedRegexAsset, error) {
	out := make([]translatedRegexAsset, 0, len(assets))
	for _, asset := range assets {
		translated, err := codegen.TranslateRE2(asset.Pattern, codegen.DialectICU)
		if err != nil {
			return nil, fmt.Errorf("translate regex %q for Swift ICU: %w", asset.Pattern, err)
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

func buildFileHeader(emitter *fileEmitter, regexes []translatedRegexAsset) string {
	hdr := codegen.NewTextWriter(swiftIndentUnit)
	hdr.Line("// Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	hdr.Linef("// source: %s", emitter.irFile.Path)
	hdr.Line("// swift-format-ignore-file")
	hdr.Line("// swiftlint:disable all")
	hdr.Blank()
	hdr.Line("import Foundation")
	hdr.Line("import SwiftProtobuf")
	if emitter.opts.Runtime == codegen.RuntimePackage {
		hdr.Line("import " + swiftRuntimeModule)
	}
	hdr.Blank()

	hdr.Linef("fileprivate struct _EasyValidateGencodeVersion_%s: %s {",
		emitter.fileHash, emitter.rt("EasyValidateGencodeVersionCheck"))
	hdr.Indent()
	hdr.Linef("struct _1: %s {}", emitter.rt("EasyValidateGencodeVersion1"))
	hdr.Line("typealias Version = _1")
	hdr.Dedent()
	hdr.Line("}")
	hdr.Blank()

	emitExportedCodes(hdr, emitter)
	emitHoistedAssets(hdr, emitter, regexes)

	return hdr.String()
}

func emitExportedCodes(hdr *codegen.TextWriter, emitter *fileEmitter) {
	if len(emitter.irFile.ExportedCodes) == 0 {
		return
	}
	hdr.Linef("// Exported unique validation error codes declared in %s.", emitter.irFile.Path)
	hdr.Linef("%senum %s {", emitter.visPrefix, CodesEnumName(emitter.irFile))
	hdr.Indent()
	for _, cd := range emitter.irFile.ExportedCodes {
		hdr.Linef("%sstatic let %s: String = %s", emitter.visPrefix, swiftCodePropName(cd.Code), swiftQuote(cd.Code))
	}
	hdr.Dedent()
	hdr.Line("}")
	hdr.Blank()
}

func emitHoistedAssets(hdr *codegen.TextWriter, emitter *fileEmitter, regexes []translatedRegexAsset) {
	if len(regexes) == 0 && len(emitter.strListAssets) == 0 && len(emitter.bytesAssets) == 0 {
		return
	}
	hdr.Linef("private enum %s {", emitter.assetsEnum)
	hdr.Indent()
	for _, ra := range regexes {
		hdr.Linef("static let %s = %s(pattern: %s, ignoreCase: %t, dotAll: %t, multiline: %t)",
			ra.ID, emitter.rt("EVRegex"), swiftQuote(ra.Pattern), ra.IgnoreCase, ra.DotAll, ra.Multiline)
	}
	for _, sla := range emitter.strListAssets {
		hdr.Linef("static let %s: [String] = [%s]", sla.ID, swiftQuotedCSV(sla.Items))
	}
	for _, ba := range emitter.bytesAssets {
		hdr.Linef("static let %s = %s", ba.ID, codegen.FormatBytesLiteral(ba.Data, codegen.LangSwift))
	}
	hdr.Dedent()
	hdr.Line("}")
	hdr.Blank()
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

	swiftType := MessageTypeName(msg.Descriptor)
	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored

	e.wr.Linef("extension %s: %s {", swiftType, e.rt("Validatable"))
	e.wr.Indent()
	e.emitPublicValidators(noRules)
	e.emitValidateWithState(msg, noRules)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Blank()
}

func (e *fileEmitter) emitPublicValidators(noRules bool) {
	if noRules {
		e.wr.Linef("%sfunc validate() throws {}", e.visPrefix)
		e.wr.Linef("%sfunc validateAll() throws {}", e.visPrefix)
		e.wr.Linef("%sfunc validate(options: %s) throws {}", e.visPrefix, e.rt("ValidateOptions"))

		return
	}

	e.emitEntryMethod("validate() throws", e.rt("ValidateOptions")+"(failFast: true)")
	e.emitEntryMethod("validateAll() throws", e.rt("ValidateOptions")+"(failFast: false)")
	e.emitEntryMethod("validate(options: "+e.rt("ValidateOptions")+") throws", "options")
}

func (e *fileEmitter) emitEntryMethod(sig, optsExpr string) {
	e.wr.Linef("%sfunc %s {", e.visPrefix, sig)
	e.wr.Indent()
	e.wr.Linef("var state = %s(options: %s)", e.rt("ValidationState"), optsExpr)
	e.wr.Line("self._evValidate(into: &state)")
	e.wr.Line("try state.throwIfError()")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Blank()
}

func (e *fileEmitter) emitValidateWithState(msg *valir.Message, noRules bool) {
	e.wr.Linef("%sfunc _evValidate(into state: inout %s) {", e.visPrefix, e.rt("ValidationState"))
	if noRules {
		e.wr.Line("}")

		return
	}

	e.wr.Indent()
	e.wr.Line("if state.shouldStop { return }")

	fieldByName, oneofByName := indexMessageDescriptors(msg.Descriptor)
	e.emitFieldMaskOpen(msg, fieldByName)
	ctxIndex := e.emitContextMaskSetup(msg)

	e.emitOneofRequiredRules(msg, oneofByName, ctxIndex)
	msgOneofFields := e.emitMessageOneofRules(msg, fieldByName)
	e.emitMessageBodyRules(msg, fieldByName, ctxIndex, msgOneofFields)

	e.wr.Dedent()
	e.wr.Line("}")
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

func (e *fileEmitter) emitFieldMaskOpen(msg *valir.Message, fieldByName map[string]protoreflect.FieldDescriptor) {
	if msg.FieldMaskField == "" {
		return
	}
	fmf := fieldByName[msg.FieldMaskField]
	if fmf == nil {
		return
	}
	hasExpr := swiftHasFieldExpr("self", fmf)
	pathsExpr := "self." + FieldPropertyName(fmf) + ".paths"
	e.wr.Line("let _prevFM = state.options.fieldMask")
	e.wr.Linef("if state.options.fieldMask.isEmpty && %s && !%s.isEmpty {", hasExpr, pathsExpr)
	e.wr.Indent()
	e.wr.Linef("state.options.fieldMask = %s", pathsExpr)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("defer { state.options.fieldMask = _prevFM }")
}

func (e *fileEmitter) emitContextMaskSetup(msg *valir.Message) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, cn := range msg.ContextNames {
		ctxIndex[cn] = uint(idx)
	}
	if len(msg.ContextNames) > 0 {
		knownRef := e.internStringList(msg.ContextNames)
		defExpr := "nil"
		if len(msg.DefaultContexts) > 0 {
			defExpr = e.internStringList(msg.DefaultContexts)
		}
		e.wr.Linef("let _ctxMask = %s(active: state.options.contexts, defaults: %s, known: %s)",
			e.rt("resolveContextMask"), defExpr, knownRef)
		e.wr.Line("_ = _ctxMask")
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
			e.wr.Linef("if !state.shouldSkipField(%s) && self.%s == nil {", swiftQuote(oneof.Name), OneofPropertyName(od))
			e.wr.Indent()
			e.wr.Linef("state.pushField(number: 0, name: %s, type: 0)", swiftQuote(oneof.Name))
			e.wr.Linef("let _stop = state.addViolation(ruleID: \"required\", rulePath: \"\", code: %s, message: %s, forKey: false, shadow: false)",
				swiftQuote(code), swiftQuote(errMsg))
			e.wr.Line("state.popField()")
			e.wr.Line("if _stop { return }")
			e.wr.Dedent()
			e.wr.Line("}")
		})
	}
}

func (e *fileEmitter) emitMessageOneofRules(
	msg *valir.Message,
	fieldByName map[string]protoreflect.FieldDescriptor,
) map[string]bool {
	msgOneofFields := make(map[string]bool)
	for _, mo := range msg.MessageOneofs {
		matched := make([]protoreflect.FieldDescriptor, 0, len(mo.Fields))
		for _, fn := range mo.Fields {
			msgOneofFields[fn] = true
			if fd := fieldByName[fn]; fd != nil {
				matched = append(matched, fd)
			}
		}
		cntVar := e.nextVar("_moCnt")
		if len(matched) == 0 {
			e.wr.Linef("let %s = 0", cntVar)
		} else {
			e.wr.Linef("var %s = 0", cntVar)
			for _, fd := range matched {
				e.wr.Linef("if %s { %s += 1 }", swiftHasFieldExpr("self", fd), cntVar)
			}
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
	e.wr.Linef("if %s%s {", cntVar, cmp)
	e.wr.Indent()
	e.wr.Linef(
		"if state.addViolation(ruleID: \"message.oneof\", rulePath: \"\", code: %s, message: %s, forKey: false, shadow: false) { return }",
		swiftQuote(code), swiftQuote(errMsg),
	)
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
		e.emitFieldOnRecv("self", fld, fd, ctxIndex, msgOneofFields[fld.Name])
	}
	for _, nr := range msg.NestedRules {
		e.emitNestedFieldRule(nr, ctxIndex)
	}
	for _, cr := range msg.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitContextWrapper(ctxIndex, cr.Contexts, cr.SkipContexts, cr.Shadow, func() {
			e.emitCELCheck(celCtx{
				thisVar: "self",
				thisMsg: msg.Descriptor,
			}, cr, false)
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
		cond = "state.options.includeShadow"
	}
	if reqMask != 0 || skipMask != 0 {
		allowsExpr := fmt.Sprintf("%s(activeMask: _ctxMask, requiredMask: 0x%x, skipMask: 0x%x)",
			e.rt("contextAllows"), reqMask, skipMask)
		if cond != "" {
			cond += " && " + allowsExpr
		} else {
			cond = allowsExpr
		}
	}
	e.wr.Linef("if %s {", cond)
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
	curRecv := "self"
	pushed := 0
	openBlocks := 0

	for idx := range len(nr.Steps) - 1 {
		stepDesc := nr.Steps[idx]
		vName := e.nextVar("_nr")
		e.wr.Linef("if %s {", swiftHasFieldExpr(curRecv, stepDesc))
		e.wr.Indent()
		openBlocks++
		e.wr.Linef("let %s = %s.%s", vName, curRecv, FieldPropertyName(stepDesc))
		e.wr.Linef("state.pushField(number: %d, name: %s, type: %d)",
			stepDesc.Number(), swiftQuote(string(stepDesc.Name())), int32(stepDesc.Kind()))
		pushed++
		curRecv = vName
	}

	leafDesc := nr.Steps[len(nr.Steps)-1]
	e.emitFieldOnRecv(curRecv, buildSyntheticField(leafDesc, nr.Rules), leafDesc, ctxIndex, false)

	for range pushed {
		e.wr.Line("state.popField()")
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
	if isRealOneofMember(leafDesc) {
		synthField.OneofName = string(leafDesc.ContainingOneof().Name())
	}
	if leafDesc.Kind() == protoreflect.MessageKind && leafDesc.Message() != nil {
		fullName := string(leafDesc.Message().FullName())
		synthField.MessageName = fullName
		if wk, ok := wrapperInnerKind(fullName); ok {
			synthField.IsWrapper = true
			synthField.WrapperKind = wk
		}
	}

	return synthField
}

func swiftHasFieldExpr(recv string, fd protoreflect.FieldDescriptor) string {
	if isRealOneofMember(fd) {
		od := fd.ContainingOneof()

		return fmt.Sprintf("({ if case %s? = %s.%s { return true }; return false }())",
			OneofDottedCaseName(fd), recv, OneofPropertyName(od))
	}
	if fd.IsMap() || fd.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("!%s.%s.isEmpty", recv, FieldPropertyName(fd))
	}
	if fd.HasPresence() {
		return fmt.Sprintf("%s.%s", recv, FieldHasName(fd))
	}

	return swiftNonZeroExpr(fmt.Sprintf("%s.%s", recv, FieldPropertyName(fd)), fd.Kind())
}

func wrapperInnerKind(fullName string) (protoreflect.Kind, bool) {
	byName := map[string]protoreflect.Kind{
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
	kind, ok := byName[fullName]

	return kind, ok
}

func swiftNonZeroExpr(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return expr
	case protoreflect.StringKind, protoreflect.BytesKind:
		return fmt.Sprintf("!%s.isEmpty", expr)
	case protoreflect.EnumKind:
		return expr + ".rawValue != 0"
	default:
		return expr + " != 0"
	}
}
