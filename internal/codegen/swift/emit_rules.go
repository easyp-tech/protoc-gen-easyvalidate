package swift

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	decimalBase    = 10
	float32BitSize = 32
	float64BitSize = 64
)

func (e *fileEmitter) emitFieldOnRecv(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	ctxIndex map[string]uint,
	inMessageOneof bool,
) {
	rules := fld.Rules
	flags := computeFieldMsgFlags(fld)

	if rules == nil && !flags.any() {
		return
	}
	if rules != nil && (rules.Ignore == valir.IgnoreAlways || rules.PGVMessageSkip) {
		return
	}

	var reqCtxs, skipCtxs []string
	var shadow bool
	if rules != nil {
		reqCtxs, skipCtxs, shadow = rules.Contexts, rules.SkipContexts, rules.Shadow
	}

	e.emitContextWrapper(ctxIndex, reqCtxs, skipCtxs, shadow, func() {
		e.wr.Linef("if !state.shouldSkipField(%s) {", swiftQuote(fld.Name))
		e.wr.Indent()
		e.emitPushField(fld)

		hasSkips := rules != nil && len(rules.SkippedFields) > 0
		if hasSkips {
			e.wr.Linef("state.pushSkips(%s)", e.internStringList(rules.SkippedFields))
		}

		e.emitFieldBody(recv, fld, fd, rules, flags, inMessageOneof)

		if hasSkips {
			e.wr.Line("state.popSkips()")
		}
		e.wr.Line("state.popField()")
		e.wr.Line("if state.shouldStop { return }")
		e.wr.Dedent()
		e.wr.Line("}")
	})
}

type fieldMsgFlags struct {
	nestedMsg   bool
	repeatedMsg bool
	mapValMsg   bool
}

func (f fieldMsgFlags) any() bool {
	return f.nestedMsg || f.repeatedMsg || f.mapValMsg
}

func computeFieldMsgFlags(fld *valir.Field) fieldMsgFlags {
	isValidatedMsg := isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)

	return fieldMsgFlags{
		nestedMsg:   !fld.IsMap && fld.Cardinality != protoreflect.Repeated && isValidatedMsg,
		repeatedMsg: !fld.IsMap && fld.Cardinality == protoreflect.Repeated && isValidatedMsg,
		mapValMsg:   fld.IsMap && fld.MessageName != "" && !isWKTLeaf(fld.MessageName),
	}
}

func (e *fileEmitter) emitPushField(fld *valir.Field) {
	if fld.IsMap {
		e.wr.Linef("state.pushField(number: %d, name: %s, type: %d, keyType: %d, valueType: %d)",
			fld.Number, swiftQuote(fld.Name), int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()), int32(fld.Descriptor.MapValue().Kind()))

		return
	}
	e.wr.Linef("state.pushField(number: %d, name: %s, type: %d)", fld.Number, swiftQuote(fld.Name), int32(fld.Kind))
}

func (e *fileEmitter) emitFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	flags fieldMsgFlags,
	inMessageOneof bool,
) {
	if rules != nil && rules.Required {
		e.emitRequiredFieldBody(recv, fld, fd, rules, flags)

		return
	}

	skipCheck := buildFieldSkipCheck(recv, fld, fd, rules, inMessageOneof)
	if skipCheck != "" {
		e.wr.Linef("if %s {", skipCheck)
		e.wr.Indent()
		e.emitPresentFieldValidation(recv, fld, fd, rules, flags)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	e.emitPresentFieldValidation(recv, fld, fd, rules, flags)
}

func (e *fileEmitter) emitRequiredFieldBody(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	flags fieldMsgFlags,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, "required")
	msg := resolveMessage(rules, "required", "value is required")
	presentExpr := swiftHasFieldExpr(recv, fd)

	e.wr.Linef("if !(%s) {", presentExpr)
	e.wr.Indent()
	e.wr.Linef("_ = state.addViolation(ruleID: \"required\", rulePath: %s, code: %s, message: %s, forKey: false, shadow: %t)",
		swiftQuote(e.rulePathPrefix+"required"), swiftQuote(code), swiftQuote(msg), rules.Shadow)
	e.wr.Dedent()
	e.wr.Line("} else {")
	e.wr.Indent()
	e.emitPresentFieldValidation(recv, fld, fd, rules, flags)
	e.wr.Dedent()
	e.wr.Line("}")
}

func buildFieldSkipCheck(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	inMessageOneof bool,
) string {
	ignoreZero := shouldIgnoreZero(rules, inMessageOneof)
	pgvZeroSuffix := ""
	if ignoreZero && rules != nil && rules.PGVCompat && !isMsgOrGroup(fld.Kind) {
		pgvZeroSuffix = " && " + swiftNonZeroExpr(fmt.Sprintf("%s.%s", recv, FieldPropertyName(fd)), fld.Kind)
	}

	if fld.OneofName != "" || fld.HasPresence {
		return swiftHasFieldExpr(recv, fd) + pgvZeroSuffix
	}
	if !ignoreZero {
		return ""
	}

	return buildImplicitZeroSkipCheck(recv, fld, fd)
}

func buildImplicitZeroSkipCheck(recv string, fld *valir.Field, fd protoreflect.FieldDescriptor) string {
	read := fmt.Sprintf("%s.%s", recv, FieldPropertyName(fd))
	if fld.IsMap || fld.Cardinality == protoreflect.Repeated {
		return "!" + read + ".isEmpty"
	}
	if !isMsgOrGroup(fld.Kind) {
		return swiftNonZeroExpr(read, fld.Kind)
	}

	return ""
}

func shouldIgnoreZero(rules *valir.FieldRules, inMessageOneof bool) bool {
	if rules != nil && rules.Ignore == valir.IgnoreIfZeroValue {
		return true
	}

	return inMessageOneof && (rules == nil || rules.Ignore == valir.IgnoreUnspecified)
}

func (e *fileEmitter) emitPresentFieldValidation(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	flags fieldMsgFlags,
) {
	switch {
	case fld.IsWrapper && !fld.IsMap && fld.Cardinality != protoreflect.Repeated:
		e.emitWrapperFieldValidation(recv, fld, fd, rules)
	case fld.IsMap:
		e.emitMapFieldValidation(recv, fld, fd, rules, flags.mapValMsg)
	case fld.Cardinality == protoreflect.Repeated:
		e.emitRepeatedFieldValidation(recv, fld, fd, rules, flags.repeatedMsg)
	default:
		e.emitSingularFieldValidation(recv, fld, fd, rules, flags.nestedMsg)
	}
}

func (e *fileEmitter) emitSingularFieldValidation(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	nestedMsg bool,
) {
	hasVal := rules != nil && hasExecutableValueRules(rules)
	hasCEL := rules != nil && hasCompiledCEL(rules)
	if !hasVal && !hasCEL && !nestedMsg {
		return
	}

	valVar := e.nextVar("_v")
	e.wr.Linef("let %s = %s.%s", valVar, recv, FieldPropertyName(fd))
	if hasVal {
		e.emitValueRules(valVar, fd, rules, false)
	}
	if hasCEL {
		e.emitFieldCELRules(celCtx{thisVar: valVar, thisFD: fld.Descriptor}, rules, false)
	}
	if nestedMsg {
		e.emitSubMessageCall(valVar, fd.Message())
	}
}

