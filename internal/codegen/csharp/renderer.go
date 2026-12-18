package csharp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Renderer emits zero-reflection, NativeAOT-compatible C# (.NET 8+) partial class validators
// targeting Google.Protobuf and EasyP.Validate.Runtime.
type Renderer struct{}

// NewRenderer constructs the C# codegen Renderer.
func NewRenderer() *Renderer { return &Renderer{} }

// Language implements codegen.Renderer.
func (*Renderer) Language() string { return codegen.LangCSharp }

// Render generates one *<CSharpFileExt> file per eligible proto file, plus the canonical
// embedded EasyP.Validate.Runtime.g.cs once per request when runtime=inline.
func (r *Renderer) Render(ctx codegen.RenderContext, files []*valir.File) error {
	descIndex := buildDescriptorIndex(ctx, files)
	generatedMsgs := buildGeneratedMessageIndex(files, ctx.Options.EmitEmpty)

	emittedAny := false
	for _, irFile := range files {
		if !shouldEmitFile(ctx, irFile) {
			continue
		}
		err := r.renderFile(ctx, irFile, descIndex, generatedMsgs)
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
	bundle, err := runtimeembed.CSharpBundle()
	if err != nil {
		return fmt.Errorf("load embedded csharp runtime: %w", err)
	}
	for _, file := range bundle.Files {
		ctx.EmitFile(file.RelPath, string(file.Content))
	}

	return nil
}

func shouldEmitFile(ctx codegen.RenderContext, irFile *valir.File) bool {
	if irFile == nil || len(irFile.Messages) == 0 {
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

func buildDescriptorIndex(
	ctx codegen.RenderContext,
	files []*valir.File,
) map[string]protoreflect.MessageDescriptor {
	out := make(map[string]protoreflect.MessageDescriptor)
	for _, fd := range ctx.FilesByPath {
		indexFileMessages(fd.Messages(), out)
	}
	if ctx.Plugin != nil {
		for _, pf := range ctx.Plugin.Files {
			indexFileMessages(pf.Desc.Messages(), out)
		}
	}
	for _, irFile := range files {
		if irFile != nil && irFile.Descriptor != nil {
			indexFileMessages(irFile.Descriptor.Messages(), out)
		}
	}

	return out
}

func indexFileMessages(
	msgs protoreflect.MessageDescriptors,
	out map[string]protoreflect.MessageDescriptor,
) {
	for idx := range msgs.Len() {
		md := msgs.Get(idx)
		if md.IsMapEntry() {
			continue
		}
		out[string(md.FullName())] = md
		indexFileMessages(md.Messages(), out)
	}
}

func buildGeneratedMessageIndex(files []*valir.File, emitEmpty bool) map[string]*valir.Message {
	out := make(map[string]*valir.Message)
	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		if msg.HasValidation || emitEmpty {
			out[msg.FullName] = msg
		}
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, irFile := range files {
		if irFile == nil || len(irFile.Messages) == 0 {
			continue
		}
		if !emitEmpty && !fileHasAnyValidation(irFile) {
			continue
		}
		for _, msg := range irFile.Messages {
			walk(msg)
		}
	}

	return out
}

type hoistedAsset struct {
	name string
	decl string
}

type csEmitter struct {
	tw             *codegen.TextWriter
	irFile         *valir.File
	opts           codegen.Options
	descIndex      map[string]protoreflect.MessageDescriptor
	generatedMsgs  map[string]*valir.Message
	fileHash       string
	assetsClass    string
	regexByID      map[string]string
	usedRegexOrder []string
	usedRegexSeen  map[string]bool
	hoisted        []hoistedAsset
	hoistedByKey   map[string]string
	rulePathPrefix string
	tmpCounter     int
}

func newCSEmitter(
	irFile *valir.File,
	opts codegen.Options,
	descIndex map[string]protoreflect.MessageDescriptor,
	generatedMsgs map[string]*valir.Message,
) *csEmitter {
	fHash := shortFileHash(irFile.Path)
	regexByID := make(map[string]string, len(irFile.Assets.Regexes))
	for _, asset := range irFile.Assets.Regexes {
		regexByID[asset.ID] = asset.Pattern
	}

	return &csEmitter{
		tw:            codegen.NewTextWriter(csIndentUnit),
		irFile:        irFile,
		opts:          opts,
		descIndex:     descIndex,
		generatedMsgs: generatedMsgs,
		fileHash:      fHash,
		assetsClass:   "_EasyValidateAssets_" + fHash,
		regexByID:     regexByID,
		usedRegexSeen: make(map[string]bool),
		hoistedByKey:  make(map[string]string),
	}
}

func (r *Renderer) renderFile(
	ctx codegen.RenderContext,
	irFile *valir.File,
	descIndex map[string]protoreflect.MessageDescriptor,
	generatedMsgs map[string]*valir.Message,
) error {
	em := newCSEmitter(irFile, ctx.Options, descIndex, generatedMsgs)
	ns := Namespace(irFile.Descriptor)
	if ns != "" {
		em.tw.Indent()
	}
	for _, msg := range irFile.Messages {
		em.emitMessageTree(msg)
	}
	if ns != "" {
		em.tw.Dedent()
	}

	regexDecls, err := em.hoistRegexDecls()
	if err != nil {
		return err
	}

	fullContent := buildCSharpFile(em, ns, regexDecls)
	outPath := OutputPath(irFile.Path, ctx.Options.CSharpFileExt)
	ctx.EmitFile(outPath, fullContent)

	return nil
}

func buildCSharpFile(em *csEmitter, ns string, regexDecls []string) string {
	hdr := codegen.NewTextWriter(csIndentUnit)
	hdr.Line("// <auto-generated/>")
	hdr.Line("// Code generated by protoc-gen-easyvalidate. DO NOT EDIT.")
	hdr.Linef("// source: %s", em.irFile.Path)
	hdr.Line("#nullable enable")
	hdr.Line("#pragma warning disable 1591, 0612, 3021, 8981")
	hdr.Blank()

	if ns != "" {
		hdr.Linef("namespace %s", ns)
		hdr.Line("{")
		hdr.Indent()
	}

	hdr.Linef("internal sealed class _EasyValidateGencodeVersion_%s : %s { }", em.fileHash, rtGencodeVer1)
	hdr.Blank()

	emitExportedCodes(hdr, em.irFile)
	emitHoistedAssetsClass(hdr, em.assetsClass, regexDecls, em.hoisted)

	var out strings.Builder
	out.WriteString(hdr.String())
	out.WriteString(em.tw.String())
	if ns != "" {
		out.WriteString("}\n")
	}

	return out.String()
}

func emitExportedCodes(tw *codegen.TextWriter, irFile *valir.File) {
	if len(irFile.ExportedCodes) == 0 {
		return
	}
	clsName := CodesClassName(irFile)
	tw.Linef("/// <summary>Exported unique validation error codes declared in %s.</summary>", irFile.Path)
	tw.Linef("public static class %s", clsName)
	tw.Line("{")
	tw.Indent()
	for _, cd := range irFile.ExportedCodes {
		constName := csharpCodeConstName(cd.Code, clsName)
		tw.Linef("public const string %s = %s;", constName, codegen.FormatStringLiteral(cd.Code, codegen.LangCSharp))
	}
	tw.Dedent()
	tw.Line("}")
	tw.Blank()
}

func emitHoistedAssetsClass(tw *codegen.TextWriter, className string, regexDecls []string, assets []hoistedAsset) {
	if len(regexDecls) == 0 && len(assets) == 0 {
		return
	}
	tw.Linef("internal static class %s", className)
	tw.Line("{")
	tw.Indent()
	for _, decl := range regexDecls {
		tw.Line(decl)
	}
	for _, asset := range assets {
		tw.Line(asset.decl)
	}
	tw.Dedent()
	tw.Line("}")
	tw.Blank()
}

func (em *csEmitter) emitMessageTree(msg *valir.Message) {
	emitSelf := msg.HasValidation || em.opts.EmitEmpty
	emitDescendant := hasEmittableDescendant(msg, em.opts.EmitEmpty)
	if !emitSelf && !emitDescendant {
		return
	}

	em.openMessagePartialClass(msg.ProtoName, emitSelf)
	if emitSelf {
		em.emitMessageMembers(msg)
	}
	if emitDescendant {
		em.emitNestedTypesBlock(msg.Nested, emitSelf)
	}
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Blank()
}

func (em *csEmitter) openMessagePartialClass(protoName string, emitSelf bool) {
	clsName := escapeCSharpIdent(protoName)
	if emitSelf {
		em.tw.Linef("public sealed partial class %s : %s", clsName, rtValidatable)
	} else {
		em.tw.Linef("public sealed partial class %s", clsName)
	}
	em.tw.Line("{")
	em.tw.Indent()
}

func (em *csEmitter) emitMessageMembers(msg *valir.Message) {
	noRules := !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored
	em.emitPublicEntrypoints(noRules)
	em.emitValidateWithState(msg, noRules)
}

func (em *csEmitter) emitNestedTypesBlock(nested []*valir.Message, addLeadingBlank bool) {
	if addLeadingBlank {
		em.tw.Blank()
	}
	em.tw.Line("public static partial class Types")
	em.tw.Line("{")
	em.tw.Indent()
	for _, child := range nested {
		em.emitMessageTree(child)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func hasEmittableDescendant(msg *valir.Message, emitEmpty bool) bool {
	for _, nested := range msg.Nested {
		if nested.HasValidation || emitEmpty || hasEmittableDescendant(nested, emitEmpty) {
			return true
		}
	}

	return false
}

func (em *csEmitter) emitPublicEntrypoints(noRules bool) {
	if noRules {
		em.tw.Line("public void Validate() { }")
		em.tw.Line("public void ValidateAll() { }")
		em.tw.Linef("public void ValidateWithOptions(%s? options) { }", rtOptions)
		em.tw.Blank()

		return
	}
	em.emitEntryMethod("Validate()", rtOptions+".FailFastDefaults")
	em.emitEntryMethod("ValidateAll()", rtOptions+".CollectAllDefaults")
	em.emitEntryMethod("ValidateWithOptions("+rtOptions+"? options)", "options")
}

func (em *csEmitter) emitEntryMethod(sig, optsExpr string) {
	em.tw.Linef("public void %s", sig)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("var st = %s.Rent(%s);", rtState, optsExpr)
	em.tw.Line("try")
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Line("this.ValidateWithState(st);")
	em.tw.Line("st.ThrowIfInvalid();")
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Line("finally")
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Line("st.Release();")
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Blank()
}

func (em *csEmitter) emitValidateWithState(msg *valir.Message, noRules bool) {
	em.tw.Linef("public void ValidateWithState(%s st)", rtState)
	em.tw.Line("{")
	if noRules {
		em.tw.Line("}")

		return
	}
	em.tw.Indent()
	em.emitMessageBody(msg)
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) nextVar(prefix string) string {
	em.tmpCounter++

	return fmt.Sprintf("%s%d", prefix, em.tmpCounter)
}

func (em *csEmitter) strLit(value string) string {
	return codegen.FormatStringLiteral(value, codegen.LangCSharp)
}

func (em *csEmitter) bytesExpr(data []byte) string {
	if len(data) == 0 {
		return pbByteString + ".Empty"
	}

	return pbByteString + ".CopyFrom(" + codegen.FormatBytesLiteral(data, codegen.LangCSharp) + ")"
}

func (em *csEmitter) withRulePrefix(prefix string, body func()) {
	prev := em.rulePathPrefix
	em.rulePathPrefix = prev + prefix
	body()
	em.rulePathPrefix = prev
}

func (em *csEmitter) useRegex(assetID string) string {
	fieldName := "RE_" + strings.TrimPrefix(assetID, "_")
	if !em.usedRegexSeen[assetID] {
		em.usedRegexSeen[assetID] = true
		em.usedRegexOrder = append(em.usedRegexOrder, assetID)
	}

	return em.assetsClass + "." + fieldName
}

func (em *csEmitter) hoistStringArray(prefix string, items []string) string {
	quoted := make([]string, len(items))
	for idx, item := range items {
		quoted[idx] = em.strLit(item)
	}
	key := prefix + ":str:" + strings.Join(quoted, ",")
	if existing, ok := em.hoistedByKey[key]; ok {
		return em.assetsClass + "." + existing
	}
	name := em.nextVar(prefix)
	decl := fmt.Sprintf("internal static readonly string[] %s = new string[] { %s };", name, strings.Join(quoted, ", "))
	em.hoistedByKey[key] = name
	em.hoisted = append(em.hoisted, hoistedAsset{name: name, decl: decl})

	return em.assetsClass + "." + name
}

func (em *csEmitter) hoistBytesArray(prefix string, items [][]byte) string {
	parts := make([]string, len(items))
	for idx, item := range items {
		parts[idx] = em.bytesExpr(item)
	}
	key := prefix + ":bytes:" + strings.Join(parts, ",")
	if existing, ok := em.hoistedByKey[key]; ok {
		return em.assetsClass + "." + existing
	}
	name := em.nextVar(prefix)
	decl := fmt.Sprintf(
		"internal static readonly %s[] %s = new %s[] { %s };",
		pbByteString, name, pbByteString, strings.Join(parts, ", "),
	)
	em.hoistedByKey[key] = name
	em.hoisted = append(em.hoisted, hoistedAsset{name: name, decl: decl})

	return em.assetsClass + "." + name
}

func (em *csEmitter) hoistDurationArray(prefix string, nanos []int64) string {
	parts := make([]string, len(nanos))
	for idx, ns := range nanos {
		parts[idx] = fmt.Sprintf("%s.FromNanos(%s)", rtDuration, formatInt64Lit(ns))
	}
	key := prefix + ":dur:" + strings.Join(parts, ",")
	if existing, ok := em.hoistedByKey[key]; ok {
		return em.assetsClass + "." + existing
	}
	name := em.nextVar(prefix)
	decl := fmt.Sprintf(
		"internal static readonly %s[] %s = new %s[] { %s };",
		rtDuration, name, rtDuration, strings.Join(parts, ", "),
	)
	em.hoistedByKey[key] = name
	em.hoisted = append(em.hoisted, hoistedAsset{name: name, decl: decl})

	return em.assetsClass + "." + name
}

func (em *csEmitter) hoistRegexDecls() ([]string, error) {
	decls := make([]string, 0, len(em.usedRegexOrder))
	for _, assetID := range em.usedRegexOrder {
		rawPat := em.regexByID[assetID]
		translated, err := codegen.TranslateRE2(rawPat, codegen.DialectDotNet)
		if err != nil {
			return nil, fmt.Errorf("translate RE2 pattern %q for .NET: %w", rawPat, err)
		}
		flagsExpr := formatRegexOptions(translated)
		fieldName := "RE_" + strings.TrimPrefix(assetID, "_")
		patLit := em.strLit(translated.Pattern)
		decls = append(decls, fmt.Sprintf(
			"internal static readonly %s %s = %s.CompileRegex(%s, %s);",
			sysRegex, fieldName, rtFormats, patLit, flagsExpr,
		))
	}

	return decls, nil
}

func formatRegexOptions(tr codegen.TranslatedRegex) string {
	var flags []string
	if tr.IgnoreCase {
		flags = append(flags, sysRegexOptions+".IgnoreCase")
	}
	if tr.Multiline {
		flags = append(flags, sysRegexOptions+".Multiline")
	}
	if tr.DotAll {
		flags = append(flags, sysRegexOptions+".Singleline")
	}
	if len(flags) == 0 {
		return sysRegexOptions + ".None"
	}

	return strings.Join(flags, " | ")
}

func formatInt32Lit(val int32) string {
	const minInt32 = -2147483648
	if val == minInt32 {
		return "int.MinValue"
	}

	return strconv.Itoa(int(val))
}

func formatInt64Lit(val int64) string {
	const minInt64 = -9223372036854775808
	if val == minInt64 {
		return "long.MinValue"
	}

	return strconv.FormatInt(val, 10) + "L"
}

func formatUint32Lit(val uint32) string {
	return strconv.FormatUint(uint64(val), 10) + "U"
}

func formatUint64Lit(val uint64) string {
	return strconv.FormatUint(val, 10) + "UL"
}
