package python

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Renderer emits Python validation modules (*_validate.py and *_validate.pyi).
type Renderer struct{}

// NewRenderer returns a new Python codegen Renderer.
func NewRenderer() *Renderer { return &Renderer{} }

// Language implements codegen.Renderer.
func (*Renderer) Language() string { return codegen.LangPython }

// Render generates *_validate.py and *_validate.pyi for every eligible proto file,
// plus the embedded inline runtime package once when runtime=inline.
func (r *Renderer) Render(ctx codegen.RenderContext, files []*valir.File) error {
	msgDescByFull := indexAllMessageDescriptors(ctx, files)
	eligible := collectEligibleFiles(ctx, files)
	if len(eligible) == 0 {
		return nil
	}

	if ctx.Options.Runtime == codegen.RuntimeInline {
		err := emitInlineRuntime(ctx)
		if err != nil {
			return err
		}
	}

	for _, irFile := range eligible {
		err := r.renderFile(ctx, irFile, msgDescByFull)
		if err != nil {
			return err
		}
	}

	return nil
}

func emitInlineRuntime(ctx codegen.RenderContext) error {
	bundle, err := runtimeembed.PythonBundle()
	if err != nil {
		return fmt.Errorf("load embedded python runtime bundle: %w", err)
	}
	for _, file := range bundle.Files {
		ctx.EmitFile(file.RelPath, string(file.Content))
	}

	return nil
}