func (e *fileEmitter) emitWrapperFieldValidation(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
) {
	if rules == nil || (!hasExecutableValueRules(rules) && !hasCompiledCEL(rules)) {
		return
	}
	unwrapped := e.nextVar("_w")
	e.wr.Linef("let %s = %s.%s.value", unwrapped, recv, FieldPropertyName(fd))
	cCtx := celCtx{thisVar: unwrapped, thisFD: fld.Descriptor, isUnwrap: true, unwrapKind: fld.WrapperKind}

	if rules.Ignore == valir.IgnoreIfZeroValue {
		e.wr.Linef("if %s {", swiftNonZeroExpr(unwrapped, fld.WrapperKind))
		e.wr.Indent()
		e.emitValueRules(unwrapped, fd, rules, false)
		e.emitFieldCELRules(cCtx, rules, false)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	e.emitValueRules(unwrapped, fd, rules, false)
	e.emitFieldCELRules(cCtx, rules, false)
}

func isElemIgnored(elemRules *valir.FieldRules) bool {
	return elemRules != nil && (elemRules.Ignore == valir.IgnoreAlways || elemRules.PGVMessageSkip)
}

func (e *fileEmitter) emitMapFieldValidation(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	var valRules *valir.FieldRules
	if rules != nil && rules.Map != nil {
		valRules = rules.Map.Values
	}
	effMapValMsg := hasMapValMsg && !isElemIgnored(valRules)
	valIsMsg := isMsgOrGroup(fld.Descriptor.MapValue().Kind())
	if !effMapValMsg && !hasExecutableMapRules(rules, valIsMsg) && !hasCompiledCEL(rules) {
		return
	}
	valVar := e.nextVar("_v")
	e.wr.Linef("let %s = %s.%s", valVar, recv, FieldPropertyName(fd))
	e.emitMapValidation(valVar, fld, rules, effMapValMsg)
	if rules != nil {
		e.emitFieldCELRules(celCtx{thisVar: valVar, thisFD: fld.Descriptor}, rules, false)
	}
}

func (e *fileEmitter) emitRepeatedFieldValidation(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	hasRepeatedMsg bool,
) {
	var itemRules *valir.FieldRules
	if rules != nil && rules.Repeated != nil {
		itemRules = rules.Repeated.Items
	}
	effRepMsg := hasRepeatedMsg && !isElemIgnored(itemRules)
	itemIsMsg := isMsgOrGroup(fld.Kind)
	if !effRepMsg && !hasExecutableRepeatedRules(rules, itemIsMsg) && !hasCompiledCEL(rules) {
		return
	}
	valVar := e.nextVar("_v")
	e.wr.Linef("let %s = %s.%s", valVar, recv, FieldPropertyName(fd))
	e.emitRepeatedValidation(valVar, fld, fd, rules, effRepMsg)
	if rules != nil {
		e.emitFieldCELRules(celCtx{thisVar: valVar, thisFD: fld.Descriptor}, rules, false)
	}
}

func (e *fileEmitter) emitSubMessageCall(valVar string, subMD protoreflect.MessageDescriptor) {
	if subMD == nil {
		return
	}
	subFull := string(subMD.FullName())
	if irMsg, inBatch := e.idx.irMsgByFullName[subFull]; inBatch {
		if !irMsg.HasValidation && !e.opts.EmitEmpty {
			return
		}
		e.wr.Line("if !state.shouldStop {")
		e.wr.Indent()
		e.wr.Linef("%s._evValidate(into: &state)", valVar)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	e.wr.Line("if !state.shouldStop {")
	e.wr.Indent()
	e.wr.Linef("%s(%s, into: &state)", e.rt("validateIfValidatable"), valVar)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitFieldCELRules(ctx celCtx, rules *valir.FieldRules, forKey bool) {
	for _, cr := range rules.CEL {
		if cr.Compiled != nil {
			e.emitCELCheck(ctx, cr, forKey)
		}
	}
	for _, pr := range rules.Predefined {
		for _, cr := range pr.Rules {
			if cr.Compiled != nil {
				e.emitCELCheck(ctx, cr, forKey)
			}
		}
	}
}

func (e *fileEmitter) emitValueRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	if rules == nil {
		return
	}
	if e.emitNumericValueRules(valVar, rules, forKey) {
		return
	}
	e.emitNonNumericValueRules(valVar, fd, rules, forKey)
}

func (e *fileEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
	switch {
	case rules.Float != nil:
		emitNumericRules(e, valVar, rules.Float, rules, forKey, true, true)
	case rules.Double != nil:
		emitNumericRules(e, valVar, rules.Double, rules, forKey, true, false)
	case rules.Int32 != nil:
		emitNumericRules(e, valVar, rules.Int32, rules, forKey, false, false)
	case rules.Int64 != nil:
		emitNumericRules(e, valVar, rules.Int64, rules, forKey, false, false)
	case rules.UInt32 != nil:
		emitNumericRules(e, valVar, rules.UInt32, rules, forKey, false, false)
	case rules.UInt64 != nil:
		emitNumericRules(e, valVar, rules.UInt64, rules, forKey, false, false)
	default:
		return false
	}

	return true
}

func (e *fileEmitter) emitNonNumericValueRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	switch {
	case rules.Bool != nil && rules.Bool.Const != nil:
		e.emitViolationIf(
			fmt.Sprintf("%s != %t", valVar, *rules.Bool.Const),
			"bool.const", fmt.Sprintf("value must equal %t", *rules.Bool.Const), rules, forKey,
		)
	case rules.String != nil:
		e.emitStringRules(valVar, rules.String, rules, forKey)
	case rules.Bytes != nil:
		e.emitBytesRules(valVar, rules.Bytes, rules, forKey)
	case rules.Enum != nil:
		e.emitEnumRules(valVar, fd, rules.Enum, rules, forKey)
	case rules.Any != nil:
		e.emitAnyRules(valVar, rules.Any, rules, forKey)
	case rules.Duration != nil:
		e.emitDurationRules(valVar, rules.Duration, rules, forKey)
	case rules.Timestamp != nil:
		e.emitTimestampRules(valVar, rules.Timestamp, rules, forKey)
	case rules.FieldMask != nil:
		e.emitFieldMaskRules(valVar, rules.FieldMask, rules, forKey)
	}
}

func emitNumericRules[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey, isFloat, isFloat32 bool,
) {
	prefix := num.RulePrefix
	if isFloat && num.Finite != nil && *num.Finite {
		fn := "isFinite64"
		if isFloat32 {
			fn = "isFinite32"
		}
		emitter.emitViolationIf(
			fmt.Sprintf("!%s.%s(%s)", emitter.rt("EVFormats"), fn, valVar),
			prefix+".finite", "value must be finite", parent, forKey,
		)
	}
	emitNumericConstAndBounds(emitter, valVar, num, parent, forKey)
	if len(num.In) > 0 {
		emitter.emitSwitchSetCheck(valVar, formatSwiftNumericLits(num.In), false,
			prefix+".in", "value must be in list", parent, forKey)
	}
	if len(num.NotIn) > 0 {
		emitter.emitSwitchSetCheck(valVar, formatSwiftNumericLits(num.NotIn), true,
			prefix+".not_in", "value must not be in list", parent, forKey)
	}
}

func emitNumericConstAndBounds[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Const != nil {
		lit := formatSwiftNumericLit(*num.Const)
		emitter.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			prefix+".const", fmt.Sprintf("value must equal %v", *num.Const), parent, forKey,
		)
	}
	hasLow := num.Gt != nil || num.Gte != nil
	hasHigh := num.Lt != nil || num.Lte != nil
	if hasLow && hasHigh {
		emitNumericRange(emitter, valVar, num, parent, forKey)

		return
	}
	emitNumericSingleBounds(emitter, valVar, num, parent, forKey)
}

