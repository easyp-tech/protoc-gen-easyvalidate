package jvm

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/internal/codegen"
	runtimeembed "github.com/easyp-tech/protoc-gen-easyvalidate/runtime"
	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	jvmIndentUnit = "    "
	jvmLangJava   = codegen.LangJava
	jvmLangKotlin = codegen.LangKotlin
)

// Renderer emits zero-reflection Java or Kotlin validators from validated valir.File units.
type Renderer struct {
	lang string
}

// NewJavaRenderer creates a Renderer targeting Java 17+ (protobuf-java).
func NewJavaRenderer() *Renderer {
	return &Renderer{lang: jvmLangJava}
}

// NewKotlinRenderer creates a Renderer targeting Kotlin 2.0+ (protobuf-java + protobuf-kotlin).
func NewKotlinRenderer() *Renderer {
	return &Renderer{lang: jvmLangKotlin}
}

// Language implements codegen.Renderer.
func (r *Renderer) Language() string {
	return r.lang
}

// Render generates Java or Kotlin validator files (plus embedded runtime sources when runtime=inline).
func (r *Renderer) Render(ctx codegen.RenderContext, files []*valir.File) error {
	descIndex := buildDescriptorIndex(ctx, files)
	generatedMsgs := buildGeneratedMessageIndex(files, ctx.Options.EmitEmpty)

	emittedAny := false
	for _, irFile := range files {
		if !shouldEmitFile(irFile, ctx.Options.EmitEmpty) {
			continue
		}
		err := r.renderFile(ctx, irFile, descIndex, generatedMsgs)
		if err != nil {
			return err
		}
		emittedAny = true
	}

	if emittedAny && ctx.Options.Runtime == codegen.RuntimeInline {
		err := r.emitInlineRuntime(ctx)
		if err != nil {
			return err
		}
	}

	return nil
}

func (r *Renderer) renderFile(
	ctx codegen.RenderContext,
	irFile *valir.File,
	descIndex map[string]protoreflect.MessageDescriptor,
	generatedMsgs map[string]*valir.Message,
) error {
	if r.lang == jvmLangKotlin {
		return renderKotlinFile(ctx, irFile, descIndex, generatedMsgs)
	}

	return renderJavaFile(ctx, irFile, descIndex, generatedMsgs)
}

func (r *Renderer) emitInlineRuntime(ctx codegen.RenderContext) error {
	var (
		bundle runtimeembed.InlineBundle
		err    error
	)
	if r.lang == jvmLangKotlin {
		bundle, err = runtimeembed.KotlinBundle()
	} else {
		bundle, err = runtimeembed.JavaBundle()
	}
	if err != nil {
		return fmt.Errorf("load inline %s runtime bundle: %w", r.lang, err)
	}
	for _, file := range bundle.Files {
		ctx.EmitFile(file.RelPath, string(file.Content))
	}

	return nil
}

