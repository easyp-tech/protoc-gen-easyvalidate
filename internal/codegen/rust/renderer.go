package rust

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

const rustAllowAttrs = "#[allow(clippy::all, dead_code, unused_imports, unused_variables, " +
	"unused_parens, unreachable_code, non_snake_case, non_upper_case_globals)]"

// Renderer emits zero-allocation Rust validation files (<pkg>.validate.rs)
// compatible with prost / prost-build / neoeinstein-prost layout.
type Renderer struct{}

// NewRenderer constructs the Rust codegen Renderer.
func NewRenderer() *Renderer { return &Renderer{} }

// Language implements codegen.Renderer.
func (*Renderer) Language() string { return codegen.LangRust }

// Render groups eligible proto files by protobuf package (matching prost's
// per-package file layout), emits one `<pkg>.validate.rs` per package, and
// emits `easyvalidate_runtime.rs` once per request when runtime=inline.
func (r *Renderer) Render(ctx codegen.RenderContext, files []*valir.File) error {
	idx := buildRenderIndex(ctx, files)
	byPkg := groupFilesByPackage(ctx, files)
	pkgNames := codegen.SortedKeys(byPkg)
	emittedAny := false

	for _, pkgName := range pkgNames {
		pkgFiles := byPkg[pkgName]
		sort.Slice(pkgFiles, func(left, right int) bool {
			return pkgFiles[left].Path < pkgFiles[right].Path
		})
		err := r.renderPackage(ctx, pkgName, pkgFiles, idx)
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
	bundle, err := runtimeembed.RustBundle()
	if err != nil {
		return fmt.Errorf("load embedded rust runtime: %w", err)
	}
	for _, file := range bundle.Files {
		ctx.EmitFile(file.RelPath, string(file.Content))
	}

	return nil
}

func groupFilesByPackage(ctx codegen.RenderContext, files []*valir.File) map[string][]*valir.File {
	byPkg := make(map[string][]*valir.File)
	for _, irFile := range files {
		if !shouldEmitFile(ctx, irFile) {
			continue
		}
		byPkg[irFile.Package] = append(byPkg[irFile.Package], irFile)
	}

	return byPkg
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

type pkgEmitter struct {
	wr             *codegen.TextWriter
	pkgName        string
	pkgFiles       []*valir.File
	curFile        *valir.File
	opts           codegen.Options
	rtPath         string
	idx            *renderIndex
	regexFnByKey   map[string]string
	regexAssets    []regexAsset
	skipVarByKey   map[string]string
	skipAssets     []skipAsset
	pkgHash        string
	rulePathPrefix string
	tmpCounter     int
}

func (e *pkgEmitter) reFn(assetID string) string {
	key := e.curFile.Path + "::" + assetID
	if fnName, ok := e.regexFnByKey[key]; ok {
		return fnName
	}

	return "_ev_re_missing"
}

func (e *pkgEmitter) withRulePrefix(prefix string, fn func()) {
	prev := e.rulePathPrefix
	e.rulePathPrefix = prev + prefix
	fn()
	e.rulePathPrefix = prev
}

func (e *pkgEmitter) nextVar(prefix string) string {
	e.tmpCounter++

	return fmt.Sprintf("%s%d", prefix, e.tmpCounter)
}

func (r *Renderer) renderPackage(
	ctx codegen.RenderContext,
	pkgName string,
	pkgFiles []*valir.File,
	idx *renderIndex,
) error {
	pHash := shortPkgHash(pkgName)
	regexAssets, regexFnByKey, err := collectPackageRegexes(pkgFiles, pHash)
	if err != nil {
		return err
	}
	skipAssets, skipVarByKey := collectPackageSkips(pkgFiles, pHash)

	rtPath := rustPkgRuntimePath
	if ctx.Options.Runtime == codegen.RuntimeInline {
		rtPath = rustInlRuntimePath
	}

	emitter := &pkgEmitter{
		wr:           codegen.NewTextWriter(rustIndentUnit),
		pkgName:      pkgName,
		pkgFiles:     pkgFiles,
		opts:         ctx.Options,
		rtPath:       rtPath,
		idx:          idx,
		regexFnByKey: regexFnByKey,
		regexAssets:  regexAssets,
		skipVarByKey: skipVarByKey,
		skipAssets:   skipAssets,
		pkgHash:      pHash,
	}

	emitter.emitHeader()
	for _, irFile := range pkgFiles {
		emitter.curFile = irFile
		for _, msg := range irFile.Messages {
			emitter.emitMessageTree(msg)
		}
	}

	ctx.EmitFile(PackageValidateFileName(pkgName), emitter.wr.String())

	return nil
}

func collectPackageRegexes(
	pkgFiles []*valir.File,
	pkgHash string,
) ([]regexAsset, map[string]string, error) {
	var assets []regexAsset
	fnByKey := make(map[string]string)
	fnByPattern := make(map[string]string)

	for _, irFile := range pkgFiles {
		for _, rawAsset := range irFile.Assets.Regexes {
			translated, err := codegen.TranslateRE2(rawAsset.Pattern, codegen.DialectRE2)
			if err != nil {
				return nil, nil, fmt.Errorf("validate RE2 regex %q for Rust: %w", rawAsset.Pattern, err)
			}
			key := irFile.Path + "::" + rawAsset.ID
			if existing, ok := fnByPattern[translated.Pattern]; ok {
				fnByKey[key] = existing

				continue
			}
			fnName := fmt.Sprintf("_ev_re_%s_%d", pkgHash, len(assets)+1)
			fnByPattern[translated.Pattern] = fnName
			fnByKey[key] = fnName
			assets = append(assets, regexAsset{
				FnName:  fnName,
				Pattern: translated.Pattern,
			})
		}
	}

	return assets, fnByKey, nil
}

func collectPackageSkips(pkgFiles []*valir.File, pkgHash string) ([]skipAsset, map[string]string) {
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
		id := fmt.Sprintf("_EV_SKIP_%s_%d", strings.ToUpper(pkgHash), len(assets)+1)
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
	for _, irFile := range pkgFiles {
		for _, msg := range irFile.Messages {
			walk(msg)
		}
	}

	return assets, byKey
}

func (e *pkgEmitter) emitHeader() {
	e.wr.Line("// Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	for _, irFile := range e.pkgFiles {
		e.wr.Linef("// source: %s", irFile.Path)
	}
	e.wr.Blank()
	e.wr.Linef("const _: () = %s::enforce_gencode_version(%d);", e.rtPath, gencodeVer)
	e.wr.Blank()

	e.emitExportedCodes()
	e.emitHoistedAssets()
}

func (e *pkgEmitter) emitExportedCodes() {
	seen := make(map[string]struct{})
	emitted := false
	for _, irFile := range e.pkgFiles {
		for _, cd := range irFile.ExportedCodes {
			constName := rustCodeConstName(cd.Code)
			if _, dup := seen[constName]; dup {
				continue
			}
			seen[constName] = struct{}{}
			if !emitted {
				e.wr.Line("// Exported unique validation error codes.")
				emitted = true
			}
			e.wr.Line("#[allow(dead_code)]")
			e.wr.Linef("pub const %s: &str = %s;", constName, rustQuote(cd.Code))
		}
	}
	if emitted {
		e.wr.Blank()
	}
}

func (e *pkgEmitter) emitHoistedAssets() {
	for _, ra := range e.regexAssets {
		e.wr.Line("#[allow(dead_code, non_snake_case)]")
		e.wr.Line("#[inline]")
		e.wr.Linef("fn %s() -> &'static ::regex::Regex {", ra.FnName)
		e.wr.Indent()
		e.wr.Line("static RE: ::std::sync::OnceLock<::regex::Regex> = ::std::sync::OnceLock::new();")
		e.wr.Linef("RE.get_or_init(|| ::regex::Regex::new(%s).expect(\"AOT-validated RE2 pattern\"))", rustQuote(ra.Pattern))
		e.wr.Dedent()
		e.wr.Line("}")
		e.wr.Blank()
	}
	for _, sa := range e.skipAssets {
		e.wr.Line("#[allow(dead_code, non_upper_case_globals)]")
		e.wr.Linef("const %s: &[&str] = &[%s];", sa.ID, rustQuotedCSV(sa.Fields))
	}
	if len(e.skipAssets) > 0 {
		e.wr.Blank()
	}
}

func (e *pkgEmitter) emitMessageTree(msg *valir.Message) {
	e.emitMessage(msg)
	for _, nested := range msg.Nested {
		e.emitMessageTree(nested)
	}
}

func (e *pkgEmitter) emitMessage(msg *valir.Message) {
	if !msg.HasValidation && !e.opts.EmitEmpty {
		return
	}

	rustType := MessageLocalRustPath(msg.Descriptor)
	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored

	e.emitPublicImpl(rustType, noRules)
	e.emitValidatableImpl(msg, rustType, noRules)
}

func (e *pkgEmitter) emitPublicImpl(rustType string, noRules bool) {
	e.wr.Line(rustAllowAttrs)
	e.wr.Linef("impl %s {", rustType)
	e.wr.Indent()
	e.emitInherentMethod("validate", "", noRules)
	e.emitInherentMethod("validate_all", "", noRules)
	e.emitInherentMethod("validate_with_options", fmt.Sprintf("opts: &%s::ValidateOptions", e.rtPath), noRules)
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Blank()
}

func (e *pkgEmitter) emitInherentMethod(name, extraParam string, noRules bool) {
	sigParams := "&" + rustSelfIdent
	callArgs := rustSelfIdent
	if extraParam != "" {
		sigParams += ", " + extraParam
		callArgs += ", opts"
	}
	e.wr.Line("#[inline]")
	e.wr.Linef("pub fn %s(%s) -> ::core::result::Result<(), %s::ValidationError> {", name, sigParams, e.rtPath)
	e.wr.Indent()
	if noRules {
		e.wr.Line("::core::result::Result::Ok(())")
	} else {
		e.wr.Linef("<Self as %s::Validatable>::%s(%s)", e.rtPath, name, callArgs)
	}
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitValidatableImpl(msg *valir.Message, rustType string, noRules bool) {
	e.wr.Line(rustAllowAttrs)
	e.wr.Linef("impl %s::Validatable for %s {", e.rtPath, rustType)
	e.wr.Indent()
	if noRules {
		e.wr.Line("#[inline(always)]")
		e.wr.Linef("fn validate_with_state<'a>(&'a self, _st: &mut %s::ValidationState<'a>) {}", e.rtPath)
		e.wr.Dedent()
		e.wr.Line("}")
		e.wr.Blank()

		return
	}

	e.wr.Linef("fn validate_with_state<'a>(&'a self, st: &mut %s::ValidationState<'a>) {", e.rtPath)
	e.wr.Indent()
	e.wr.Line("if st.stop() {")
	e.wr.Indent()
	e.wr.Line("return;")
	e.wr.Dedent()
	e.wr.Line("}")

	fieldByName, oneofByName := indexMessageDescriptors(msg.Descriptor)
	hasFM := e.emitFieldMaskOpen(msg, fieldByName)

	ctxIndex := e.emitContextMaskSetup(msg)
	e.emitOneofRequiredRules(msg, oneofByName, ctxIndex)
	msgOneofFields := e.emitMessageOneofRules(msg, fieldByName)
	e.emitMessageBodyRules(msg, fieldByName, ctxIndex, msgOneofFields)

	if hasFM {
		e.wr.Dedent()
		e.wr.Line("};")
		e.wr.Line("_run_fm(st);")
		e.wr.Line("st.set_field_mask(_prev_fm);")
	}

	e.wr.Dedent()
	e.wr.Line("}")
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

func (e *pkgEmitter) emitFieldMaskOpen(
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
	fName := prostFieldName(fmf)
	e.wr.Line("let _prev_fm = st.field_mask();")
	e.wr.Line("if _prev_fm.is_empty() {")
	e.wr.Indent()
	if isRustOptionField(fmf) {
		e.wr.Linef("if let ::core::option::Option::Some(_fm) = self.%s.as_ref() {", fName)
		e.wr.Indent()
		e.wr.Line("if !_fm.paths.is_empty() {")
		e.wr.Indent()
		e.wr.Line("st.set_field_mask(_fm.paths.as_slice());")
		e.wr.Dedent()
		e.wr.Line("}")
		e.wr.Dedent()
		e.wr.Line("}")
	} else {
		e.wr.Linef("if !self.%s.paths.is_empty() {", fName)
		e.wr.Indent()
		e.wr.Linef("st.set_field_mask(self.%s.paths.as_slice());", fName)
		e.wr.Dedent()
		e.wr.Line("}")
	}
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Linef("let _run_fm = |st: &mut %s::ValidationState<'a>| {", e.rtPath)
	e.wr.Indent()

	return true
}

func (e *pkgEmitter) emitContextMaskSetup(msg *valir.Message) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, cn := range msg.ContextNames {
		ctxIndex[cn] = uint(idx)
	}
	if len(msg.ContextNames) > 0 {
		e.wr.Linef("const _EV_CTX: &[&str] = &[%s];", rustQuotedCSV(msg.ContextNames))
		defExpr := "&[]"
		if len(msg.DefaultContexts) > 0 {
			e.wr.Linef("const _EV_DEF_CTX: &[&str] = &[%s];", rustQuotedCSV(msg.DefaultContexts))
			defExpr = "_EV_DEF_CTX"
		}
		e.wr.Linef("let _ctx_mask = %s::resolve_context_mask(st.contexts(), %s, _EV_CTX);", e.rtPath, defExpr)
	}

	return ctxIndex
}

func (e *pkgEmitter) emitOneofRequiredRules(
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
				code, _ = valir.ResolveCode(e.curFile.CodePrefix, "", nil, "oneof.required")
			}
			errMsg := oneof.ErrorMessage
			if errMsg == "" {
				errMsg = "exactly one field is required in oneof"
			}
			oField := prostOneofFieldName(od)
			e.wr.Linef("if !st.should_skip_field(%s) && self.%s.is_none() {", rustQuote(oneof.Name), oField)
			e.wr.Indent()
			e.wr.Linef("st.push_field(0, %s, 0, 0, 0);", rustQuote(oneof.Name))
			e.wr.Linef("let _stop = st.add_violation(\"required\", \"\", %s, %s, false, false);",
				rustQuote(code), rustQuote(errMsg))
			e.wr.Line("st.pop_field();")
			e.wr.Line("if _stop { return; }")
			e.wr.Dedent()
			e.wr.Line("}")
		})
	}
}