func emitNumericRange[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit, highLit := formatSwiftNumericLit(lowVal), formatSwiftNumericLit(highVal)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	ruleSuffix := rangeRuleSuffix(lowInc, highInc)
	rulePathLeaf := prefix + ".gt"
	if lowInc {
		rulePathLeaf = prefix + ".gte"
	}
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		cond := fmt.Sprintf("!(%s %s %s && %s %s %s)", valVar, lowOp, lowLit, valVar, highOp, highLit)
		msg := fmt.Sprintf("value must be within range (%v, %v)", lowVal, highVal)
		emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix, rulePathLeaf, msg, parent, forKey)

		return
	}
	cond := fmt.Sprintf("!(%s %s %s || %s %s %s)", valVar, lowOp, lowLit, valVar, highOp, highLit)
	msg := fmt.Sprintf("value must be outside range (%v, %v)", highVal, lowVal)
	emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix+"_exclusive", rulePathLeaf, msg, parent, forKey)
}

func emitNumericSingleBounds[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s < %s)", valVar, formatSwiftNumericLit(*num.Lt)),
			prefix+".lt", fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey,
		)
	}
	if num.Lte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s <= %s)", valVar, formatSwiftNumericLit(*num.Lte)),
			prefix+".lte", fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey,
		)
	}
	if num.Gt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s > %s)", valVar, formatSwiftNumericLit(*num.Gt)),
			prefix+".gt", fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey,
		)
	}
	if num.Gte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("!(%s >= %s)", valVar, formatSwiftNumericLit(*num.Gte)),
			prefix+".gte", fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey,
		)
	}
}

func (e *fileEmitter) emitSwitchSetCheck(
	valVar string,
	caseLits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, ruleID)
	msg := resolveMessage(parent, ruleID, defMsg)
	rp := e.rulePathPrefix + ruleID

	e.wr.Linef("switch %s {", valVar)
	e.wr.Linef("case %s:", strings.Join(caseLits, ", "))
	e.wr.Indent()
	if negate {
		e.wr.Linef("if state.addViolation(ruleID: %s, rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
			swiftQuote(ruleID), swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, parent.Shadow)
	} else {
		e.wr.Line("break")
	}
	e.wr.Dedent()
	e.wr.Line("default:")
	e.wr.Indent()
	if !negate {
		e.wr.Linef("if state.addViolation(ruleID: %s, rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
			swiftQuote(ruleID), swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, parent.Shadow)
	} else {
		e.wr.Line("break")
	}
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitStringRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	e.emitStringLengthRules(valVar, str, parent, forKey)
	e.emitStringByteLengthRules(valVar, str, parent, forKey)
	e.emitStringPatternAndMatchRules(valVar, str, parent, forKey)
	e.emitStringWellKnownRules(valVar, str, parent, forKey)
}

func (e *fileEmitter) emitStringLengthRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.stringEqual(%s, %s)", e.rt("EVFormats"), valVar, swiftQuote(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len == nil && str.MinLen == nil && str.MaxLen == nil {
		return
	}
	lenVar := e.nextVar("_rlen")
	e.wr.Linef("let %s = %s.utf8Len(%s)", lenVar, e.rt("EVFormats"), valVar)
	if str.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %d", lenVar, *str.Len),
			"string.len", fmt.Sprintf("value length must be %d characters", *str.Len), parent, forKey,
		)
	}
	if str.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s < %d", lenVar, *str.MinLen),
			"string.min_len", fmt.Sprintf("value length must be at least %d characters", *str.MinLen), parent, forKey,
		)
	}
	if str.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s > %d", lenVar, *str.MaxLen),
			"string.max_len", fmt.Sprintf("value length must be at most %d characters", *str.MaxLen), parent, forKey,
		)
	}
}

func (e *fileEmitter) emitStringByteLengthRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.LenBytes == nil && str.MinBytes == nil && str.MaxBytes == nil {
		return
	}
	blenVar := e.nextVar("_blen")
	e.wr.Linef("let %s = %s.utf8ByteLen(%s)", blenVar, e.rt("EVFormats"), valVar)
	if str.LenBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %d", blenVar, *str.LenBytes),
			"string.len_bytes", fmt.Sprintf("value length must be %d bytes", *str.LenBytes), parent, forKey,
		)
	}
	if str.MinBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s < %d", blenVar, *str.MinBytes),
			"string.min_bytes", fmt.Sprintf("value length must be at least %d bytes", *str.MinBytes), parent, forKey,
		)
	}
	if str.MaxBytes != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s > %d", blenVar, *str.MaxBytes),
			"string.max_bytes", fmt.Sprintf("value length must be at most %d bytes", *str.MaxBytes), parent, forKey,
		)
	}
}

func (e *fileEmitter) emitStringPatternAndMatchRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	fmtNS := e.rt("EVFormats")
	if str.PatternAssetID != "" {
		e.emitViolationIf(
			fmt.Sprintf("!%s.matches(%s)", e.reExpr(str.PatternAssetID), valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.stringHasPrefix(%s, %s)", fmtNS, valVar, swiftQuote(*str.Prefix)),
			"string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey,
		)
	}
	if str.Suffix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.stringHasSuffix(%s, %s)", fmtNS, valVar, swiftQuote(*str.Suffix)),
			"string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey,
		)
	}
	if str.Contains != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.stringContains(%s, %s)", fmtNS, valVar, swiftQuote(*str.Contains)),
			"string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey,
		)
	}
	if str.NotContains != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.stringContains(%s, %s)", fmtNS, valVar, swiftQuote(*str.NotContains)),
			"string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *str.NotContains), parent, forKey,
		)
	}
	if len(str.In) > 0 {
		e.emitViolationIf(
			fmt.Sprintf("!%s.stringIn(%s, %s)", fmtNS, valVar, e.internStringList(str.In)),
			"string.in", "value must be in list", parent, forKey,
		)
	}
	if len(str.NotIn) > 0 {
		e.emitViolationIf(
			fmt.Sprintf("%s.stringIn(%s, %s)", fmtNS, valVar, e.internStringList(str.NotIn)),
			"string.not_in", "value must not be in list", parent, forKey,
		)
	}
}

type swiftFormatSpec struct {
	enabled bool
	rtFunc  string
	extra   string
	ruleID  string
	msg     string
	noEmpty bool
}