func collectEligibleFiles(ctx codegen.RenderContext, files []*valir.File) []*valir.File {
	eligible := make([]*valir.File, 0, len(files))
	for _, irFile := range files {
		if len(irFile.Messages) == 0 {
			continue
		}
		if !ctx.Options.EmitEmpty && !fileHasAnyValidation(irFile) {
			continue
		}
		eligible = append(eligible, irFile)
	}

	return eligible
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

func indexAllMessageDescriptors(
	ctx codegen.RenderContext,
	files []*valir.File,
) map[string]protoreflect.MessageDescriptor {
	out := make(map[string]protoreflect.MessageDescriptor)
	for _, fd := range ctx.FilesByPath {
		indexFileMessageDescs(fd.Messages(), out)
	}
	for _, irFile := range files {
		if irFile.Descriptor != nil {
			indexFileMessageDescs(irFile.Descriptor.Messages(), out)
		}
	}

	return out
}

func indexFileMessageDescs(
	msgs protoreflect.MessageDescriptors,
	out map[string]protoreflect.MessageDescriptor,
) {
	for idx := range msgs.Len() {
		md := msgs.Get(idx)
		if md.IsMapEntry() {
			continue
		}
		out[string(md.FullName())] = md
		indexFileMessageDescs(md.Messages(), out)
	}
}

type skipAsset struct {
	ID     string
	Fields []string
}

type extImport struct {
	ProtoPath string
	Alias     string
}

type fpAsset struct {
	ID     string
	Number int32
	Name   string
	Kind   int32
}

type pyFileEmitter struct {
	w              *codegen.TextWriter
	irFile         *valir.File
	opts           codegen.Options
	runtimeModule  string
	fileHash       string
	slugByFullName map[string]string
	msgDescByFull  map[string]protoreflect.MessageDescriptor
	skipAssets     []skipAsset
	skipVarByKey   map[string]string
	fpAssets       []fpAsset
	fpVarByKey     map[string]string
	extImports     []extImport
	extAliasByFile map[string]string
	emittedMsgs    []*valir.Message
	rulePathPrefix string
	tmpCounter     int
}

func (r *Renderer) renderFile(
	ctx codegen.RenderContext,
	irFile *valir.File,
	msgDescByFull map[string]protoreflect.MessageDescriptor,
) error {
	runtimeMod := pyPackageRuntime
	if ctx.Options.Runtime == codegen.RuntimeInline {
		runtimeMod = pyInlineRuntime
	}

	fHash := shortFileHash(irFile.Path)
	skipAssets, skipVarByKey := collectSkipAssets(irFile, fHash)
	fpAssets, fpVarByKey := collectScalarFPAssets(irFile, fHash)
	slugs := assignMessageSlugs(irFile)
	extImports, extAliasByFile := collectExternalValidatorImports(irFile, msgDescByFull, ctx.Options.EmitEmpty)
	emittedMsgs := collectEmittedMessages(irFile, ctx.Options.EmitEmpty)

	emitter := &pyFileEmitter{
		w:              codegen.NewTextWriter(pyIndentUnit),
		irFile:         irFile,
		opts:           ctx.Options,
		runtimeModule:  runtimeMod,
		fileHash:       fHash,
		slugByFullName: slugs,
		msgDescByFull:  msgDescByFull,
		skipAssets:     skipAssets,
		skipVarByKey:   skipVarByKey,
		fpAssets:       fpAssets,
		fpVarByKey:     fpVarByKey,
		extImports:     extImports,
		extAliasByFile: extAliasByFile,
		emittedMsgs:    emittedMsgs,
	}

	err := emitter.emitPythonModule()
	if err != nil {
		return err
	}
	ctx.EmitFile(pyValidatePath(irFile.Path), emitter.w.String())

	stubContent := emitter.renderTypeStub()
	ctx.EmitFile(pyStubPath(irFile.Path), stubContent)

	return nil
}

func (e *pyFileEmitter) reVar(assetID string) string {
	return assetID + "_" + e.fileHash
}

func (e *pyFileEmitter) nextVar(prefix string) string {
	e.tmpCounter++

	return fmt.Sprintf("%s%d", prefix, e.tmpCounter)
}

func (e *pyFileEmitter) withRulePrefix(prefix string, fn func()) {
	prev := e.rulePathPrefix
	e.rulePathPrefix = prev + prefix
	fn()
	e.rulePathPrefix = prev
}

func (e *pyFileEmitter) emitPb2Import() {
	emitFormattedPb2Import(e.w, e.irFile.Path)
}

func emitFormattedPb2Import(writer *codegen.TextWriter, protoPath string) {
	stmt := pyPb2ImportStmt(protoPath)
	if len(stmt) <= pyImportWrapLimit {
		writer.Line(stmt)

		return
	}
	prefix, rest, ok := strings.Cut(stmt, " import ")
	if !ok {
		writer.Line(stmt)

		return
	}
	writer.Line(prefix + " import (")
	writer.Indent()
	writer.Line(rest + ",")
	writer.Dedent()
	writer.Line(")")
}

func (e *pyFileEmitter) lineMaybeLong(line string) {
	e.w.Line(line)
}

func (e *pyFileEmitter) emitPythonModule() error {
	e.emitModuleHeader()
	e.emitCodeConstants()

	err := e.emitRegexAssets()
	if err != nil {
		return err
	}
	e.emitSkipAssets()
	e.emitScalarFPAssets()

	for _, msg := range e.emittedMsgs {
		e.emitMessage(msg)
	}
	e.emitDispatchAndEntrypoints()

	return nil
}

func (e *pyFileEmitter) emitModuleHeader() {
	e.w.Line("# Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	e.w.Linef("# source: %s", e.irFile.Path)
	e.w.Blank()
	e.w.Line("from __future__ import annotations")
	e.w.Blank()

	if len(e.extImports) > 0 {
		e.w.Line("import importlib")
	}
	if len(e.irFile.Assets.Regexes) > 0 {
		e.w.Line("import re")
	}
	e.w.Line("from collections.abc import Callable")
	e.w.Line("from typing import Any")
	e.w.Blank()
	e.w.Linef("import %s as _ev_rt", e.runtimeModule)
	if len(e.emittedMsgs) > 0 {
		e.emitPb2Import()
	}
	e.w.Blank()

	for _, ext := range e.extImports {
		e.w.Linef("%s: Any = None", ext.Alias)
		e.w.Line("try:")
		e.w.Indent()
		e.w.Linef("%s = importlib.import_module(%s)", ext.Alias, pyStringLit(pyExtValidateModuleName(ext.ProtoPath)))
		e.w.Dedent()
		e.w.Line("except ImportError:")
		e.w.Indent()
		e.w.Line("pass")
		e.w.Dedent()
		e.w.Blank()
	}

	e.w.Linef("_ev_rt.enforce_version(%d)", pyGencodeVersion)
	e.w.Blank()
}

func (e *pyFileEmitter) emitCodeConstants() {
	if len(e.irFile.ExportedCodes) == 0 {
		return
	}
	for _, cd := range e.irFile.ExportedCodes {
		e.lineMaybeLong(fmt.Sprintf("%s: str = %s", pyCodeConstName(cd.Code), pyStringLit(cd.Code)))
	}
	e.w.Blank()
}

func (e *pyFileEmitter) emitRegexAssets() error {
	if len(e.irFile.Assets.Regexes) == 0 {
		return nil
	}
	for _, ra := range e.irFile.Assets.Regexes {
		translated, err := codegen.TranslateRE2(ra.Pattern, codegen.DialectPython)
		if err != nil {
			return fmt.Errorf("translate regex %q for python: %w", ra.Pattern, err)
		}
		patLit := pyStringLit(translated.Pattern)
		flagsExpr := pyRegexFlagsExpr(translated)
		e.lineMaybeLong(fmt.Sprintf("%s = re.compile(%s%s)", e.reVar(ra.ID), patLit, flagsExpr))
	}
	e.w.Blank()

	return nil
}

func (e *pyFileEmitter) emitSkipAssets() {
	if len(e.skipAssets) == 0 {
		return
	}
	for _, sa := range e.skipAssets {
		e.lineMaybeLong(fmt.Sprintf("%s: tuple[str, ...] = %s", sa.ID, pyTupleLit(pyQuotedList(sa.Fields))))
	}
	e.w.Blank()
}

func (e *pyFileEmitter) emitScalarFPAssets() {
	if len(e.fpAssets) == 0 {
		return
	}
	for _, fa := range e.fpAssets {
		e.lineMaybeLong(fmt.Sprintf(
			"%s = _ev_rt.FieldPathElement(field_number=%d, field_name=%s, field_type=%d)",
			fa.ID, fa.Number, pyStringLit(fa.Name), fa.Kind,
		))
	}
	e.w.Blank()
}

func (e *pyFileEmitter) emitMessage(msg *valir.Message) {
	slug := e.slugByFullName[msg.FullName]
	e.emitContextTables(msg, slug)

	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored
	e.w.Linef("def _validate_%s_state(msg: Any, st: _ev_rt.ValidationState) -> None:", slug)
	e.w.Indent()
	if noRules {
		e.w.Line("return")
		e.w.Dedent()
		e.w.Blank()
		e.emitPerMessageHelpers(msg, slug, true)

		return
	}

	e.w.Line("if msg is None or st.stop():")
	e.w.Indent()
	e.w.Line("return")
	e.w.Dedent()

	hasFieldMask := msg.FieldMaskField != "" && hasMessageField(msg, msg.FieldMaskField)
	if hasFieldMask {
		e.emitFieldMaskGuardOpen(msg.FieldMaskField)
		before := e.w.Len()
		e.emitMessageStateBody(msg, slug)
		if e.w.Len() == before {
			e.w.Line("pass")
		}
		e.emitFieldMaskGuardClose()
	} else {
		e.emitMessageStateBody(msg, slug)
	}

	e.w.Dedent()
	e.w.Blank()
	e.emitPerMessageHelpers(msg, slug, false)
}

func (e *pyFileEmitter) emitFieldMaskGuardOpen(fieldName string) {
	e.w.Line("_prev_fm: tuple[str, ...] | None = None")
	e.w.Linef("if not st.field_mask and msg.HasField(%s):", pyStringLit(fieldName))
	e.w.Indent()
	e.w.Linef("_fm_paths = %s.paths", pyFieldAccess("msg", fieldName))
	e.w.Line("if _fm_paths:")
	e.w.Indent()
	e.w.Line("_prev_fm = st.set_field_mask(_fm_paths)")
	e.w.Dedent()
	e.w.Dedent()
	e.w.Line("try:")
	e.w.Indent()
}

func (e *pyFileEmitter) emitFieldMaskGuardClose() {
	e.w.Dedent()
	e.w.Line("finally:")
	e.w.Indent()
	e.w.Line("if _prev_fm is not None:")
	e.w.Indent()
	e.w.Line("st.restore_field_mask(_prev_fm)")
	e.w.Dedent()
	e.w.Dedent()
}

func (e *pyFileEmitter) emitMessageStateBody(msg *valir.Message, slug string) {
	ctxIndex := e.emitContextMaskSetup(msg, slug)
	e.emitOneofRequiredRules(msg, ctxIndex)
	msgOneofFields := e.emitMessageOneofRules(msg)

	for _, fld := range msg.Fields {
		e.emitFieldOnRecv("msg", fld, ctxIndex, msgOneofFields[fld.Name])
	}
	for _, nr := range msg.NestedRules {
		e.emitNestedFieldRule(msg, nr, ctxIndex)
	}
	for _, cr := range msg.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitContextWrapper(ctxIndex, cr.Contexts, cr.SkipContexts, cr.Shadow, func() {
			e.emitCELCheck("msg", msg.Descriptor, nil, cr, false)
		})
	}
}

func (e *pyFileEmitter) emitContextTables(msg *valir.Message, slug string) {
	if len(msg.ContextNames) == 0 {
		return
	}
	e.lineMaybeLong(fmt.Sprintf("_ev_ctx_%s: tuple[str, ...] = %s", slug, pyTupleLit(pyQuotedList(msg.ContextNames))))
	if len(msg.DefaultContexts) > 0 {
		e.lineMaybeLong(fmt.Sprintf("_ev_def_ctx_%s: tuple[str, ...] = %s", slug, pyTupleLit(pyQuotedList(msg.DefaultContexts))))
	}
	e.w.Blank()
}

func (e *pyFileEmitter) emitContextMaskSetup(msg *valir.Message, slug string) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, cn := range msg.ContextNames {
		ctxIndex[cn] = uint(idx)
	}
	if len(msg.ContextNames) > 0 {
		defExpr := "()"
		if len(msg.DefaultContexts) > 0 {
			defExpr = "_ev_def_ctx_" + slug
		}
		e.w.Linef("_ctx_mask = _ev_rt.resolve_context_mask(st.contexts, %s, _ev_ctx_%s)", defExpr, slug)
		e.w.Line("_ = _ctx_mask")
	}

	return ctxIndex
}

