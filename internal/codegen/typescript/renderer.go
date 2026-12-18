package typescript

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	tsIndentUnit = "  "
	gencodeVer   = 1
)

// ErrUnsupportedTSTarget indicates an unsupported ts_target option value.
var ErrUnsupportedTSTarget = errors.New("unsupported TypeScript target SDK")

// Renderer emits strict TypeScript validation files (*_validate.ts) targeting
// @bufbuild/protobuf v2 via the TargetSDK abstraction.
type Renderer struct{}

// NewRenderer constructs the TypeScript codegen Renderer.
func NewRenderer() *Renderer { return &Renderer{} }

// Language implements codegen.Renderer.
func (*Renderer) Language() string { return codegen.LangTypeScript }

// Render generates one *_validate.ts per eligible proto file, plus the embedded
// _easyvalidate_runtime.ts file once per request when runtime=inline.
func (r *Renderer) Render(ctx codegen.RenderContext, files []*valir.File) error {
	sdk, err := resolveSDK(ctx.Options.TSTarget)
	if err != nil {
		return err
	}

	idx := buildRenderIndex(ctx, files)
	emittedAny := false

	for _, irFile := range files {
		if !shouldEmitFile(ctx, irFile) {
			continue
		}
		err = r.renderFile(ctx, irFile, sdk, idx)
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

func resolveSDK(target string) (*ProtobufESv2SDK, error) {
	if target == "" || target == codegen.DefaultTSTarget {
		return NewProtobufESv2SDK(), nil
	}

	return nil, fmt.Errorf("%w: %q", ErrUnsupportedTSTarget, target)
}

func emitInlineRuntime(ctx codegen.RenderContext) error {
	bundle, err := runtimeembed.TypeScriptBundle()
	if err != nil {
		return fmt.Errorf("load embedded typescript runtime: %w", err)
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
	msgDescByFullName  map[string]protoreflect.MessageDescriptor
	shapeByFullName    map[string]string
	irMsgByFullName    map[string]*valir.Message
	generatedFilePaths map[string]bool
}

func buildRenderIndex(ctx codegen.RenderContext, files []*valir.File) *renderIndex {
	idx := &renderIndex{
		msgDescByFullName:  make(map[string]protoreflect.MessageDescriptor),
		shapeByFullName:    make(map[string]string),
		irMsgByFullName:    make(map[string]*valir.Message),
		generatedFilePaths: make(map[string]bool, len(files)),
	}

	for _, fd := range ctx.FilesByPath {
		indexFileDescriptors(fd, idx)
	}
	for _, irFile := range files {
		idx.generatedFilePaths[irFile.Path] = true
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
	maps.Copy(idx.shapeByFullName, FileShapeNames(fd))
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

type subValidatorImport struct {
	ProtoPath string
	FnName    string
	Alias     string
}

type fileEmitter struct {
	wr             *codegen.TextWriter
	irFile         *valir.File
	opts           codegen.Options
	sdk            TargetSDK
	idx            *renderIndex
	skipVarByKey   map[string]string
	bytesAssets    []bytesAsset
	bytesVarByKey  map[string]string
	usedLocalTypes map[string]struct{}
	subImports     map[string]subValidatorImport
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
	key := string(data)
	if id, ok := e.bytesVarByKey[key]; ok {
		return id
	}
	id := fmt.Sprintf("_evBytes_%s_%d", e.fileHash, len(e.bytesAssets)+1)
	e.bytesVarByKey[key] = id
	e.bytesAssets = append(e.bytesAssets, bytesAsset{ID: id, Data: data})

	return id
}

func (e *fileEmitter) shapeName(md protoreflect.MessageDescriptor) string {
	if md == nil {
		return ""
	}
	if shape, ok := e.idx.shapeByFullName[string(md.FullName())]; ok {
		return shape
	}

	return safeTSIdentifier(protoTypeIdentifier(string(md.ParentFile().Package()), string(md.FullName())))
}

func (e *fileEmitter) registerSubValidator(subMD protoreflect.MessageDescriptor) string {
	subFull := string(subMD.FullName())
	fnName := "validate" + e.shapeName(subMD) + "WithState"
	targetPath := subMD.ParentFile().Path()
	if targetPath == e.irFile.Path {
		return fnName
	}
	if imp, ok := e.subImports[subFull]; ok {
		return imp.Alias
	}
	alias := fmt.Sprintf("_evSub_%d", len(e.subImports)+1)
	e.subImports[subFull] = subValidatorImport{
		ProtoPath: targetPath,
		FnName:    fnName,
		Alias:     alias,
	}

	return alias
}

func (r *Renderer) renderFile(
	ctx codegen.RenderContext,
	irFile *valir.File,
	sdk TargetSDK,
	idx *renderIndex,
) error {
	fHash := shortFileHash(irFile.Path)
	skipAssets, skipVarByKey := collectSkipAssets(irFile, fHash)

	translatedRegexes, err := translateFileRegexes(irFile.Assets.Regexes)
	if err != nil {
		return err
	}

	emitter := &fileEmitter{
		wr:             codegen.NewTextWriter(tsIndentUnit),
		irFile:         irFile,
		opts:           ctx.Options,
		sdk:            sdk,
		idx:            idx,
		skipVarByKey:   skipVarByKey,
		bytesVarByKey:  make(map[string]string),
		usedLocalTypes: make(map[string]struct{}),
		subImports:     make(map[string]subValidatorImport),
		fileHash:       fHash,
	}

	for _, msg := range irFile.Messages {
		emitter.emitMessageTree(msg)
	}

	header := buildFileHeader(emitter, translatedRegexes, skipAssets)
	ctx.EmitFile(validateOutputPath(irFile.Path), header+emitter.wr.String())

	return nil
}

type translatedRegexAsset struct {
	ID      string
	Pattern string
	Flags   string
}

func translateFileRegexes(assets []valir.RegexAsset) ([]translatedRegexAsset, error) {
	out := make([]translatedRegexAsset, 0, len(assets))
	for _, asset := range assets {
		translated, err := codegen.TranslateRE2(asset.Pattern, codegen.DialectECMA)
		if err != nil {
			return nil, fmt.Errorf("translate regex %q for TypeScript: %w", asset.Pattern, err)
		}
		out = append(out, translatedRegexAsset{
			ID:      asset.ID,
			Pattern: translated.Pattern,
			Flags:   translated.Flags,
		})
	}

	return out, nil
}

func buildFileHeader(
	emitter *fileEmitter,
	regexes []translatedRegexAsset,
	skipAssets []skipAsset,
) string {
	hdr := codegen.NewTextWriter(tsIndentUnit)
	hdr.Line("// Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	hdr.Linef("// source: %s", emitter.irFile.Path)
	hdr.Line("/* eslint-disable */")
	hdr.Blank()

	emitRuntimeImport(hdr, emitter)
	emitLocalPBImports(hdr, emitter)
	emitSubValidatorImports(hdr, emitter)
	hdr.Blank()
	hdr.Linef("%s.enforceGencodeVersion(%d);", tsRuntimeAlias, gencodeVer)
	hdr.Blank()

	emitExportedCodes(hdr, emitter.irFile)
	emitHoistedAssets(hdr, emitter, regexes, skipAssets)

	return hdr.String()
}

func emitRuntimeImport(hdr *codegen.TextWriter, emitter *fileEmitter) {
	if emitter.opts.Runtime == codegen.RuntimeInline {
		rel := relativeImportPath(emitter.irFile.Path, runtimeembed.TypeScriptInlineFileName, emitter.opts.TSImportExt)
		hdr.Linef("import * as %s from %s;", tsRuntimeAlias, tsQuote(rel))

		return
	}
	hdr.Linef("import * as %s from %s;", tsRuntimeAlias, tsQuote(tsRuntimePkg))
}

func emitLocalPBImports(hdr *codegen.TextWriter, emitter *fileEmitter) {
	if len(emitter.usedLocalTypes) == 0 {
		return
	}
	types := codegen.SortedKeys(emitter.usedLocalTypes)
	pbPath := relativeImportPath(
		emitter.irFile.Path,
		pbRelPath(emitter.irFile.Path, emitter.sdk.ProtoFileSuffix()),
		emitter.opts.TSImportExt,
	)
	hdr.Linef("import type { %s } from %s;", strings.Join(types, ", "), tsQuote(pbPath))
}

func emitSubValidatorImports(hdr *codegen.TextWriter, emitter *fileEmitter) {
	if len(emitter.subImports) == 0 {
		return
	}
	byFile := make(map[string][]subValidatorImport)
	for _, imp := range emitter.subImports {
		byFile[imp.ProtoPath] = append(byFile[imp.ProtoPath], imp)
	}
	paths := codegen.SortedKeys(byFile)
	for _, protoPath := range paths {
		items := byFile[protoPath]
		sort.Slice(items, func(left, right int) bool {
			return items[left].FnName < items[right].FnName
		})
		specs := make([]string, len(items))
		for idx, item := range items {
			specs[idx] = fmt.Sprintf("%s as %s", item.FnName, item.Alias)
		}
		rel := relativeImportPath(emitter.irFile.Path, validateOutputPath(protoPath), emitter.opts.TSImportExt)
		hdr.Linef("import { %s } from %s;", strings.Join(specs, ", "), tsQuote(rel))
	}
}

func emitExportedCodes(hdr *codegen.TextWriter, irFile *valir.File) {
	if len(irFile.ExportedCodes) == 0 {
		return
	}
	hdr.Linef("// Exported unique validation error codes declared in %s.", irFile.Path)
	for _, cd := range irFile.ExportedCodes {
		hdr.Linef("export const %s = %s;", tsCodeConstName(cd.Code), tsQuote(cd.Code))
	}
	hdr.Blank()
}

func emitHoistedAssets(
	hdr *codegen.TextWriter,
	emitter *fileEmitter,
	regexes []translatedRegexAsset,
	skipAssets []skipAsset,
) {
	if len(regexes) == 0 && len(skipAssets) == 0 && len(emitter.bytesAssets) == 0 {
		return
	}
	for _, ra := range regexes {
		hdr.Linef("const %s = new RegExp(%s, %s);",
			emitter.reVar(ra.ID), tsQuote(ra.Pattern), tsQuote(ra.Flags))
	}
	for _, sa := range skipAssets {
		hdr.Linef("const %s: readonly string[] = [%s];", sa.ID, tsQuotedCSV(sa.Fields))
	}
	for _, ba := range emitter.bytesAssets {
		hdr.Linef("const %s = %s;", ba.ID, codegen.FormatBytesLiteral(ba.Data, codegen.LangTypeScript))
	}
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

	tsType := e.shapeName(msg.Descriptor)
	e.usedLocalTypes[tsType] = struct{}{}
	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored

	e.emitContextTables(msg, tsType)
	e.emitPublicValidators(tsType, noRules)
	e.emitValidateWithState(msg, tsType, noRules)
}

func (e *fileEmitter) emitContextTables(msg *valir.Message, tsType string) {
	if len(msg.ContextNames) == 0 {
		return
	}
	e.wr.Linef("const _evCtx_%s: readonly string[] = [%s];", tsType, tsQuotedCSV(msg.ContextNames))
	if len(msg.DefaultContexts) > 0 {
		e.wr.Linef("const _evDefCtx_%s: readonly string[] = [%s];", tsType, tsQuotedCSV(msg.DefaultContexts))
	}
	e.wr.Blank()
}

func (e *fileEmitter) emitPublicValidators(tsType string, noRules bool) {
	e.emitEntrypoint(
		fmt.Sprintf("export function validate%s(%s: %s): void {", tsType, paramName(noRules, "m"), tsType),
		tsRuntimeAlias+".ValidationState.fromOptions(undefined, true)",
		tsType, noRules,
	)
	e.emitEntrypoint(
		fmt.Sprintf("export function validateAll%s(%s: %s): void {", tsType, paramName(noRules, "m"), tsType),
		tsRuntimeAlias+".ValidationState.fromOptions(undefined, false)",
		tsType, noRules,
	)
	e.emitEntrypoint(
		fmt.Sprintf("export function validate%sWithOptions(%s: %s, %s?: %s.ValidateOptions): void {",
			tsType, paramName(noRules, "m"), tsType, paramName(noRules, "opts"), tsRuntimeAlias),
		tsRuntimeAlias+".ValidationState.fromOptions(opts, true)",
		tsType, noRules,
	)
}

func paramName(unused bool, base string) string {
	if unused {
		return "_" + base
	}

	return base
}

func (e *fileEmitter) emitEntrypoint(sig, stateExpr, tsType string, noRules bool) {
	e.wr.Line(sig)
	if !noRules {
		e.wr.Indent()
		e.wr.Linef("const st = %s;", stateExpr)
		e.wr.Linef("validate%sWithState(m, st);", tsType)
		e.wr.Line("st.throwIfError();")
		e.wr.Dedent()
	}
	e.wr.Line("}")
	e.wr.Blank()
}

func (e *fileEmitter) emitValidateWithState(msg *valir.Message, tsType string, noRules bool) {
	e.wr.Linef("export function validate%sWithState(%s: %s | undefined, %s: %s.ValidationState): void {",
		tsType, paramName(noRules, "m"), tsType, paramName(noRules, "st"), tsRuntimeAlias)
	if noRules {
		e.wr.Line("}")
		e.wr.Blank()

		return
	}

	e.wr.Indent()
	e.wr.Line("if (m === undefined || st.stop()) { return; }")

	fieldByName, oneofByName := indexMessageDescriptors(msg.Descriptor)
	hasFM := e.emitFieldMaskOpen(msg, fieldByName)
	ctxIndex := e.emitContextMaskSetup(msg, tsType)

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
	readExpr := e.sdk.ReadField("m", fmf)
	pathsExpr := e.sdk.WKTExpr(wktFieldMask, readExpr)
	e.wr.Line("const _prevFM = st.cfg.fieldMask;")
	e.wr.Linef("if (st.cfg.fieldMask.length === 0 && %s !== undefined && %s.length > 0) {", readExpr, pathsExpr)
	e.wr.Indent()
	e.wr.Linef("st.cfg.fieldMask = %s;", pathsExpr)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("try {")
	e.wr.Indent()

	return true
}

func (e *fileEmitter) emitContextMaskSetup(msg *valir.Message, tsType string) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, cn := range msg.ContextNames {
		ctxIndex[cn] = uint(idx)
	}
	if len(msg.ContextNames) > 0 {
		defExpr := tsUndefinedLit
		if len(msg.DefaultContexts) > 0 {
			defExpr = "_evDefCtx_" + tsType
		}
		e.wr.Linef("const _ctxMask = %s.resolveContextMask(st.cfg.contexts, %s, _evCtx_%s);",
			tsRuntimeAlias, defExpr, tsType)
		e.wr.Line("void _ctxMask;")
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
			e.wr.Linef("if (!st.shouldSkipField(%s) && !(%s)) {", tsQuote(oneof.Name), e.sdk.HasOneof("m", od))
			e.wr.Indent()
			e.wr.Linef("st.pushField(0, %s, 0);", tsQuote(oneof.Name))
			e.wr.Linef("const _stop = st.addViolation(\"required\", \"\", %s, %s, false, false);",
				tsQuote(code), tsQuote(errMsg))
			e.wr.Line("st.popField();")
			e.wr.Line("if (_stop) { return; }")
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
		cntVar := e.nextVar("_moCnt")
		e.wr.Linef("let %s = 0;", cntVar)
		for _, fn := range mo.Fields {
			msgOneofFields[fn] = true
			fd := fieldByName[fn]
			if fd == nil {
				continue
			}
			e.wr.Linef("if (%s) { %s++; }", e.sdk.HasField("m", fd), cntVar)
		}
		e.emitMessageOneofCheck(cntVar, " > 1", mo, "message.oneof", "only one of the fields may be set")
		if mo.Required {
			e.emitMessageOneofCheck(cntVar, " === 0", mo, "message.oneof.required", "at least one of the fields must be set")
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
		tsQuote(code), tsQuote(errMsg))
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
		allowsExpr := fmt.Sprintf("%s.contextAllows(_ctxMask, 0x%xn, 0x%xn)", tsRuntimeAlias, reqMask, skipMask)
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
		vName := e.nextVar("_nr")
		e.wr.Linef("const %s = %s;", vName, e.sdk.ReadField(curRecv, stepDesc))
		e.wr.Linef("if (%s !== undefined) {", vName)
		e.wr.Indent()
		openBlocks++
		e.wr.Linef("st.pushField(%d, %s, %d);",
			stepDesc.Number(), tsQuote(string(stepDesc.Name())), int32(stepDesc.Kind()))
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

func tsQuote(str string) string {
	return codegen.FormatStringLiteral(str, codegen.LangTypeScript)
}

func tsQuotedCSV(items []string) string {
	out := make([]string, len(items))
	for idx, item := range items {
		out[idx] = tsQuote(item)
	}

	return strings.Join(out, ", ")
}