func (e *pkgEmitter) emitMessageOneofRules(
	msg *valir.Message,
	fieldByName map[string]protoreflect.FieldDescriptor,
) map[string]bool {
	msgOneofFields := make(map[string]bool)
	for _, mo := range msg.MessageOneofs {
		cntVar := e.nextVar("_mo_cnt")
		e.wr.Linef("let mut %s: usize = 0;", cntVar)
		for _, fn := range mo.Fields {
			msgOneofFields[fn] = true
			fd := fieldByName[fn]
			if fd == nil {
				continue
			}
			e.wr.Linef("if %s { %s += 1; }", rustHasFieldExpr(rustSelfIdent, msg.Descriptor, fd), cntVar)
		}
		e.emitMessageOneofCheck(cntVar, " > 1", mo, "message.oneof", "only one of the fields may be set")
		if mo.Required {
			e.emitMessageOneofCheck(cntVar, " == 0", mo, "message.oneof.required", "at least one of the fields must be set")
		}
	}

	return msgOneofFields
}

func (e *pkgEmitter) emitMessageOneofCheck(
	cntVar, cmp string,
	mo *valir.MessageOneofRule,
	codeRuleID, defMsg string,
) {
	code := mo.Code
	if code == "" {
		code, _ = valir.ResolveCode(e.curFile.CodePrefix, "", nil, codeRuleID)
	}
	errMsg := mo.ErrorMessage
	if errMsg == "" {
		errMsg = defMsg
	}
	e.wr.Linef("if %s%s {", cntVar, cmp)
	e.wr.Indent()
	e.wr.Linef("if st.add_violation(\"message.oneof\", \"\", %s, %s, false, false) { return; }",
		rustQuote(code), rustQuote(errMsg))
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *pkgEmitter) emitMessageBodyRules(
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
		e.emitFieldOnRecv(rustSelfIdent, msg.Descriptor, fld, fd, ctxIndex, msgOneofFields[fld.Name])
	}
	for _, nr := range msg.NestedRules {
		e.emitNestedFieldRule(msg.Descriptor, nr, ctxIndex)
	}
	for _, cr := range msg.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitContextWrapper(ctxIndex, cr.Contexts, cr.SkipContexts, cr.Shadow, func() {
			e.emitCELCheck(rustSelfIdent, msg.Descriptor, nil, cr, false)
		})
	}
}