func stringFormatSpecs(str *valir.StringRules) []swiftFormatSpec {
	return []swiftFormatSpec{
		{str.Email, fnIsEmail, "", "string.email", "value must be a valid email address", false},
		{str.Hostname, fnIsHostname, "", "string.hostname", "value must be a valid hostname", false},
		{str.IP, "isIP", "", "string.ip", "value must be a valid IP address", false},
		{str.IPv4, "isIPv4", "", "string.ipv4", "value must be a valid IPv4 address", false},
		{str.IPv6, "isIPv6", "", "string.ipv6", "value must be a valid IPv6 address", false},
		{str.URI, "isURI", "", "string.uri", "value must be a valid URI", false},
		{str.URIRef, "isURIRef", "", "string.uri_ref", "value must be a valid URI reference", true},
		{str.Address, "isAddress", "", "string.address", "value must be a valid hostname or IP address", false},
		{str.UUID, "isUUID", "", "string.uuid", "value must be a valid UUID", false},
		{str.TUUID, "isTUUID", "", "string.tuuid", "value must be a valid trimmed UUID", false},
		{str.IPWithPrefixLen, "isIPWithPrefixLen", "", "string.ip_with_prefixlen", "value must be a valid IP with prefix length", false},
		{str.IPv4WithPrefixLn, "isIPv4WithPrefixLen", "", "string.ipv4_with_prefixlen", "value must be a valid IPv4 with prefix length", false},
		{str.IPv6WithPrefixLn, "isIPv6WithPrefixLen", "", "string.ipv6_with_prefixlen", "value must be a valid IPv6 with prefix length", false},
		{str.IPPrefix, "isIPPrefix", "", "string.ip_prefix", "value must be a valid IP network prefix", false},
		{str.IPv4Prefix, "isIPv4Prefix", "", "string.ipv4_prefix", "value must be a valid IPv4 network prefix", false},
		{str.IPv6Prefix, "isIPv6Prefix", "", "string.ipv6_prefix", "value must be a valid IPv6 network prefix", false},
		{str.HostAndPort, "isHostAndPort", ", true", "string.host_and_port", "value must be a valid host:port", false},
		{str.ULID, "isULID", "", "string.ulid", "value must be a valid ULID", false},
		{str.ProtobufFQN, "isProtobufFQN", "", "string.protobuf_fqn", "value must be a valid protobuf FQN", false},
		{str.ProtobufDotFQN, "isProtobufDotFQN", "", "string.protobuf_dot_fqn", "value must be a valid dot-prefixed protobuf FQN", false},
	}
}

func (e *fileEmitter) emitStringWellKnownRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	fmtNS := e.rt("EVFormats")
	for _, spec := range stringFormatSpecs(str) {
		if !spec.enabled {
			continue
		}
		expr := fmt.Sprintf("%s.%s(%s%s)", fmtNS, spec.rtFunc, valVar, spec.extra)
		if spec.noEmpty {
			e.emitViolationIf("!"+expr, spec.ruleID, spec.msg, parent, forKey)
		} else {
			e.emitStringFormatCheck(valVar, expr, spec.ruleID, spec.ruleID, spec.msg, parent, forKey)
		}
	}
	e.emitStringWellKnownRegex(valVar, str, parent, forKey)
}

func (e *fileEmitter) emitStringWellKnownRegex(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	strict := true
	if str.Strict != nil {
		strict = *str.Strict
	}
	fmtNS := e.rt("EVFormats")
	switch str.WellKnownRegex {
	case valir.KnownRegexUnspecified:
	case valir.KnownRegexHTTPHeaderName:
		expr := fmt.Sprintf("%s.isHTTPHeaderName(%s, %t)", fmtNS, valVar, strict)
		e.emitStringFormatCheck(valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("!%s.isHTTPHeaderValue(%s, %t)", fmtNS, valVar, strict)
		e.emitRuleViolationIf(cond, "string.well_known_regex.header_value",
			"string.well_known_regex", "value must be a valid HTTP header value", parent, forKey)
	}
}

func (e *fileEmitter) emitBytesRules(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	e.emitBytesLengthAndPattern(valVar, br, parent, forKey)
	e.emitBytesSubstringAndSet(valVar, br, parent, forKey)
	e.emitBytesWellKnown(valVar, br, parent, forKey)
}

func (e *fileEmitter) emitBytesLengthAndPattern(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.HasConst {
		cond := fmt.Sprintf("%s != %s", valVar, e.internBytes(br.Const))
		e.emitViolationIf(cond, "bytes.const", "value does not equal required bytes", parent, forKey)
	}
	if br.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("UInt64(%s.count) != %d", valVar, *br.Len),
			"bytes.len", fmt.Sprintf("value length must be %d bytes", *br.Len), parent, forKey,
		)
	}
	if br.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("UInt64(%s.count) < %d", valVar, *br.MinLen),
			"bytes.min_len", fmt.Sprintf("value length must be at least %d bytes", *br.MinLen), parent, forKey,
		)
	}
	if br.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("UInt64(%s.count) > %d", valVar, *br.MaxLen),
			"bytes.max_len", fmt.Sprintf("value length must be at most %d bytes", *br.MaxLen), parent, forKey,
		)
	}
	if br.PatternAssetID != "" {
		utf8Var := e.nextVar("_utf8")
		e.wr.Linef("guard let %s = %s.decodeUTF8Strict(%s) else {", utf8Var, e.rt("EVFormats"), valVar)
		e.wr.Indent()
		e.wr.Line(`state.setRuntimeError("value must be valid UTF-8 to apply regexp")`)
		e.wr.Line("return")
		e.wr.Dedent()
		e.wr.Line("}")
		e.emitViolationIf(
			fmt.Sprintf("!%s.matches(%s)", e.reExpr(br.PatternAssetID), utf8Var),
			"bytes.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
}

func (e *fileEmitter) emitBytesSubstringAndSet(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	fmtNS := e.rt("EVFormats")
	if br.HasPrefix {
		cond := fmt.Sprintf("!%s.bytesHasPrefix(%s, %s)", fmtNS, valVar, e.internBytes(br.Prefix))
		e.emitViolationIf(cond, "bytes.prefix", "value does not have required prefix", parent, forKey)
	}
	if br.HasSuffix {
		cond := fmt.Sprintf("!%s.bytesHasSuffix(%s, %s)", fmtNS, valVar, e.internBytes(br.Suffix))
		e.emitViolationIf(cond, "bytes.suffix", "value does not have required suffix", parent, forKey)
	}
	if br.HasContains {
		cond := fmt.Sprintf("!%s.bytesContains(%s, %s)", fmtNS, valVar, e.internBytes(br.Contains))
		e.emitViolationIf(cond, "bytes.contains", "value does not contain required bytes", parent, forKey)
	}
	if len(br.In) > 0 {
		matchVar := e.nextVar("_bin")
		e.wr.Linef("var %s = false", matchVar)
		for _, item := range br.In {
			e.wr.Linef("if %s == %s { %s = true }", valVar, e.internBytes(item), matchVar)
		}
		e.emitViolationIf("!"+matchVar, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	for _, item := range br.NotIn {
		cond := fmt.Sprintf("%s == %s", valVar, e.internBytes(item))
		e.emitViolationIf(cond, "bytes.not_in", "value must not be in forbidden list", parent, forKey)
	}
}

func (e *fileEmitter) emitBytesWellKnown(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	fmtNS := e.rt("EVFormats")
	if br.IP {
		e.emitViolationIf(fmt.Sprintf("!%s.isIPBytes(%s)", fmtNS, valVar),
			"bytes.ip", "value must be a valid IP address", parent, forKey)
	}
	if br.IPv4 {
		e.emitViolationIf(fmt.Sprintf("!%s.isIPv4Bytes(%s)", fmtNS, valVar),
			"bytes.ipv4", "value must be a valid IPv4 address", parent, forKey)
	}
	if br.IPv6 {
		e.emitViolationIf(fmt.Sprintf("!%s.isIPv6Bytes(%s)", fmtNS, valVar),
			"bytes.ipv6", "value must be a valid IPv6 address", parent, forKey)
	}
	if br.UUID {
		e.emitBytesUUIDCheck(valVar, parent, forKey)
	}
}

func (e *fileEmitter) emitBytesUUIDCheck(valVar string, parent *valir.FieldRules, forKey bool) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
	msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
	rp := e.rulePathPrefix + "bytes.uuid"
	e.wr.Linef("if %s.isEmpty {", valVar)
	e.wr.Indent()
	e.wr.Linef("if state.addViolation(ruleID: \"bytes.uuid_empty\", rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
		swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, parent.Shadow)
	e.wr.Dedent()
	e.wr.Linef("} else if !%s.isUUIDBytes(%s) {", e.rt("EVFormats"), valVar)
	e.wr.Indent()
	e.wr.Linef("if state.addViolation(ruleID: \"bytes.uuid\", rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
		swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, parent.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitEnumRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	er *valir.EnumRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	numVar := e.nextVar("_en")
	e.wr.Linef("let %s = Int32(%s.rawValue)", numVar, valVar)
	if er.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", numVar, formatSwiftInt32Lit(*er.Const)),
			"enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey,
		)
	}
	if er.DefinedOnly && fd != nil && fd.Enum() != nil {
		nums := definedEnumNumberLits(fd.Enum())
		e.emitSwitchSetCheck(numVar, nums, false, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		e.emitSwitchSetCheck(numVar, formatSwiftNumericLits(er.In), false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		e.emitSwitchSetCheck(numVar, formatSwiftNumericLits(er.NotIn), true, "enum.not_in", "value must not be in list", parent, forKey)
	}
}

func definedEnumNumberLits(ed protoreflect.EnumDescriptor) []string {
	vals := ed.Values()
	seen := make(map[int32]struct{}, vals.Len())
	nums := make([]int32, 0, vals.Len())
	for idx := range vals.Len() {
		num := int32(vals.Get(idx).Number())
		if _, dup := seen[num]; !dup {
			seen[num] = struct{}{}
			nums = append(nums, num)
		}
	}
	slices.Sort(nums)
	out := make([]string, len(nums))
	for idx, num := range nums {
		out[idx] = formatSwiftInt32Lit(num)
	}

	return out
}

func (e *fileEmitter) emitAnyRules(
	valVar string,
	ar *valir.AnyRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	tuVar := e.nextVar("_tu")
	fmtNS := e.rt("EVFormats")
	e.wr.Linef("let %s = %s.typeURL", tuVar, valVar)
	if len(ar.In) > 0 {
		e.emitViolationIf(
			fmt.Sprintf("!%s.stringIn(%s, %s)", fmtNS, tuVar, e.internStringList(ar.In)),
			"any.in", "type URL must be in allowed list", parent, forKey,
		)
	}
	if len(ar.NotIn) > 0 {
		e.emitViolationIf(
			fmt.Sprintf("%s.stringIn(%s, %s)", fmtNS, tuVar, e.internStringList(ar.NotIn)),
			"any.not_in", "type URL must not be in forbidden list", parent, forKey,
		)
	}
}

func (e *fileEmitter) emitDurationRules(
	valVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	dVar := e.nextVar("_dur")
	e.wr.Linef("let %s = %s(proto: %s)", dVar, e.rt("EVDuration"), valVar)
	if dr.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", dVar, e.formatDurationLit(*dr.Const)),
			"duration.const", "duration must equal required value", parent, forKey,
		)
	}
	hasLow := dr.Gt != nil || dr.Gte != nil
	hasHigh := dr.Lt != nil || dr.Lte != nil
	if hasLow && hasHigh {
		e.emitDurationRange(dVar, dr, parent, forKey)
	} else {
		e.emitDurationSingleBounds(dVar, dr, parent, forKey)
	}
	if len(dr.In) > 0 {
		e.emitSwitchSetCheck(dVar, e.formatDurationLits(dr.In), false, "duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		e.emitSwitchSetCheck(dVar, e.formatDurationLits(dr.NotIn), true, "duration.not_in", "duration must not be in list", parent, forKey)
	}
}

func (e *fileEmitter) emitDurationRange(
	dVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	lowVal, lowInc := durBound(dr.Gt, dr.Gte)
	highVal, highInc := durBound(dr.Lt, dr.Lte)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	suf := rangeRuleSuffix(lowInc, highInc)
	rpLeaf := "duration.gt"
	if lowInc {
		rpLeaf = "duration.gte"
	}
	lowExpr := fmt.Sprintf("%s %s %s", dVar, lowOp, e.formatDurationLit(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", dVar, highOp, e.formatDurationLit(highVal))
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr),
			"duration."+suf, rpLeaf, "duration out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey)
}

func (e *fileEmitter) emitDurationSingleBounds(
	dVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if dr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", dVar, e.formatDurationLit(*dr.Lt)),
			"duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", dVar, e.formatDurationLit(*dr.Lte)),
			"duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", dVar, e.formatDurationLit(*dr.Gt)),
			"duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", dVar, e.formatDurationLit(*dr.Gte)),
			"duration.gte", "duration must be greater than or equal to bound", parent, forKey)
	}
}