func shouldEmitFile(irFile *valir.File, emitEmpty bool) bool {
	if irFile == nil || len(irFile.Messages) == 0 {
		return false
	}

	return emitEmpty || fileHasAnyValidation(irFile)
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
		if !shouldEmitFile(irFile, emitEmpty) {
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

// jvmEmitter holds per-output-file code generation state shared by Java and Kotlin facades.
type jvmEmitter struct {
	tw             *codegen.TextWriter
	irFile         *valir.File
	opts           codegen.Options
	lang           string
	isKotlin       bool
	descIndex      map[string]protoreflect.MessageDescriptor
	generatedMsgs  map[string]*valir.Message
	regexByID      map[string]string
	usedRegexOrder []string
	usedRegexSeen  map[string]bool
	hoisted        []hoistedAsset
	hoistedByKey   map[string]string
	rulePathPrefix string
	tmpCounter     int
	emitErr        error
}

func newJVMEmitter(
	irFile *valir.File,
	opts codegen.Options,
	lang string,
	descIndex map[string]protoreflect.MessageDescriptor,
	generatedMsgs map[string]*valir.Message,
) *jvmEmitter {
	regexByID := make(map[string]string, len(irFile.Assets.Regexes))
	for _, asset := range irFile.Assets.Regexes {
		regexByID[asset.ID] = asset.Pattern
	}

	return &jvmEmitter{
		tw:            codegen.NewTextWriter(jvmIndentUnit),
		irFile:        irFile,
		opts:          opts,
		lang:          lang,
		isKotlin:      lang == jvmLangKotlin,
		descIndex:     descIndex,
		generatedMsgs: generatedMsgs,
		regexByID:     regexByID,
		usedRegexSeen: make(map[string]bool),
		hoistedByKey:  make(map[string]string),
	}
}

func (em *jvmEmitter) nextVar(prefix string) string {
	em.tmpCounter++

	return fmt.Sprintf("%s%d", prefix, em.tmpCounter)
}

func (em *jvmEmitter) strLit(value string) string {
	return codegen.FormatStringLiteral(value, em.lang)
}

func (em *jvmEmitter) bytesExpr(data []byte) string {
	if len(data) == 0 {
		return pbByteString + ".EMPTY"
	}

	return pbByteString + ".copyFrom(" + codegen.FormatBytesLiteral(data, em.lang) + ")"
}

func (em *jvmEmitter) withRulePrefix(prefix string, body func()) {
	prev := em.rulePathPrefix
	em.rulePathPrefix = prev + prefix
	body()
	em.rulePathPrefix = prev
}

func (em *jvmEmitter) useRegex(assetID string) string {
	fieldName := "RE_" + strings.TrimPrefix(assetID, "_")
	if !em.usedRegexSeen[assetID] {
		em.usedRegexSeen[assetID] = true
		em.usedRegexOrder = append(em.usedRegexOrder, assetID)
	}

	return fieldName
}

func (em *jvmEmitter) hoistStringArray(prefix string, items []string) string {
	quoted := make([]string, len(items))
	for idx, item := range items {
		quoted[idx] = em.strLit(item)
	}
	key := prefix + ":str:" + strings.Join(quoted, ",")
	if existing, ok := em.hoistedByKey[key]; ok {
		return existing
	}
	name := em.nextVar(prefix)
	var decl string
	if em.isKotlin {
		decl = fmt.Sprintf("private val %s: Array<String> = arrayOf(%s)", name, strings.Join(quoted, ", "))
	} else {
		decl = fmt.Sprintf("private static final String[] %s = new String[]{%s};", name, strings.Join(quoted, ", "))
	}
	em.hoistedByKey[key] = name
	em.hoisted = append(em.hoisted, hoistedAsset{name: name, decl: decl})

	return name
}

func (em *jvmEmitter) hoistBytesArray(prefix string, items [][]byte) string {
	parts := make([]string, len(items))
	for idx, item := range items {
		parts[idx] = em.bytesExpr(item)
	}
	key := prefix + ":bytes:" + strings.Join(parts, ",")
	if existing, ok := em.hoistedByKey[key]; ok {
		return existing
	}
	name := em.nextVar(prefix)
	var decl string
	if em.isKotlin {
		decl = fmt.Sprintf("private val %s: Array<%s> = arrayOf(%s)", name, pbByteString, strings.Join(parts, ", "))
	} else {
		decl = fmt.Sprintf("private static final %s[] %s = new %s[]{%s};", pbByteString, name, pbByteString, strings.Join(parts, ", "))
	}
	em.hoistedByKey[key] = name
	em.hoisted = append(em.hoisted, hoistedAsset{name: name, decl: decl})

	return name
}

func (em *jvmEmitter) hoistDurationArray(prefix string, nanos []int64) string {
	parts := make([]string, len(nanos))
	for idx, ns := range nanos {
		parts[idx] = fmt.Sprintf("%s.ofNanos(%s)", javaDuration, formatLongLit(ns, em.isKotlin))
	}
	key := prefix + ":dur:" + strings.Join(parts, ",")
	if existing, ok := em.hoistedByKey[key]; ok {
		return existing
	}
	name := em.nextVar(prefix)
	var decl string
	if em.isKotlin {
		decl = fmt.Sprintf("private val %s: Array<%s> = arrayOf(%s)", name, javaDuration, strings.Join(parts, ", "))
	} else {
		decl = fmt.Sprintf("private static final %s[] %s = new %s[]{%s};", javaDuration, name, javaDuration, strings.Join(parts, ", "))
	}
	em.hoistedByKey[key] = name
	em.hoisted = append(em.hoisted, hoistedAsset{name: name, decl: decl})

	return name
}

func (em *jvmEmitter) hoistRegexDecls() ([]string, error) {
	decls := make([]string, 0, len(em.usedRegexOrder))
	for _, assetID := range em.usedRegexOrder {
		rawPat := em.regexByID[assetID]
		translated, err := codegen.TranslateRE2(rawPat, codegen.DialectJava)
		if err != nil {
			return nil, fmt.Errorf("translate RE2 pattern %q for Java: %w", rawPat, err)
		}
		flagsExpr := formatPatternFlags(translated, em.isKotlin)
		fieldName := "RE_" + strings.TrimPrefix(assetID, "_")
		patLit := em.strLit(translated.Pattern)
		if em.isKotlin {
			decls = append(decls, fmt.Sprintf(
				"private val %s: %s = %s.compile(%s, %s)",
				fieldName, javaPattern, javaPattern, patLit, flagsExpr,
			))
		} else {
			decls = append(decls, fmt.Sprintf(
				"private static final %s %s = %s.compile(%s, %s);",
				javaPattern, fieldName, javaPattern, patLit, flagsExpr,
			))
		}
	}

	return decls, nil
}

func formatPatternFlags(tr codegen.TranslatedRegex, isKotlin bool) string {
	flags := []string{javaPattern + ".UNICODE_CHARACTER_CLASS"}
	if tr.IgnoreCase {
		flags = append(flags, javaPattern+".CASE_INSENSITIVE")
	}
	if tr.Multiline {
		flags = append(flags, javaPattern+".MULTILINE")
	}
	if tr.DotAll {
		flags = append(flags, javaPattern+".DOTALL")
	}
	if isKotlin {
		return strings.Join(flags, " or ")
	}

	return strings.Join(flags, " | ")
}

func (em *jvmEmitter) stmt(line string) {
	if em.isKotlin {
		em.tw.Line(line)

		return
	}
	em.tw.Line(line + ";")
}

func (em *jvmEmitter) declVar(typeName, varName, expr string) {
	if em.isKotlin {
		em.tw.Linef("val %s = %s", varName, expr)

		return
	}
	em.tw.Linef("final %s %s = %s;", typeName, varName, expr)
}

func (em *jvmEmitter) declMutableInt(varName string) {
	if em.isKotlin {
		em.tw.Linef("var %s = 0", varName)

		return
	}
	em.tw.Linef("int %s = 0;", varName)
}

func (em *jvmEmitter) emitReturn() {
	if em.isKotlin {
		em.tw.Line("return")

		return
	}
	em.tw.Line("return;")
}

func (em *jvmEmitter) emitBreak() {
	if em.isKotlin {
		em.tw.Line("break")

		return
	}
	em.tw.Line("break;")
}

func (em *jvmEmitter) emitContinue() {
	if em.isKotlin {
		em.tw.Line("continue")

		return
	}
	em.tw.Line("continue;")
}

func (em *jvmEmitter) compareUnsignedIntExpr(left, right string) string {
	if em.isKotlin {
		return fmt.Sprintf("java.lang.Integer.compareUnsigned(%s, %s)", left, right)
	}

	return fmt.Sprintf("Integer.compareUnsigned(%s, %s)", left, right)
}

func (em *jvmEmitter) compareUnsignedLongExpr(left, right string) string {
	if em.isKotlin {
		return fmt.Sprintf("java.lang.Long.compareUnsigned(%s, %s)", left, right)
	}

	return fmt.Sprintf("Long.compareUnsigned(%s, %s)", left, right)
}

func (em *jvmEmitter) toUnsignedLongFromIntExpr(expr string) string {
	if em.isKotlin {
		return fmt.Sprintf("java.lang.Integer.toUnsignedLong(%s)", expr)
	}

	return fmt.Sprintf("Integer.toUnsignedLong(%s)", expr)
}

func (em *jvmEmitter) subMessageValidatorCall(md protoreflect.MessageDescriptor, valVar string) string {
	if md == nil {
		return ""
	}
	if _, ok := em.generatedMsgs[string(md.FullName())]; !ok {
		return ""
	}
	if em.isKotlin {
		return kotlinValidatorCallExpr(md, valVar)
	}

	return javaValidatorCallExpr(md, valVar)
}

func formatIntLit(val int32, isKotlin bool) string {
	const minInt32 = -2147483648
	if val == minInt32 {
		if isKotlin {
			return "Int.MIN_VALUE"
		}

		return "Integer.MIN_VALUE"
	}

	return strconv.Itoa(int(val))
}

func formatLongLit(val int64, _ bool) string {
	const minInt64 = -9223372036854775808
	if val == minInt64 {
		return "Long.MIN_VALUE"
	}

	return strconv.FormatInt(val, 10) + "L"
}

// uint32ToInt32Bits reinterprets an unsigned 32-bit value as its two's-complement int32 bit pattern
// for Java/Kotlin int literals compared with Integer.compareUnsigned.
func uint32ToInt32Bits(val uint32) int32 {
	if val <= math.MaxInt32 {
		return int32(val)
	}

	low := val & math.MaxInt32

	return int32(low) + math.MinInt32
}

// uint64ToInt64Bits reinterprets an unsigned 64-bit value as its two's-complement int64 bit pattern
// for Java/Kotlin long literals compared with Long.compareUnsigned.
func uint64ToInt64Bits(val uint64) int64 {
	if val <= math.MaxInt64 {
		return int64(val)
	}

	low := val & math.MaxInt64

	return int64(low) + math.MinInt64
}