func (e *pkgEmitter) emitContextWrapper(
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
		allowsExpr := fmt.Sprintf("%s::context_allows(_ctx_mask, 0x%x_u64, 0x%x_u64)", e.rtPath, reqMask, skipMask)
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

func (e *pkgEmitter) emitNestedFieldRule(
	rootMD protoreflect.MessageDescriptor,
	nr *valir.NestedFieldRule,
	ctxIndex map[string]uint,
) {
	if nr.Rules == nil || len(nr.Steps) == 0 {
		return
	}
	curRecv := rustSelfIdent
	curMD := rootMD
	pushed := 0
	openBlocks := 0

	for idx := range len(nr.Steps) - 1 {
		stepDesc := nr.Steps[idx]
		vName := e.nextVar("_nr")
		fName := prostFieldName(stepDesc)
		switch {
		case isRealOneofMember(stepDesc):
			oneofPath := OneofEnumRustPath(curMD, stepDesc.ContainingOneof())
			oneofField := prostOneofFieldName(stepDesc.ContainingOneof())
			variant := prostOneofVariantName(stepDesc)
			e.wr.Linef("if let ::core::option::Option::Some(%s::%s(%s)) = &%s.%s {",
				oneofPath, variant, vName, curRecv, oneofField)
		case isRustOptionField(stepDesc):
			e.wr.Linef("if let ::core::option::Option::Some(%s) = %s.%s.as_ref() {", vName, curRecv, fName)
		default:
			e.wr.Linef("{ let %s = &%s.%s;", vName, curRecv, fName)
		}
		e.wr.Indent()
		openBlocks++
		e.wr.Linef("st.push_field(%d, %s, %d, 0, 0);",
			stepDesc.Number(), rustQuote(string(stepDesc.Name())), int32(stepDesc.Kind()))
		pushed++
		curRecv = vName
		curMD = stepDesc.Message()
	}

	leafDesc := nr.Steps[len(nr.Steps)-1]
	e.emitFieldOnRecv(curRecv, curMD, buildSyntheticField(leafDesc, nr.Rules), leafDesc, ctxIndex, false)

	for range pushed {
		e.wr.Line("st.pop_field();")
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
		if isWrapperMsgName(synthField.MessageName) {
			synthField.IsWrapper = true
			synthField.WrapperKind = wrapperScalarKind(synthField.MessageName)
		}
	}

	return synthField
}