func (e *fileEmitter) emitTimestampRules(
	valVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	tVar := e.nextVar("_ts")
	e.wr.Linef("let %s = %s(proto: %s)", tVar, e.rt("EVTimestamp"), valVar)
	if tr.Const != nil {
		e.emitViolationIf(fmt.Sprintf("%s != %s", tVar, e.formatTimestampLit(*tr.Const)),
			"timestamp.const", "timestamp must equal required value", parent, forKey)
	}
	e.emitTimestampNowRules(tVar, tr, parent, forKey)
	hasLow := tr.Gt != nil || tr.Gte != nil
	hasHigh := tr.Lt != nil || tr.Lte != nil
	if hasLow && hasHigh {
		e.emitTimestampRange(tVar, tr, parent, forKey)
	} else {
		e.emitTimestampSingleBounds(tVar, tr, parent, forKey)
	}
}

func (e *fileEmitter) emitTimestampNowRules(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if !tr.LtNow && !tr.GtNow && tr.Within == nil {
		return
	}
	nowVar := e.nextVar("_now")
	e.wr.Linef("let %s = state.now()", nowVar)
	if tr.LtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, nowVar),
			"timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, nowVar),
			"timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		cond := fmt.Sprintf("!%s.isWithin(%s, of: %s)", tVar, e.formatDurationLit(*tr.Within), nowVar)
		e.emitViolationIf(cond, "timestamp.within", "timestamp must be within duration of now", parent, forKey)
	}
}

func (e *fileEmitter) emitTimestampRange(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	lowVal, lowInc := timeBound(tr.Gt, tr.Gte)
	highVal, highInc := timeBound(tr.Lt, tr.Lte)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	lowExpr := fmt.Sprintf("%s %s %s", tVar, lowOp, e.formatTimestampLit(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", tVar, highOp, e.formatTimestampLit(highVal))
	suf := rangeRuleSuffix(lowInc, highInc)
	rpLeaf := "timestamp.gt"
	if lowInc {
		rpLeaf = "timestamp.gte"
	}
	if lowVal.Before(highVal) || (lowVal.Equal(highVal) && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr),
			"timestamp."+suf, rpLeaf, "timestamp out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"timestamp."+suf+"_exclusive", rpLeaf, "timestamp must be outside range", parent, forKey)
}

func (e *fileEmitter) emitTimestampSingleBounds(
	tVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if tr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, e.formatTimestampLit(*tr.Lt)),
			"timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", tVar, e.formatTimestampLit(*tr.Lte)),
			"timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, e.formatTimestampLit(*tr.Gt)),
			"timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", tVar, e.formatTimestampLit(*tr.Gte)),
			"timestamp.gte", "timestamp must be at or after bound", parent, forKey)
	}
}