func (e *pyFileEmitter) emitPerMessageHelpers(msg *valir.Message, slug string, noRules bool) {
	qualType := "_pb2." + pyMessageQualName(msg)

	e.w.Linef("def validate_%s(msg: %s) -> None:", slug, qualType)
	e.w.Indent()
	if noRules {
		e.w.Line("return")
	} else {
		e.w.Line("st = _ev_rt.ValidationState(_ev_rt.DEFAULT_FAIL_FAST_OPTIONS)")
		e.w.Linef("_validate_%s_state(msg, st)", slug)
		e.w.Line("st.raise_if_error()")
	}
	e.w.Dedent()
	e.w.Blank()

	e.w.Linef("def validate_all_%s(msg: %s) -> None:", slug, qualType)
	e.w.Indent()
	if noRules {
		e.w.Line("return")
	} else {
		e.w.Line("st = _ev_rt.ValidationState(_ev_rt.DEFAULT_ALL_OPTIONS)")
		e.w.Linef("_validate_%s_state(msg, st)", slug)
		e.w.Line("st.raise_if_error()")
	}
	e.w.Dedent()
	e.w.Blank()

	e.w.Linef("def validate_%s_with_options(msg: %s, options: _ev_rt.ValidateOptions | None = None) -> None:", slug, qualType)
	e.w.Indent()
	if noRules {
		e.w.Line("return")
	} else {
		e.w.Line("st = _ev_rt.ValidationState(options)")
		e.w.Linef("_validate_%s_state(msg, st)", slug)
		e.w.Line("st.raise_if_error()")
	}
	e.w.Dedent()
	e.w.Blank()
}

