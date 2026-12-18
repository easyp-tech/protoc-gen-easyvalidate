package cpp

import (
	"fmt"
	"slices"
	"sort"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Renderer emits zero-allocation, exception-free C++20 validation headers and
// implementation files (`<base>.validate.pb.h`/`.hpp` + `<base>.validate.pb.cc`).
type Renderer struct{}

// NewRenderer constructs the C++20 codegen Renderer.
func NewRenderer() *Renderer { return &Renderer{} }

// Language implements codegen.Renderer.
func (*Renderer) Language() string { return codegen.LangCPP }

// Render emits `<base>.validate.pb<ext>` and `<base>.validate.pb.cc` for each
// eligible proto file, plus `easyvalidate_runtime<ext>` once when runtime=inline.
func (r *Renderer) Render(ctx codegen.RenderContext, files []*valir.File) error {
	idx := buildRenderIndex(ctx, files)
	ordered := collectEligibleFiles(ctx, files)
	emittedAny := false

	for _, irFile := range ordered {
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
	bundle, err := runtimeembed.CPPBundle()
	if err != nil {
		return fmt.Errorf("load embedded cpp runtime: %w", err)
	}
	targetRel := InlineRuntimeHeaderPath(ctx.Options.CPPHeaderExt)
	for _, file := range bundle.Files {
		rel := file.RelPath
		if rel == runtimeembed.CPPInlineFileName {
			rel = targetRel
		}
		ctx.EmitFile(rel, string(file.Content))
	}

	return nil
}

func collectEligibleFiles(ctx codegen.RenderContext, files []*valir.File) []*valir.File {
	out := make([]*valir.File, 0, len(files))
	for _, irFile := range files {
		if shouldEmitFile(ctx, irFile) {
			out = append(out, irFile)
		}
	}
	sort.Slice(out, func(left, right int) bool {
		return out[left].Path < out[right].Path
	})

	return out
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

type skipAsset struct {
	ID     string
	Fields []string
}

type regexAsset struct {
	FnName  string
	Pattern string
}

type fileEmitter struct {
	hdr            *codegen.TextWriter
	src            *codegen.TextWriter
	irFile         *valir.File
	opts           codegen.Options
	idx            *renderIndex
	fileHash       string
	regexFnByID    map[string]string
	regexAssets    []regexAsset
	skipVarByKey   map[string]string
	skipAssets     []skipAsset
	rulePathPrefix string
	tmpCounter     int
}

func (e *fileEmitter) reFn(assetID string) string {
	if fnName, ok := e.regexFnByID[assetID]; ok {
		return fnName
	}

	return "_ev_re_missing"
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

func (r *Renderer) renderFile(ctx codegen.RenderContext, irFile *valir.File, idx *renderIndex) error {
	fHash := shortFileHash(irFile.Path)
	regexAssets, regexFnByID, err := collectFileRegexes(irFile, fHash)
	if err != nil {
		return err
	}
	skipAssets, skipVarByKey := collectFileSkips(irFile, fHash)

	emitter := &fileEmitter{
		hdr:          codegen.NewTextWriter(cppIndentUnit),
		src:          codegen.NewTextWriter(cppIndentUnit),
		irFile:       irFile,
		opts:         ctx.Options,
		idx:          idx,
		fileHash:     fHash,
		regexFnByID:  regexFnByID,
		regexAssets:  regexAssets,
		skipVarByKey: skipVarByKey,
		skipAssets:   skipAssets,
	}

	hdrPath := ValidateHeaderPath(irFile.Path, ctx.Options.CPPHeaderExt)
	srcPath := ValidateSourcePath(irFile.Path)
	emitter.emitHeaderFile(hdrPath)
	emitter.emitSourceFile(hdrPath)

	ctx.EmitFile(hdrPath, emitter.hdr.String())
	ctx.EmitFile(srcPath, emitter.src.String())

	return nil
}

func collectFileRegexes(irFile *valir.File, fHash string) ([]regexAsset, map[string]string, error) {
	var assets []regexAsset
	fnByID := make(map[string]string)
	fnByPattern := make(map[string]string)

	for _, rawAsset := range irFile.Assets.Regexes {
		translated, err := codegen.TranslateRE2(rawAsset.Pattern, codegen.DialectRE2)
		if err != nil {
			return nil, nil, fmt.Errorf("validate RE2 regex %q for C++: %w", rawAsset.Pattern, err)
		}
		if existing, ok := fnByPattern[translated.Pattern]; ok {
			fnByID[rawAsset.ID] = existing

			continue
		}
		fnName := fmt.Sprintf("_ev_re_%s_%d", fHash, len(assets)+1)
		fnByPattern[translated.Pattern] = fnName
		fnByID[rawAsset.ID] = fnName
		assets = append(assets, regexAsset{
			FnName:  fnName,
			Pattern: translated.Pattern,
		})
	}

	return assets, fnByID, nil
}

func collectFileSkips(irFile *valir.File, fHash string) ([]skipAsset, map[string]string) {
	var assets []skipAsset
	byKey := make(map[string]string)
	add := func(fields []string) {
		if len(fields) == 0 {
			return
		}
		key := skipKey(fields)
		if _, exists := byKey[key]; exists {
			return
		}
		id := fmt.Sprintf("kEvSkip_%s_%d", fHash, len(assets)+1)
		byKey[key] = id
		assets = append(assets, skipAsset{ID: id, Fields: fields})
	}
	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		for _, fld := range msg.Fields {
			if fld.Rules != nil {
				add(fld.Rules.SkippedFields)
			}
		}
		for _, nr := range msg.NestedRules {
			if nr.Rules != nil {
				add(nr.Rules.SkippedFields)
			}
		}
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range irFile.Messages {
		walk(msg)
	}

	return assets, byKey
}

func (e *fileEmitter) emitHeaderFile(hdrPath string) {
	guard := HeaderIncludeGuard(hdrPath)
	rtHeader := cppPkgHeaderPath
	if e.opts.Runtime == codegen.RuntimeInline {
		rtHeader = InlineRuntimeHeaderPath(e.opts.CPPHeaderExt)
	}

	e.hdr.Line("// Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	e.hdr.Linef("// source: %s", e.irFile.Path)
	e.hdr.Blank()
	e.hdr.Linef("#ifndef %s", guard)
	e.hdr.Linef("#define %s", guard)
	e.hdr.Blank()
	e.hdr.Line("#include <string_view>")
	e.hdr.Blank()
	e.hdr.Linef("#include %q", ProtoHeaderPath(e.irFile.Path))
	e.hdr.Linef("#include %q", rtHeader)
	e.hdr.Blank()
	e.hdr.Linef("static_assert(%s::EnforceGencodeVersion<%d>::kOk);", cppRuntimeNS, gencodeVer)
	e.hdr.Blank()

	ns := PackageNamespace(e.irFile.Package)
	if ns != "" {
		e.hdr.Linef("namespace %s {", ns)
		e.hdr.Blank()
	}

	e.emitExportedCodeConsts()
	for _, msg := range e.irFile.Messages {
		e.emitHeaderMessageTree(msg)
	}

	if ns != "" {
		e.hdr.Linef("}  // namespace %s", ns)
		e.hdr.Blank()
	}
	e.hdr.Linef("#endif  // %s", guard)
}

func (e *fileEmitter) emitExportedCodeConsts() {
	if len(e.irFile.ExportedCodes) == 0 {
		return
	}
	e.hdr.Linef("// Exported unique validation error codes declared in %s.", e.irFile.Path)
	seen := make(map[string]struct{}, len(e.irFile.ExportedCodes))
	for _, cd := range e.irFile.ExportedCodes {
		constName := CodeConstName(cd.Code)
		if _, dup := seen[constName]; dup {
			continue
		}
		seen[constName] = struct{}{}
		e.hdr.Linef("inline constexpr std::string_view %s = %s;", constName, cppStringViewLit(cd.Code))
	}
	e.hdr.Blank()
}

func (e *fileEmitter) emitHeaderMessageTree(msg *valir.Message) {
	if msg.HasValidation || e.opts.EmitEmpty {
		e.emitHeaderMessageDecls(msg)
	}
	for _, nested := range msg.Nested {
		e.emitHeaderMessageTree(nested)
	}
}

func (e *fileEmitter) emitHeaderMessageDecls(msg *valir.Message) {
	cppType := MessageLocalCPPName(msg.Descriptor)
	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored

	e.hdr.Linef("void ValidateWithState(const %s& msg, %s::ValidationState& st);", cppType, cppRuntimeNS)
	e.hdr.Blank()

	if noRules {
		e.emitInlineNoOpEntrypoints(cppType)

		return
	}

	e.hdr.Linef("inline %s::ValidationResult Validate(const %s& msg) {", cppRuntimeNS, cppType)
	e.hdr.Indent()
	e.hdr.Linef("auto st = %s::ValidationState::FailFast();", cppRuntimeNS)
	e.hdr.Line("ValidateWithState(msg, st);")
	e.hdr.Line("return st.IntoResult();")
	e.hdr.Dedent()
	e.hdr.Line("}")
	e.hdr.Blank()

	e.hdr.Linef("inline %s::ValidationResult ValidateAll(const %s& msg) {", cppRuntimeNS, cppType)
	e.hdr.Indent()
	e.hdr.Linef("auto st = %s::ValidationState::CollectAll();", cppRuntimeNS)
	e.hdr.Line("ValidateWithState(msg, st);")
	e.hdr.Line("return st.IntoResult();")
	e.hdr.Dedent()
	e.hdr.Line("}")
	e.hdr.Blank()

	e.hdr.Linef("inline %s::ValidationResult Validate(const %s& msg, const %s::ValidateOptions& opts) {",
		cppRuntimeNS, cppType, cppRuntimeNS)
	e.hdr.Indent()
	e.hdr.Linef("%s::ValidationState st(opts);", cppRuntimeNS)
	e.hdr.Line("ValidateWithState(msg, st);")
	e.hdr.Line("return st.IntoResult();")
	e.hdr.Dedent()
	e.hdr.Line("}")
	e.hdr.Blank()
}

func (e *fileEmitter) emitInlineNoOpEntrypoints(cppType string) {
	e.hdr.Linef("inline %s::ValidationResult Validate(const %s&) noexcept {", cppRuntimeNS, cppType)
	e.hdr.Indent()
	e.hdr.Linef("return %s::ValidationResult::Ok();", cppRuntimeNS)
	e.hdr.Dedent()
	e.hdr.Line("}")
	e.hdr.Blank()

	e.hdr.Linef("inline %s::ValidationResult ValidateAll(const %s&) noexcept {", cppRuntimeNS, cppType)
	e.hdr.Indent()
	e.hdr.Linef("return %s::ValidationResult::Ok();", cppRuntimeNS)
	e.hdr.Dedent()
	e.hdr.Line("}")
	e.hdr.Blank()

	e.hdr.Linef("inline %s::ValidationResult Validate(const %s&, const %s::ValidateOptions&) noexcept {",
		cppRuntimeNS, cppType, cppRuntimeNS)
	e.hdr.Indent()
	e.hdr.Linef("return %s::ValidationResult::Ok();", cppRuntimeNS)
	e.hdr.Dedent()
	e.hdr.Line("}")
	e.hdr.Blank()
}

func (e *fileEmitter) emitSourceFile(hdrPath string) {
	e.src.Line("// Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	e.src.Linef("// source: %s", e.irFile.Path)
	e.src.Blank()
	e.src.Linef("#include %q", hdrPath)
	e.src.Blank()
	e.src.Lines(
		"#include <array>",
		"#include <cmath>",
		"#include <cstddef>",
		"#include <cstdint>",
		"#include <limits>",
		"#include <span>",
		"#include <string>",
		"#include <string_view>",
		"#include <unordered_map>",
		"#include <vector>",
	)
	e.src.Blank()

	extraHeaders := e.collectCrossFileValidatorIncludes()
	for _, inc := range extraHeaders {
		e.src.Linef("#include %q", inc)
	}
	if len(extraHeaders) > 0 {
		e.src.Blank()
	}

	e.emitHoistedSourceAssets()

	ns := PackageNamespace(e.irFile.Package)
	if ns != "" {
		e.src.Linef("namespace %s {", ns)
		e.src.Blank()
	}

	for _, msg := range e.irFile.Messages {
		e.emitSourceMessageTree(msg)
	}

	if ns != "" {
		e.src.Linef("}  // namespace %s", ns)
	}
}

func (e *fileEmitter) collectCrossFileValidatorIncludes() []string {
	seen := make(map[string]struct{})
	addMD := func(subMD protoreflect.MessageDescriptor) {
		if !e.shouldEmitSubMessageCall(subMD) {
			return
		}
		subPath := subMD.ParentFile().Path()
		if subPath == "" || subPath == e.irFile.Path {
			return
		}
		seen[ValidateHeaderPath(subPath, e.opts.CPPHeaderExt)] = struct{}{}
	}

	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		if msg.HasValidation && !msg.PGVDisabled && !msg.PGVIgnored {
			e.collectMsgSubIncludes(msg, addMD)
		}
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range e.irFile.Messages {
		walk(msg)
	}

	out := make([]string, 0, len(seen))
	for inc := range seen {
		out = append(out, inc)
	}
	sort.Strings(out)

	return out
}

func (e *fileEmitter) collectMsgSubIncludes(msg *valir.Message, addMD func(protoreflect.MessageDescriptor)) {
	for _, fld := range msg.Fields {
		collectFieldSubIncludes(fld, addMD)
	}
	for _, nr := range msg.NestedRules {
		if nr.Rules != nil && len(nr.Steps) > 0 {
			leaf := nr.Steps[len(nr.Steps)-1]
			collectFieldSubIncludes(buildSyntheticField(leaf, nr.Rules), addMD)
		}
	}
}

func collectFieldSubIncludes(fld *valir.Field, addMD func(protoreflect.MessageDescriptor)) {
	if fld.Rules != nil && (fld.Rules.Ignore == valir.IgnoreAlways || fld.Rules.PGVMessageSkip) {
		return
	}
	flags := computeFieldMsgFlags(fld)
	if flags.nestedMsg || (flags.repeatedMsg && !isElemIgnored(repeatedItemRulesOf(fld.Rules))) {
		addMD(fld.Descriptor.Message())
	}
	if flags.mapValMsg && !isElemIgnored(mapValueRulesOf(fld.Rules)) && fld.Descriptor.MapValue() != nil {
		addMD(fld.Descriptor.MapValue().Message())
	}
}

func (e *fileEmitter) emitHoistedSourceAssets() {
	if len(e.regexAssets) == 0 && len(e.skipAssets) == 0 {
		return
	}
	e.src.Line("namespace {")
	e.src.Blank()
	for _, ra := range e.regexAssets {
		e.src.Linef("[[maybe_unused]] const %s::CompiledRegex& %s() {", cppRuntimeNS, ra.FnName)
		e.src.Indent()
		e.src.Linef("static const %s::CompiledRegex kRe(%s);", cppRuntimeNS, cppStringViewLit(ra.Pattern))
		e.src.Line("return kRe;")
		e.src.Dedent()
		e.src.Line("}")
		e.src.Blank()
	}
	for _, sa := range e.skipAssets {
		e.src.Linef("[[maybe_unused]] inline constexpr std::array<std::string_view, %d> %s = {%s};",
			len(sa.Fields), sa.ID, cppStringViewCSV(sa.Fields))
	}
	if len(e.skipAssets) > 0 {
		e.src.Blank()
	}
	e.src.Line("}  // namespace")
	e.src.Blank()
}

func (e *fileEmitter) emitSourceMessageTree(msg *valir.Message) {
	if msg.HasValidation || e.opts.EmitEmpty {
		e.emitSourceMessage(msg)
	}
	for _, nested := range msg.Nested {
		e.emitSourceMessageTree(nested)
	}
}

func (e *fileEmitter) emitSourceMessage(msg *valir.Message) {
	cppType := MessageLocalCPPName(msg.Descriptor)
	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored
	if noRules {
		e.src.Linef("void ValidateWithState(const %s&, %s::ValidationState&) {}", cppType, cppRuntimeNS)
		e.src.Blank()

		return
	}

	e.src.Linef("void ValidateWithState(const %s& %s, %s::ValidationState& st) {", cppType, cppMsgParam, cppRuntimeNS)
	e.src.Indent()
	e.src.Linef("(void)%s;", cppMsgParam)
	e.src.Line("if (st.Stop()) {")
	e.src.Indent()
	e.src.Line("return;")
	e.src.Dedent()
	e.src.Line("}")

	fieldByName, oneofByName := indexMessageDescriptors(msg.Descriptor)
	e.emitFieldMaskGuard(msg, fieldByName)
	ctxIndex := e.emitContextMaskSetup(msg)
	e.emitOneofRequiredRules(msg, oneofByName, ctxIndex)
	msgOneofFields := e.emitMessageOneofRules(msg, fieldByName)
	e.emitMessageBodyRules(msg, fieldByName, ctxIndex, msgOneofFields)

	e.src.Dedent()
	e.src.Line("}")
	e.src.Blank()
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

func (e *fileEmitter) emitFieldMaskGuard(
	msg *valir.Message,
	fieldByName map[string]protoreflect.FieldDescriptor,
) {
	if msg.FieldMaskField == "" {
		return
	}
	fmf := fieldByName[msg.FieldMaskField]
	if fmf == nil {
		return
	}
	fName := FieldName(fmf)
	hasMethod := HasFieldMethod(fmf)
	scopeVar := e.nextVar("_fm_scope")
	e.src.Linef("const %s::ValidationState::FieldMaskScope %s(", cppRuntimeNS, scopeVar)
	e.src.Indent()
	e.src.Linef("st, (%s.%s() && %s.%s().paths_size() > 0) ? %s::StringListView::From(%s.%s().paths()) : %s::StringListView{});",
		cppMsgParam, hasMethod, cppMsgParam, fName, cppRuntimeNS, cppMsgParam, fName, cppRuntimeNS)
	e.src.Dedent()
}

func (e *fileEmitter) emitContextMaskSetup(msg *valir.Message) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, cn := range msg.ContextNames {
		ctxIndex[cn] = uint(idx)
	}
	if len(msg.ContextNames) > 0 {
		e.src.Linef("static constexpr std::array<std::string_view, %d> kEvCtx = {%s};",
			len(msg.ContextNames), cppStringViewCSV(msg.ContextNames))
		defExpr := "std::span<const std::string_view>{}"
		if len(msg.DefaultContexts) > 0 {
			e.src.Linef("static constexpr std::array<std::string_view, %d> kEvDefCtx = {%s};",
				len(msg.DefaultContexts), cppStringViewCSV(msg.DefaultContexts))
			defExpr = "kEvDefCtx"
		}
		e.src.Linef("const std::uint64_t _ctx_mask = %s::ResolveContextMask(st.contexts(), %s, kEvCtx);",
			cppRuntimeNS, defExpr)
		e.src.Line("(void)_ctx_mask;")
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
			caseMethod := OneofCaseMethod(od)
			e.src.Linef("if (!st.ShouldSkipField(%s) && %s.%s() == 0) {",
				cppStringViewLit(oneof.Name), cppMsgParam, caseMethod)
			e.src.Indent()
			e.src.Linef("const %s::ValidationState::FieldScope %s(st, 0, %s, 0, 0, 0);",
				cppRuntimeNS, e.nextVar("_fs"), cppStringViewLit(oneof.Name))
			e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, false, false)) { return; }",
				cppStringViewLit("required"), cppStringViewLit(""),
				cppStringViewLit(code), cppStringViewLit(errMsg))
			e.src.Dedent()
			e.src.Line("}")
		})
	}
}

func (e *fileEmitter) emitMessageOneofRules(
	msg *valir.Message,
	fieldByName map[string]protoreflect.FieldDescriptor,
) map[string]bool {
	msgOneofFields := make(map[string]bool)
	for _, mo := range msg.MessageOneofs {
		cntVar := e.nextVar("_mo_cnt")
		e.src.Linef("std::size_t %s = 0;", cntVar)
		for _, fn := range mo.Fields {
			msgOneofFields[fn] = true
			fd := fieldByName[fn]
			if fd == nil {
				continue
			}
			e.src.Linef("if (%s) { ++%s; }", cppHasFieldExpr(cppMsgParam, fd), cntVar)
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
	e.src.Linef("if (%s%s) {", cntVar, cmp)
	e.src.Indent()
	e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, false, false)) { return; }",
		cppStringViewLit("message.oneof"), cppStringViewLit(""),
		cppStringViewLit(code), cppStringViewLit(errMsg))
	e.src.Dedent()
	e.src.Line("}")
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
		e.emitFieldOnRecv(cppMsgParam, fld, fd, ctxIndex, msgOneofFields[fld.Name])
	}
	for _, nr := range msg.NestedRules {
		e.emitNestedFieldRule(nr, ctxIndex)
	}
	for _, cr := range msg.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitContextWrapper(ctxIndex, cr.Contexts, cr.SkipContexts, cr.Shadow, func() {
			e.emitCELCheck(cppMsgParam, msg.Descriptor, nil, cr, false)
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
		cond = "st.include_shadow()"
	}
	if reqMask != 0 || skipMask != 0 {
		allowsExpr := fmt.Sprintf("%s::ContextAllows(_ctx_mask, UINT64_C(0x%x), UINT64_C(0x%x))",
			cppRuntimeNS, reqMask, skipMask)
		if cond != "" {
			cond += " && " + allowsExpr
		} else {
			cond = allowsExpr
		}
	}
	e.src.Linef("if (%s) {", cond)
	e.src.Indent()
	body()
	e.src.Dedent()
	e.src.Line("}")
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
	curRecv := cppMsgParam
	openBlocks := 0

	for idx := range len(nr.Steps) - 1 {
		stepDesc := nr.Steps[idx]
		fName := FieldName(stepDesc)
		hasMethod := HasFieldMethod(stepDesc)
		vName := e.nextVar("_nr")
		e.src.Linef("if (%s.%s()) {", curRecv, hasMethod)
		e.src.Indent()
		openBlocks++
		e.src.Linef("const auto& %s = %s.%s();", vName, curRecv, fName)
		e.src.Linef("const %s::ValidationState::FieldScope %s(st, %d, %s, %d, 0, 0);",
			cppRuntimeNS, e.nextVar("_fs"), stepDesc.Number(),
			cppStringViewLit(string(stepDesc.Name())), int32(stepDesc.Kind()))
		curRecv = vName
	}

	leafDesc := nr.Steps[len(nr.Steps)-1]
	e.emitFieldOnRecv(curRecv, buildSyntheticField(leafDesc, nr.Rules), leafDesc, ctxIndex, false)

	for range openBlocks {
		e.src.Dedent()
		e.src.Line("}")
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
	if isMsgOrGroup(leafDesc.Kind()) && leafDesc.Message() != nil {
		synthField.MessageName = string(leafDesc.Message().FullName())
		if isWrapperMsgName(synthField.MessageName) {
			synthField.IsWrapper = true
			synthField.WrapperKind = wrapperScalarKind(synthField.MessageName)
		}
	}

	return synthField
}