func (e *fileEmitter) emitFieldMaskRules(
	valVar string,
	fmr *valir.FieldMaskRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	pVar := e.nextVar("_fmp")
	fmtNS := e.rt("EVFormats")
	e.wr.Linef("let %s = %s.paths", pVar, valVar)
	if fmr.HasConst {
		cond := fmt.Sprintf("!%s.fieldMaskEqual(%s, %s)", fmtNS, pVar, e.internStringList(fmr.Const))
		e.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		itemVar := e.nextVar("_p")
		inRef := e.internStringList(fmr.In)
		e.wr.Linef("for %s in %s {", itemVar, pVar)
		e.wr.Indent()
		cond := fmt.Sprintf("!%s.fieldMaskMatchesAny(%s, %s)", fmtNS, itemVar, inRef)
		e.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
		e.wr.Dedent()
		e.wr.Line("}")
	}
	if len(fmr.NotIn) > 0 {
		itemVar := e.nextVar("_p")
		notInRef := e.internStringList(fmr.NotIn)
		e.wr.Linef("for %s in %s {", itemVar, pVar)
		e.wr.Indent()
		cond := fmt.Sprintf("%s.fieldMaskMatchesAny(%s, %s)", fmtNS, itemVar, notInRef)
		e.emitViolationIf(cond, "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
		e.wr.Dedent()
		e.wr.Line("}")
	}
}

func (e *fileEmitter) emitRepeatedValidation(
	valVar string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	hasRepeatedMsg bool,
) {
	var rr *valir.RepeatedRules
	if rules != nil {
		rr = rules.Repeated
	}
	e.emitRepeatedBoundsAndUnique(valVar, fld, rr, rules)

	var itemsRules *valir.FieldRules
	if rr != nil {
		itemsRules = rr.Items
	}
	if isElemIgnored(itemsRules) {
		return
	}
	if !hasExecutableElemRule(itemsRules, isMsgOrGroup(fld.Kind)) && !hasRepeatedMsg {
		return
	}

	idxVar := e.nextVar("_i")
	itemVar := e.nextVar("_item")
	e.wr.Linef("for (%s, %s) in %s.enumerated() {", idxVar, itemVar, valVar)
	e.wr.Indent()
	e.wr.Linef("state.setTopIndex(UInt64(%s))", idxVar)
	e.emitRepeatedItemRules(itemVar, fld, fd, itemsRules)
	if hasRepeatedMsg {
		e.emitSubMessageCall(itemVar, fd.Message())
	}
	e.wr.Line("if state.shouldStop { break }")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("state.clearTopSubscript()")
}

func (e *fileEmitter) emitRepeatedBoundsAndUnique(
	valVar string,
	fld *valir.Field,
	rr *valir.RepeatedRules,
	parent *valir.FieldRules,
) {
	if rr == nil {
		return
	}
	if rr.MinItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("UInt64(%s.count) < %d", valVar, *rr.MinItems),
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("UInt64(%s.count) > %d", valVar, *rr.MaxItems),
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if !rr.Unique || isMsgOrGroup(fld.Kind) {
		return
	}
	fn := swiftUniqueFuncForKind(fld.Kind)
	e.emitViolationIf(
		fmt.Sprintf("!%s.%s(%s)", e.rt("EVFormats"), fn, valVar),
		"repeated.unique", "repeated value must contain unique items", parent, false,
	)
}

func swiftUniqueFuncForKind(kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.StringKind:
		return "uniqueStrings"
	case protoreflect.BytesKind:
		return "uniqueBytes"
	case protoreflect.FloatKind:
		return "uniqueFloats"
	case protoreflect.DoubleKind:
		return "uniqueDoubles"
	default:
		return "uniqueValues"
	}
}

func (e *fileEmitter) emitRepeatedItemRules(
	itemVar string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	itemsRules *valir.FieldRules,
) {
	if itemsRules == nil {
		return
	}
	e.withRulePrefix("repeated.items.", func() {
		if fld.IsWrapper {
			wVar := e.nextVar("_iw")
			e.wr.Linef("let %s = %s.value", wVar, itemVar)
			cCtx := celCtx{thisVar: wVar, thisFD: fld.Descriptor, isElem: true, isUnwrap: true, unwrapKind: fld.WrapperKind}
			e.emitValueRules(wVar, fd, itemsRules, false)
			e.emitFieldCELRules(cCtx, itemsRules, false)

			return
		}
		cCtx := celCtx{thisVar: itemVar, thisFD: fld.Descriptor, isElem: true}
		if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(fld.Kind) {
			e.wr.Linef("if %s {", swiftNonZeroExpr(itemVar, fld.Kind))
			e.wr.Indent()
			e.emitValueRules(itemVar, fd, itemsRules, false)
			e.emitFieldCELRules(cCtx, itemsRules, false)
			e.wr.Dedent()
			e.wr.Line("}")

			return
		}
		e.emitValueRules(itemVar, fd, itemsRules, false)
		e.emitFieldCELRules(cCtx, itemsRules, false)
	})
}

func (e *fileEmitter) emitMapValidation(
	valVar string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	mr := mapRulesOf(rules)
	e.emitMapPairBounds(valVar, mr, rules)

	keyRules, valRules := unpackMapRules(mr)
	valFD := fld.Descriptor.MapValue()
	hasKeyChecks := keyRules != nil && hasExecutableElemRule(keyRules, false)
	hasValChecks := !isElemIgnored(valRules) &&
		(hasExecutableElemRule(valRules, isMsgOrGroup(valFD.Kind())) || hasMapValMsg)
	if !hasKeyChecks && !hasValChecks {
		return
	}

	e.emitMapEntryLoop(valVar, fld, fld.Descriptor.MapKey(), valFD, keyRules, valRules, hasKeyChecks, hasValChecks, hasMapValMsg)
}

func mapRulesOf(rules *valir.FieldRules) *valir.MapRules {
	if rules == nil {
		return nil
	}

	return rules.Map
}

func unpackMapRules(mr *valir.MapRules) (*valir.FieldRules, *valir.FieldRules) {
	if mr == nil {
		return nil, nil
	}

	return mr.Keys, mr.Values
}

func (e *fileEmitter) emitMapEntryLoop(
	valVar string,
	fld *valir.Field,
	keyFD, valFD protoreflect.FieldDescriptor,
	keyRules, valRules *valir.FieldRules,
	hasKeyChecks, hasValChecks, hasMapValMsg bool,
) {
	kVar := e.nextVar("_mk")
	vVar := ""
	if hasValChecks {
		vVar = e.nextVar("_mv")
		e.wr.Linef("for (%s, %s) in %s {", kVar, vVar, valVar)
	} else {
		e.wr.Linef("for %s in %s.keys {", kVar, valVar)
	}
	e.wr.Indent()
	e.emitMapKeySubscript(kVar, keyFD.Kind())
	if hasKeyChecks {
		e.emitMapKeyChecks(kVar, fld.Descriptor, keyFD, keyRules)
	}
	if hasValChecks {
		e.emitMapValueChecks(vVar, fld.Descriptor, valFD, valRules, hasMapValMsg)
	}
	e.wr.Line("if state.shouldStop { break }")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("state.clearTopSubscript()")
}