func (e *pyFileEmitter) emitDispatchAndEntrypoints() {
	e.emitValidatorRegistry()
	e.emitValidateWithStateEntrypoint()
	e.emitPublicEntrypoints()
}

func (e *pyFileEmitter) emitValidatorRegistry() {
	e.w.Line("_VALIDATORS: dict[type[Any], Callable[[Any, _ev_rt.ValidationState], None]] = {")
	e.w.Indent()
	for _, msg := range e.emittedMsgs {
		slug := e.slugByFullName[msg.FullName]
		e.w.Linef("_pb2.%s: _validate_%s_state,", pyMessageQualName(msg), slug)
	}
	e.w.Dedent()
	e.w.Line("}")
	e.w.Blank()
}

func (e *pyFileEmitter) emitValidateWithStateEntrypoint() {
	e.w.Line("def validate_with_state(msg: Any, state: _ev_rt.ValidationState) -> None:")
	e.w.Indent()
	e.w.Line("if msg is None or state.stop():")
	e.w.Indent()
	e.w.Line("return")
	e.w.Dedent()
	e.w.Line("fn = _VALIDATORS.get(type(msg))")
	e.w.Line("if fn is not None:")
	e.w.Indent()
	e.w.Line("fn(msg, state)")
	e.w.Dedent()
	e.w.Dedent()
	e.w.Blank()
}