func (e *fileEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil || (mr.MinPairs == nil && mr.MaxPairs == nil) {
		return
	}
	cntVar := e.nextVar("_mcnt")
	e.wr.Linef("let %s = UInt64(%s.count)", cntVar, valVar)
	if mr.MinPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s < %d", cntVar, *mr.MinPairs),
			"map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), parent, false,
		)
	}
	if mr.MaxPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s > %d", cntVar, *mr.MaxPairs),
			"map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), parent, false,
		)
	}
}

func (e *fileEmitter) emitMapKeySubscript(kVar string, keyKind protoreflect.Kind) {
	switch keyKind {
	case protoreflect.StringKind:
		e.wr.Linef("state.setTopStringKey(%s)", kVar)
	case protoreflect.BoolKind:
		e.wr.Linef("state.setTopBoolKey(%s)", kVar)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		e.wr.Linef("state.setTopUintKey(UInt64(%s))", kVar)
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		e.wr.Linef("state.setTopUintKey(%s)", kVar)
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		e.wr.Linef("state.setTopIntKey(%s)", kVar)
	default:
		e.wr.Linef("state.setTopIntKey(Int64(%s))", kVar)
	}
}

func (e *fileEmitter) emitMapKeyChecks(
	kVar string,
	mapFD, keyFD protoreflect.FieldDescriptor,
	keyRules *valir.FieldRules,
) {
	cCtx := celCtx{thisVar: kVar, thisFD: mapFD, isElem: true, isMapKey: true}
	e.withRulePrefix("map.keys.", func() {
		if keyRules.Ignore == valir.IgnoreIfZeroValue {
			e.wr.Linef("if %s {", swiftNonZeroExpr(kVar, keyFD.Kind()))
			e.wr.Indent()
			e.emitValueRules(kVar, keyFD, keyRules, true)
			e.emitFieldCELRules(cCtx, keyRules, true)
			e.wr.Dedent()
			e.wr.Line("}")

			return
		}
		e.emitValueRules(kVar, keyFD, keyRules, true)
		e.emitFieldCELRules(cCtx, keyRules, true)
	})
}

func (e *fileEmitter) emitMapValueChecks(
	vVar string,
	mapFD, valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
	hasMapValMsg bool,
) {
	if valRules != nil {
		e.withRulePrefix("map.values.", func() {
			e.emitMapValueRuleBody(vVar, mapFD, valFD, valRules)
		})
	}
	if hasMapValMsg && valFD.Message() != nil {
		e.emitSubMessageCall(vVar, valFD.Message())
	}
}

func (e *fileEmitter) emitMapValueRuleBody(
	vVar string,
	mapFD, valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
) {
	if valFD.Kind() == protoreflect.MessageKind && valFD.Message() != nil {
		if wk, ok := wrapperInnerKind(string(valFD.Message().FullName())); ok {
			wVar := e.nextVar("_mw")
			e.wr.Linef("let %s = %s.value", wVar, vVar)
			cCtx := celCtx{thisVar: wVar, thisFD: mapFD, isElem: true, isUnwrap: true, unwrapKind: wk}
			e.emitValueRules(wVar, valFD, valRules, false)
			e.emitFieldCELRules(cCtx, valRules, false)

			return
		}
	}
	cCtx := celCtx{thisVar: vVar, thisFD: mapFD, isElem: true}
	if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(valFD.Kind()) {
		e.wr.Linef("if %s {", swiftNonZeroExpr(vVar, valFD.Kind()))
		e.wr.Indent()
		e.emitValueRules(vVar, valFD, valRules, false)
		e.emitFieldCELRules(cCtx, valRules, false)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	e.emitValueRules(vVar, valFD, valRules, false)
	e.emitFieldCELRules(cCtx, valRules, false)
}

func (e *fileEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.wr.Linef("if %s.isEmpty {", valVar)
	e.wr.Indent()
	e.wr.Linef("if state.addViolation(ruleID: %s, rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
		swiftQuote(ruleID+"_empty"), swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, rules.Shadow)
	e.wr.Dedent()
	e.wr.Linef("} else if !(%s) {", validExpr)
	e.wr.Indent()
	e.wr.Linef("if state.addViolation(ruleID: %s, rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
		swiftQuote(ruleID), swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, rules.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitViolationIf(
	cond, ruleID, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	e.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, rules, forKey)
}

func (e *fileEmitter) emitRuleViolationIf(
	cond, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.wr.Linef("if %s {", cond)
	e.wr.Indent()
	e.wr.Linef("if state.addViolation(ruleID: %s, rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
		swiftQuote(ruleID), swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, rules.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
}

func resolveMessage(rules *valir.FieldRules, ruleID, defMsg string) string {
	if rules != nil {
		if custom, ok := rules.RuleMessages[ruleID]; ok && custom != "" {
			return custom
		}
		if rules.ErrorMessage != "" {
			return rules.ErrorMessage
		}
	}

	return defMsg
}

func formatSwiftNumericLits[T valir.NumericType](vals []T) []string {
	out := make([]string, len(vals))
	for idx, val := range vals {
		out[idx] = formatSwiftNumericLit(val)
	}

	return out
}

func formatSwiftNumericLit[T valir.NumericType](val T) string {
	switch typed := any(val).(type) {
	case float32:
		return formatSwiftFloat32Lit(typed)
	case float64:
		return formatSwiftFloat64Lit(typed)
	case int32:
		return formatSwiftInt32Lit(typed)
	case int64:
		return formatSwiftInt64Lit(typed)
	case uint32:
		return fmt.Sprintf("UInt32(%d)", typed)
	case uint64:
		return fmt.Sprintf("UInt64(%d)", typed)
	default:
		return fmt.Sprint(val)
	}
}

func formatSwiftInt32Lit(val int32) string {
	if val == math.MinInt32 {
		return "Int32.min"
	}

	return fmt.Sprintf("Int32(%d)", val)
}

func formatSwiftInt64Lit(val int64) string {
	if val == math.MinInt64 {
		return "Int64.min"
	}

	return fmt.Sprintf("Int64(%d)", val)
}

func formatSwiftFloat32Lit(val float32) string {
	f64 := float64(val)
	switch {
	case math.IsNaN(f64):
		return "Float.nan"
	case math.IsInf(f64, 1):
		return "Float.infinity"
	case math.IsInf(f64, -1):
		return "-Float.infinity"
	default:
		return fmt.Sprintf("Float(%s)", strconv.FormatFloat(f64, 'g', -1, float32BitSize))
	}
}

func formatSwiftFloat64Lit(val float64) string {
	switch {
	case math.IsNaN(val):
		return "Double.nan"
	case math.IsInf(val, 1):
		return "Double.infinity"
	case math.IsInf(val, -1):
		return "-Double.infinity"
	default:
		return fmt.Sprintf("Double(%s)", strconv.FormatFloat(val, 'g', -1, float64BitSize))
	}
}

func (e *fileEmitter) formatDurationLit(dur time.Duration) string {
	return fmt.Sprintf("%s(nanos: %s)", e.rt("EVDuration"), formatSwiftInt64Lit(int64(dur)))
}

func (e *fileEmitter) formatDurationLits(durs []time.Duration) []string {
	out := make([]string, len(durs))
	for idx, dur := range durs {
		out[idx] = e.formatDurationLit(dur)
	}

	return out
}

func (e *fileEmitter) formatTimestampLit(ts time.Time) string {
	return fmt.Sprintf("%s(seconds: %s, nanos: Int32(%d))",
		e.rt("EVTimestamp"), formatSwiftInt64Lit(ts.Unix()), ts.Nanosecond())
}

func boundVal[T valir.NumericType](excl, incl *T) (T, bool) {
	if incl != nil {
		return *incl, true
	}

	return *excl, false
}

func durBound(excl, incl *time.Duration) (time.Duration, bool) {
	if incl != nil {
		return *incl, true
	}

	return *excl, false
}

func timeBound(excl, incl *time.Time) (time.Time, bool) {
	if incl != nil {
		return *incl, true
	}

	return *excl, false
}

func rangeRuleSuffix(lowInc, highInc bool) string {
	switch {
	case lowInc && highInc:
		return "gte_lte"
	case lowInc && !highInc:
		return "gte_lt"
	case !lowInc && highInc:
		return "gt_lte"
	default:
		return "gt_lt"
	}
}

func hasCompiledCEL(rules *valir.FieldRules) bool {
	if rules == nil {
		return false
	}
	for _, cel := range rules.CEL {
		if cel.Compiled != nil {
			return true
		}
	}
	for _, pr := range rules.Predefined {
		for _, cel := range pr.Rules {
			if cel.Compiled != nil {
				return true
			}
		}
	}

	return false
}

func hasNumericExec[T valir.NumericType](num *valir.NumericRules[T]) bool {
	return num != nil && (num.Const != nil || num.Lt != nil || num.Lte != nil || num.Gt != nil || num.Gte != nil ||
		len(num.In) > 0 || len(num.NotIn) > 0 || (num.Finite != nil && *num.Finite))
}

func hasExecutableValueRules(rules *valir.FieldRules) bool {
	if rules == nil {
		return false
	}
	if hasAnyNumericExec(rules) {
		return true
	}

	return hasNonNumericExec(rules)
}

func hasAnyNumericExec(rules *valir.FieldRules) bool {
	return hasNumericExec(rules.Float) || hasNumericExec(rules.Double) || hasNumericExec(rules.Int32) ||
		hasNumericExec(rules.Int64) || hasNumericExec(rules.UInt32) || hasNumericExec(rules.UInt64)
}

func hasNonNumericExec(rules *valir.FieldRules) bool {
	if hasScalarNonNumericExec(rules) {
		return true
	}

	return hasWKTExec(rules)
}

func hasScalarNonNumericExec(rules *valir.FieldRules) bool {
	switch {
	case rules.Bool != nil && rules.Bool.Const != nil:
		return true
	case rules.String != nil:
		return hasStringExec(rules.String)
	case rules.Bytes != nil:
		return hasBytesExec(rules.Bytes)
	case rules.Enum != nil:
		return rules.Enum.Const != nil || rules.Enum.DefinedOnly || len(rules.Enum.In) > 0 || len(rules.Enum.NotIn) > 0
	default:
		return false
	}
}

func hasWKTExec(rules *valir.FieldRules) bool {
	switch {
	case rules.Any != nil:
		return len(rules.Any.In) > 0 || len(rules.Any.NotIn) > 0
	case rules.Duration != nil:
		return hasDurationExec(rules.Duration)
	case rules.Timestamp != nil:
		return hasTimestampExec(rules.Timestamp)
	case rules.FieldMask != nil:
		return rules.FieldMask.HasConst || len(rules.FieldMask.In) > 0 || len(rules.FieldMask.NotIn) > 0
	default:
		return false
	}
}

func hasStringExec(str *valir.StringRules) bool {
	return hasStringLenExec(str) || hasStringMatchExec(str) ||
		hasStringIPExec(str) || hasStringHostURIExec(str) || hasStringIdentityExec(str)
}

func hasStringLenExec(str *valir.StringRules) bool {
	return str.Const != nil || str.Len != nil || str.MinLen != nil || str.MaxLen != nil ||
		str.LenBytes != nil || str.MinBytes != nil || str.MaxBytes != nil
}

func hasStringMatchExec(str *valir.StringRules) bool {
	return str.PatternAssetID != "" || str.Prefix != nil || str.Suffix != nil ||
		str.Contains != nil || str.NotContains != nil || len(str.In) > 0 || len(str.NotIn) > 0
}

func hasStringIPExec(str *valir.StringRules) bool {
	return str.IP || str.IPv4 || str.IPv6 ||
		str.IPWithPrefixLen || str.IPv4WithPrefixLn || str.IPv6WithPrefixLn ||
		str.IPPrefix || str.IPv4Prefix || str.IPv6Prefix
}

func hasStringHostURIExec(str *valir.StringRules) bool {
	return str.Hostname || str.URI || str.URIRef || str.Address || str.HostAndPort
}

func hasStringIdentityExec(str *valir.StringRules) bool {
	return str.Email || str.UUID || str.TUUID || str.ULID ||
		str.ProtobufFQN || str.ProtobufDotFQN || str.WellKnownRegex != valir.KnownRegexUnspecified
}

func hasBytesExec(br *valir.BytesRules) bool {
	return hasBytesBasicExec(br) || hasBytesFormatExec(br)
}

func hasBytesBasicExec(br *valir.BytesRules) bool {
	return br.HasConst || br.Len != nil || br.MinLen != nil || br.MaxLen != nil ||
		br.PatternAssetID != "" || br.HasPrefix || br.HasSuffix || br.HasContains
}

func hasBytesFormatExec(br *valir.BytesRules) bool {
	return len(br.In) > 0 || len(br.NotIn) > 0 || br.IP || br.IPv4 || br.IPv6 || br.UUID
}

func hasDurationExec(dur *valir.DurationRules) bool {
	return dur.Const != nil || dur.Lt != nil || dur.Lte != nil || dur.Gt != nil || dur.Gte != nil ||
		len(dur.In) > 0 || len(dur.NotIn) > 0
}

func hasTimestampExec(ts *valir.TimestampRules) bool {
	return ts.Const != nil || ts.Lt != nil || ts.Lte != nil || ts.LtNow ||
		ts.Gt != nil || ts.Gte != nil || ts.GtNow || ts.Within != nil
}

func hasExecutableRepeatedRules(rules *valir.FieldRules, itemIsMsg bool) bool {
	if rules == nil || rules.Repeated == nil {
		return false
	}
	rr := rules.Repeated

	return rr.MinItems != nil || rr.MaxItems != nil || rr.Unique || hasExecutableElemRule(rr.Items, itemIsMsg)
}

func hasExecutableMapRules(rules *valir.FieldRules, valIsMsg bool) bool {
	if rules == nil || rules.Map == nil {
		return false
	}
	mr := rules.Map

	return mr.MinPairs != nil || mr.MaxPairs != nil || mr.NoSparse ||
		hasExecutableElemRule(mr.Keys, false) || hasExecutableElemRule(mr.Values, valIsMsg)
}

func hasExecutableElemRule(rules *valir.FieldRules, isMsg bool) bool {
	if rules == nil || rules.Ignore == valir.IgnoreAlways || rules.PGVMessageSkip {
		return false
	}

	return (isMsg && rules.Required) || hasExecutableValueRules(rules) || hasCompiledCEL(rules)
}

func isMsgOrGroup(kind protoreflect.Kind) bool {
	return kind == protoreflect.MessageKind || kind == protoreflect.GroupKind
}

func isWKTLeaf(fullName string) bool {
	switch fullName {
	case wktTimestamp, wktDuration, wktAny, wktFieldMask, wktEmpty, wktStruct, wktValue, wktListValue:
		return true
	default:
		return false
	}
}