func (e *pyFileEmitter) emitPublicEntrypoints() {
	e.w.Line("def validate(msg: Any) -> None:")
	e.w.Indent()
	e.w.Line("validate_with_options(msg, _ev_rt.DEFAULT_FAIL_FAST_OPTIONS)")
	e.w.Dedent()
	e.w.Blank()

	e.w.Line("def validate_all(msg: Any) -> None:")
	e.w.Indent()
	e.w.Line("validate_with_options(msg, _ev_rt.DEFAULT_ALL_OPTIONS)")
	e.w.Dedent()
	e.w.Blank()

	e.w.Line("def validate_with_options(msg: Any, options: _ev_rt.ValidateOptions | None = None) -> None:")
	e.w.Indent()
	e.w.Line("fn = _VALIDATORS.get(type(msg))")
	e.w.Line("if fn is None:")
	e.w.Indent()
	e.w.Line(`raise TypeError(f"no validator registered for message type {type(msg).__qualname__}")`)
	e.w.Dedent()
	e.w.Line("st = _ev_rt.ValidationState(options)")
	e.w.Line("fn(msg, st)")
	e.w.Line("st.raise_if_error()")
	e.w.Dedent()
}

func (e *pyFileEmitter) renderTypeStub() string {
	stub := codegen.NewTextWriter(pyIndentUnit)
	stub.Line("# Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	stub.Linef("# source: %s", e.irFile.Path)
	stub.Blank()

	emitStubTypingImports(stub, len(e.irFile.ExportedCodes) > 0, len(e.emittedMsgs) > 0)
	stub.Linef("import %s as _ev_rt", e.runtimeModule)
	if len(e.emittedMsgs) > 0 {
		emitFormattedPb2Import(stub, e.irFile.Path)
	}
	stub.Blank()

	for _, cd := range e.irFile.ExportedCodes {
		stub.Linef("%s: Final[str]", pyCodeConstName(cd.Code))
	}
	if len(e.irFile.ExportedCodes) > 0 {
		stub.Blank()
	}

	msgUnion := emitStubMessageUnion(stub, e.emittedMsgs)
	stub.Linef("def validate(msg: %s) -> None: ...", msgUnion)
	stub.Linef("def validate_all(msg: %s) -> None: ...", msgUnion)
	stub.Linef("def validate_with_options(msg: %s, options: _ev_rt.ValidateOptions | None = None) -> None: ...", msgUnion)
	stub.Linef("def validate_with_state(msg: %s, state: _ev_rt.ValidationState) -> None: ...", msgUnion)
	stub.Blank()

	for _, msg := range e.emittedMsgs {
		slug := e.slugByFullName[msg.FullName]
		qualType := "_pb2." + pyMessageQualName(msg)
		stub.Linef("def validate_%s(msg: %s) -> None: ...", slug, qualType)
		stub.Linef("def validate_all_%s(msg: %s) -> None: ...", slug, qualType)
		stub.Linef("def validate_%s_with_options(msg: %s, options: _ev_rt.ValidateOptions | None = None) -> None: ...", slug, qualType)
	}

	return stub.String()
}

func emitStubTypingImports(stub *codegen.TextWriter, hasCodes, hasMsgs bool) {
	var parts []string
	if !hasMsgs {
		parts = append(parts, "Any")
	}
	if hasCodes {
		parts = append(parts, "Final")
	}
	if hasMsgs {
		parts = append(parts, "TypeAlias")
	}
	if len(parts) > 0 {
		stub.Linef("from typing import %s", strings.Join(parts, ", "))
		stub.Blank()
	}
}

func emitStubMessageUnion(stub *codegen.TextWriter, msgs []*valir.Message) string {
	if len(msgs) == 0 {
		return "Any"
	}
	types := make([]string, len(msgs))
	for idx, msg := range msgs {
		types[idx] = "_pb2." + pyMessageQualName(msg)
	}
	stub.Line("ValidatableMessage: TypeAlias = (")
	stub.Indent()
	for idx, typ := range types {
		if idx == 0 {
			stub.Line(typ)
		} else {
			stub.Line("| " + typ)
		}
	}
	stub.Dedent()
	stub.Line(")")
	stub.Blank()

	return "ValidatableMessage"
}

func collectEmittedMessages(file *valir.File, emitEmpty bool) []*valir.Message {
	var out []*valir.Message
	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		if msg.HasValidation || emitEmpty {
			out = append(out, msg)
		}
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range file.Messages {
		walk(msg)
	}

	return out
}

func hasMessageField(msg *valir.Message, fieldName string) bool {
	for _, fld := range msg.Fields {
		if fld.Name == fieldName {
			return true
		}
	}

	return false
}

func collectExternalValidatorImports(
	irFile *valir.File,
	msgDescByFull map[string]protoreflect.MessageDescriptor,
	emitEmpty bool,
) ([]extImport, map[string]string) {
	pathsSet := make(map[string]struct{})
	addIfExternal := func(msgName string) {
		if extPath := resolveExternalProtoPath(irFile.Path, msgName, msgDescByFull); extPath != "" {
			pathsSet[extPath] = struct{}{}
		}
	}

	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		if isActiveValidatedMsg(msg, emitEmpty) {
			collectMessageExternalPaths(msg, addIfExternal)
		}
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range irFile.Messages {
		walk(msg)
	}

	return finalizeExtImports(pathsSet)
}

func isActiveValidatedMsg(msg *valir.Message, emitEmpty bool) bool {
	return (msg.HasValidation || emitEmpty) && !msg.PGVDisabled && !msg.PGVIgnored
}

func resolveExternalProtoPath(
	selfPath, msgName string,
	msgDescByFull map[string]protoreflect.MessageDescriptor,
) string {
	if msgName == "" || isWKTLeaf(msgName) {
		return ""
	}
	if _, isWrap := isWrapperMessage(msgName); isWrap {
		return ""
	}
	md := msgDescByFull[msgName]
	if md == nil || md.ParentFile() == nil {
		return ""
	}
	extPath := md.ParentFile().Path()
	if extPath == "" || extPath == selfPath {
		return ""
	}

	return extPath
}

func collectMessageExternalPaths(msg *valir.Message, addIfExternal func(string)) {
	for _, fld := range msg.Fields {
		if !isSkippedField(fld.Rules) && fieldHasValidatedChildMsg(fld) {
			addIfExternal(fld.MessageName)
		}
	}
	for _, nr := range msg.NestedRules {
		if leafName := nestedRuleLeafMessage(nr); leafName != "" {
			addIfExternal(leafName)
		}
	}
}

func fieldHasValidatedChildMsg(fld *valir.Field) bool {
	hasNested, hasRep, hasMapVal := fieldMessageFlags(fld)

	return hasNested || hasRep || hasMapVal
}

func nestedRuleLeafMessage(nr *valir.NestedFieldRule) string {
	if len(nr.Steps) == 0 {
		return ""
	}
	leaf := nr.Steps[len(nr.Steps)-1]
	if isMsgOrGroup(leaf.Kind()) && leaf.Message() != nil {
		return string(leaf.Message().FullName())
	}

	return ""
}

func finalizeExtImports(pathsSet map[string]struct{}) ([]extImport, map[string]string) {
	paths := make([]string, 0, len(pathsSet))
	for p := range pathsSet {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	imports := make([]extImport, 0, len(paths))
	aliasByFile := make(map[string]string, len(paths))
	for idx, protoPath := range paths {
		alias := fmt.Sprintf("_ext_val_%d", idx+1)
		imports = append(imports, extImport{ProtoPath: protoPath, Alias: alias})
		aliasByFile[protoPath] = alias
	}

	return imports, aliasByFile
}
