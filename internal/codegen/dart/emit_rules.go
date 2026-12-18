package dart

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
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
		e.wr.Linef("if (!st.shouldSkipField(%s)) {", dartQuote(fld.Name))
		e.wr.Indent()
		e.emitPushField(fld)

		hasSkips := rules != nil && len(rules.SkippedFields) > 0
		if hasSkips {
			e.wr.Linef("st.pushSkips(%s);", e.skipVarByKey[skipKey(rules.SkippedFields)])
		}

		e.emitFieldBody(recv, fld, fd, rules, flags, inMessageOneof)

		if hasSkips {
			e.wr.Line("st.popSkips();")
		}
		e.wr.Line("st.popField();")
		e.wr.Line("if (st.stop()) { return; }")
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
		e.wr.Linef("st.pushField(%d, %s, %d, %d, %d);",
			fld.Number, dartQuote(fld.Name), int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()), int32(fld.Descriptor.MapValue().Kind()))

		return
	}
	e.wr.Linef("st.pushField(%d, %s, %d);", fld.Number, dartQuote(fld.Name), int32(fld.Kind))
}

func (e *fileEmitter) readSingularFieldExpr(recv string, fd protoreflect.FieldDescriptor) string {
	names := e.fieldNames(fd)
	if fd.Kind() == protoreflect.EnumKind {
		return fmt.Sprintf("%s.readEnumValue(%s, %d, %s.%s(), %s.%s.value)",
			dartRuntimeAlias, recv, fd.Number(), recv, names.HasMethodName, recv, names.FieldName)
	}

	return recv + "." + names.FieldName
}

func (e *fileEmitter) hasExplicitFieldExpr(recv string, fd protoreflect.FieldDescriptor) string {
	names := e.fieldNames(fd)
	if fd.Kind() == protoreflect.EnumKind {
		return fmt.Sprintf("%s.hasEnumField(%s, %d, %s.%s())",
			dartRuntimeAlias, recv, fd.Number(), recv, names.HasMethodName)
	}

	return fmt.Sprintf("%s.%s()", recv, names.HasMethodName)
}

func (e *fileEmitter) fieldPresentExpr(recv string, fd protoreflect.FieldDescriptor) string {
	names := e.fieldNames(fd)
	if fd.IsMap() || fd.Cardinality() == protoreflect.Repeated {
		return recv + "." + names.FieldName + ".isNotEmpty"
	}
	if fd.HasPresence() || isRealOneofMember(fd) {
		return e.hasExplicitFieldExpr(recv, fd)
	}

	return dartNonZeroExpr(e.readSingularFieldExpr(recv, fd), fd.Kind())
}

func dartNonZeroExpr(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.BoolKind:
		return expr
	case protoreflect.StringKind, protoreflect.BytesKind:
		return expr + ".isNotEmpty"
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return "!" + expr + ".isZero"
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return expr + " != 0.0"
	default:
		return expr + " != 0"
	}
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

	skipCheck := e.buildFieldSkipCheck(recv, fld, fd, rules, inMessageOneof)
	if skipCheck != "" {
		e.wr.Linef("if (%s) {", skipCheck)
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

	presentExpr := e.fieldPresentExpr(recv, fd)
	e.wr.Linef("if (!(%s)) {", presentExpr)
	e.wr.Indent()
	e.wr.Linef("st.addViolation(\"required\", %s, %s, %s, false, %t);",
		dartQuote(e.rulePathPrefix+"required"), dartQuote(code), dartQuote(msg), rules.Shadow)
	e.wr.Dedent()
	e.wr.Line("} else {")
	e.wr.Indent()
	e.emitPresentFieldValidation(recv, fld, fd, rules, flags)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) buildFieldSkipCheck(
	recv string,
	fld *valir.Field,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	inMessageOneof bool,
) string {
	ignoreZero := shouldIgnoreZero(rules, inMessageOneof)
	pgvZeroSuffix := ""
	if ignoreZero && rules != nil && rules.PGVCompat && !isMsgOrGroup(fld.Kind) {
		pgvZeroSuffix = " && " + dartNonZeroExpr(e.readSingularFieldExpr(recv, fd), fld.Kind)
	}

	if fld.OneofName != "" || fld.HasPresence {
		return e.hasExplicitFieldExpr(recv, fd) + pgvZeroSuffix
	}
	if !ignoreZero {
		return ""
	}

	return e.buildImplicitZeroCheck(recv, fld, fd)
}

func shouldIgnoreZero(rules *valir.FieldRules, inMessageOneof bool) bool {
	if rules != nil && rules.Ignore == valir.IgnoreIfZeroValue {
		return true
	}

	return inMessageOneof && (rules == nil || rules.Ignore == valir.IgnoreUnspecified)
}

func (e *fileEmitter) buildImplicitZeroCheck(recv string, fld *valir.Field, fd protoreflect.FieldDescriptor) string {
	names := e.fieldNames(fd)
	switch {
	case fld.IsMap, fld.Cardinality == protoreflect.Repeated:
		return recv + "." + names.FieldName + ".isNotEmpty"
	case !isMsgOrGroup(fld.Kind):
		return dartNonZeroExpr(e.readSingularFieldExpr(recv, fd), fld.Kind)
	default:
		return ""
	}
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
	e.wr.Linef("final %s = %s;", valVar, e.readSingularFieldExpr(recv, fd))
	if hasVal {
		e.emitValueRules(valVar, fd, rules, false)
	}
	if hasCEL {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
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
	names := e.fieldNames(fd)
	unwrapped := e.nextVar("_w")
	e.wr.Linef("final %s = %s.%s.value;", unwrapped, recv, names.FieldName)
	if rules.Ignore == valir.IgnoreIfZeroValue {
		e.wr.Linef("if (%s) {", dartNonZeroExpr(unwrapped, fld.WrapperKind))
		e.wr.Indent()
		e.emitValueRules(unwrapped, fd, rules, false)
		e.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	e.emitValueRules(unwrapped, fd, rules, false)
	e.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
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
	names := e.fieldNames(fd)
	valVar := e.nextVar("_v")
	e.wr.Linef("final %s = %s.%s;", valVar, recv, names.FieldName)
	e.emitMapValidation(valVar, fld, rules, effMapValMsg)
	if rules != nil {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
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
	names := e.fieldNames(fd)
	valVar := e.nextVar("_v")
	e.wr.Linef("final %s = %s.%s;", valVar, recv, names.FieldName)
	e.emitRepeatedValidation(valVar, fld, fd, rules, effRepMsg)
	if rules != nil {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
}

func (e *fileEmitter) emitSubMessageCall(valVar string, subMD protoreflect.MessageDescriptor) {
	if subMD == nil {
		return
	}
	subFull := string(subMD.FullName())
	if irMsg, inBatch := e.idx.irMsgByFullName[subFull]; inBatch && !irMsg.HasValidation && !e.opts.EmitEmpty {
		return
	}
	callee := e.registerSubValidator(subMD)
	e.wr.Line("if (!st.stop()) {")
	e.wr.Indent()
	e.wr.Linef("%s(%s, st);", callee, valVar)
	e.wr.Dedent()
	e.wr.Line("}")
}

func (e *fileEmitter) emitFieldCELRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	for _, cr := range rules.CEL {
		if cr.Compiled != nil {
			e.emitCELCheck(valVar, nil, fd, cr, forKey)
		}
	}
	for _, pr := range rules.Predefined {
		for _, cr := range pr.Rules {
			if cr.Compiled != nil {
				e.emitCELCheck(valVar, nil, fd, cr, forKey)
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

type numEmitterStyle uint8

const (
	numStyleInt32 numEmitterStyle = iota
	numStyleInt64
	numStyleUint64
	numStyleFloat32
	numStyleFloat64
)

func (e *fileEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
	switch {
	case rules.Float != nil:
		emitNumericRules(e, valVar, rules.Float, rules, forKey, numStyleFloat32)
	case rules.Double != nil:
		emitNumericRules(e, valVar, rules.Double, rules, forKey, numStyleFloat64)
	case rules.Int32 != nil:
		emitNumericRules(e, valVar, rules.Int32, rules, forKey, numStyleInt32)
	case rules.Int64 != nil:
		emitNumericRules(e, valVar, rules.Int64, rules, forKey, numStyleInt64)
	case rules.UInt32 != nil:
		emitNumericRules(e, valVar, rules.UInt32, rules, forKey, numStyleInt32)
	case rules.UInt64 != nil:
		emitNumericRules(e, valVar, rules.UInt64, rules, forKey, numStyleUint64)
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
	forKey bool,
	style numEmitterStyle,
) {
	prefix := num.RulePrefix
	isFloat := style == numStyleFloat32 || style == numStyleFloat64
	if isFloat && num.Finite != nil && *num.Finite {
		fn := "isFinite64"
		if style == numStyleFloat32 {
			fn = "isFinite32"
		}
		emitter.emitViolationIf(
			fmt.Sprintf("!%s.%s(%s)", dartRuntimeAlias, fn, valVar),
			prefix+".finite", "value must be finite", parent, forKey,
		)
	}

	cmpVar := valVar
	if style == numStyleFloat32 && hasNumericComparisonRules(num) {
		cmpVar = emitter.nextVar("_f32")
		emitter.wr.Linef("final %s = %s.roundFloat32(%s);", cmpVar, dartRuntimeAlias, valVar)
	}

	emitNumericConstAndBounds(emitter, cmpVar, num, parent, forKey, style)
	emitNumericSetChecks(emitter, cmpVar, num, parent, forKey, style)
}

func emitNumericSetChecks[T valir.NumericType](
	emitter *fileEmitter,
	cmpVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	style numEmitterStyle,
) {
	if len(num.In) > 0 {
		lits := formatDartNumericLits(emitter, num.In)
		if style == numStyleInt32 {
			emitter.emitSwitchSetCheck(cmpVar, lits, false, num.RulePrefix+".in", "value must be in list", parent, forKey)
		} else {
			emitter.emitOrSetCheck(cmpVar, lits, false, num.RulePrefix+".in", "value must be in list", parent, forKey)
		}
	}
	if len(num.NotIn) > 0 {
		lits := formatDartNumericLits(emitter, num.NotIn)
		if style == numStyleInt32 {
			emitter.emitSwitchSetCheck(cmpVar, lits, true, num.RulePrefix+".not_in", "value must not be in list", parent, forKey)
		} else {
			emitter.emitOrSetCheck(cmpVar, lits, true, num.RulePrefix+".not_in", "value must not be in list", parent, forKey)
		}
	}
}

func hasNumericComparisonRules[T valir.NumericType](num *valir.NumericRules[T]) bool {
	return num.Const != nil || num.Lt != nil || num.Lte != nil || num.Gt != nil || num.Gte != nil ||
		len(num.In) > 0 || len(num.NotIn) > 0
}

func emitNumericConstAndBounds[T valir.NumericType](
	emitter *fileEmitter,
	cmpVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	style numEmitterStyle,
) {
	prefix := num.RulePrefix
	if num.Const != nil {
		lit := formatDartNumericLit(emitter, *num.Const)
		emitter.emitViolationIf(
			fmt.Sprintf("%s != %s", cmpVar, lit),
			prefix+".const", fmt.Sprintf("value must equal %v", *num.Const), parent, forKey,
		)
	}
	hasLow := num.Gt != nil || num.Gte != nil
	hasHigh := num.Lt != nil || num.Lte != nil
	if hasLow && hasHigh {
		emitNumericRange(emitter, cmpVar, num, parent, forKey, style)

		return
	}
	emitNumericSingleBounds(emitter, cmpVar, num, parent, forKey, style)
}

func dartNumCompareExpr(valVar, op, lit string, style numEmitterStyle) string {
	if style != numStyleUint64 {
		return fmt.Sprintf("%s %s %s", valVar, op, lit)
	}
	fnByOp := map[string]string{
		"<":  "uint64Lt",
		"<=": "uint64Lte",
		">":  "uint64Gt",
		">=": "uint64Gte",
	}

	return fmt.Sprintf("%s.%s(%s, %s)", dartRuntimeAlias, fnByOp[op], valVar, lit)
}

func emitNumericRange[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	style numEmitterStyle,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit := formatDartNumericLit(emitter, lowVal)
	highLit := formatDartNumericLit(emitter, highVal)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	lowExpr := dartNumCompareExpr(valVar, lowOp, lowLit, style)
	highExpr := dartNumCompareExpr(valVar, highOp, highLit, style)
	ruleSuffix := rangeRuleSuffix(lowInc, highInc)
	rulePathLeaf := prefix + ".gt"
	if lowInc {
		rulePathLeaf = prefix + ".gte"
	}
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		cond := fmt.Sprintf("!(%s && %s)", lowExpr, highExpr)
		msg := fmt.Sprintf("value must be within range (%v, %v)", lowVal, highVal)
		emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix, rulePathLeaf, msg, parent, forKey)

		return
	}
	cond := fmt.Sprintf("!(%s || %s)", lowExpr, highExpr)
	msg := fmt.Sprintf("value must be outside range (%v, %v)", highVal, lowVal)
	emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix+"_exclusive", rulePathLeaf, msg, parent, forKey)
}

func emitNumericSingleBounds[T valir.NumericType](
	emitter *fileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	style numEmitterStyle,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		expr := dartNumCompareExpr(valVar, "<", formatDartNumericLit(emitter, *num.Lt), style)
		emitter.emitViolationIf("!("+expr+")", prefix+".lt", fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey)
	}
	if num.Lte != nil {
		expr := dartNumCompareExpr(valVar, "<=", formatDartNumericLit(emitter, *num.Lte), style)
		emitter.emitViolationIf("!("+expr+")", prefix+".lte", fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey)
	}
	if num.Gt != nil {
		expr := dartNumCompareExpr(valVar, ">", formatDartNumericLit(emitter, *num.Gt), style)
		emitter.emitViolationIf("!("+expr+")", prefix+".gt", fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey)
	}
	if num.Gte != nil {
		expr := dartNumCompareExpr(valVar, ">=", formatDartNumericLit(emitter, *num.Gte), style)
		emitter.emitViolationIf("!("+expr+")", prefix+".gte", fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey)
	}
}

func (e *fileEmitter) emitOrSetCheck(
	valVar string,
	lits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	checks := make([]string, len(lits))
	for idx, lit := range lits {
		checks[idx] = fmt.Sprintf("%s == %s", valVar, lit)
	}
	joined := "(" + strings.Join(checks, " || ") + ")"
	if !negate {
		joined = "!" + joined
	}
	e.emitViolationIf(joined, ruleID, defMsg, parent, forKey)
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

	e.wr.Linef("switch (%s) {", valVar)
	e.wr.Indent()
	for _, lit := range caseLits {
		e.wr.Linef("case %s:", lit)
	}
	e.wr.Indent()
	if negate {
		e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			dartQuote(ruleID), dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, parent.Shadow)
	}
	e.wr.Line("break;")
	e.wr.Dedent()
	if !negate {
		e.wr.Line("default:")
		e.wr.Indent()
		e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			dartQuote(ruleID), dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, parent.Shadow)
		e.wr.Dedent()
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
			fmt.Sprintf("%s != %s", valVar, dartQuote(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len == nil && str.MinLen == nil && str.MaxLen == nil {
		return
	}
	lenVar := e.nextVar("_rlen")
	e.wr.Linef("final %s = %s.utf8Len(%s);", lenVar, dartRuntimeAlias, valVar)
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
	e.wr.Linef("final %s = %s.utf8ByteLen(%s);", blenVar, dartRuntimeAlias, valVar)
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
	if str.PatternAssetID != "" {
		e.emitViolationIf(
			fmt.Sprintf("!%s.hasMatch(%s)", e.reVar(str.PatternAssetID), valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.startsWith(%s)", valVar, dartQuote(*str.Prefix)),
			"string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey,
		)
	}
	if str.Suffix != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.endsWith(%s)", valVar, dartQuote(*str.Suffix)),
			"string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey,
		)
	}
	if str.Contains != nil {
		e.emitViolationIf(
			fmt.Sprintf("!%s.contains(%s)", valVar, dartQuote(*str.Contains)),
			"string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey,
		)
	}
	if str.NotContains != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.contains(%s)", valVar, dartQuote(*str.NotContains)),
			"string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *str.NotContains), parent, forKey,
		)
	}
	if len(str.In) > 0 {
		e.emitSwitchSetCheck(valVar, quoteSlice(str.In), false, "string.in", "value must be in list", parent, forKey)
	}
	if len(str.NotIn) > 0 {
		e.emitSwitchSetCheck(valVar, quoteSlice(str.NotIn), true, "string.not_in", "value must not be in list", parent, forKey)
	}
}

type dartFormatSpec struct {
	enabled bool
	rtFunc  string
	extra   string
	ruleID  string
	msg     string
	noEmpty bool
}

func stringFormatSpecs(str *valir.StringRules) []dartFormatSpec {
	return []dartFormatSpec{
		{str.Email, fnIsEmail, "", "string.email", "value must be a valid email address", false},
		{str.Hostname, fnIsHostname, "", "string.hostname", "value must be a valid hostname", false},
		{str.IP, "isIp", "", "string.ip", "value must be a valid IP address", false},
		{str.IPv4, "isIpv4", "", "string.ipv4", "value must be a valid IPv4 address", false},
		{str.IPv6, "isIpv6", "", "string.ipv6", "value must be a valid IPv6 address", false},
		{str.URI, fnIsURI, "", "string.uri", "value must be a valid URI", false},
		{str.URIRef, fnIsURIRef, "", "string.uri_ref", "value must be a valid URI reference", true},
		{str.Address, "isAddress", "", "string.address", "value must be a valid hostname or IP address", false},
		{str.UUID, "isUuid", "", "string.uuid", "value must be a valid UUID", false},
		{str.TUUID, "isTuuid", "", "string.tuuid", "value must be a valid trimmed UUID", false},
		{str.IPWithPrefixLen, "isIpWithPrefixLen", "", "string.ip_with_prefixlen", "value must be a valid IP with prefix length", false},
		{str.IPv4WithPrefixLn, "isIpv4WithPrefixLen", "", "string.ipv4_with_prefixlen", "value must be a valid IPv4 with prefix length", false},
		{str.IPv6WithPrefixLn, "isIpv6WithPrefixLen", "", "string.ipv6_with_prefixlen", "value must be a valid IPv6 with prefix length", false},
		{str.IPPrefix, "isIpPrefix", "", "string.ip_prefix", "value must be a valid IP network prefix", false},
		{str.IPv4Prefix, "isIpv4Prefix", "", "string.ipv4_prefix", "value must be a valid IPv4 network prefix", false},
		{str.IPv6Prefix, "isIpv6Prefix", "", "string.ipv6_prefix", "value must be a valid IPv6 network prefix", false},
		{str.HostAndPort, "isHostAndPort", ", true", "string.host_and_port", "value must be a valid host:port", false},
		{str.ULID, "isUlid", "", "string.ulid", "value must be a valid ULID", false},
		{str.ProtobufFQN, "isProtobufFqn", "", "string.protobuf_fqn", "value must be a valid protobuf FQN", false},
		{str.ProtobufDotFQN, "isProtobufDotFqn", "", "string.protobuf_dot_fqn", "value must be a valid dot-prefixed protobuf FQN", false},
	}
}

func (e *fileEmitter) emitStringWellKnownRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	for _, spec := range stringFormatSpecs(str) {
		if !spec.enabled {
			continue
		}
		expr := fmt.Sprintf("%s.%s(%s%s)", dartRuntimeAlias, spec.rtFunc, valVar, spec.extra)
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
	switch str.WellKnownRegex {
	case valir.KnownRegexUnspecified:
	case valir.KnownRegexHTTPHeaderName:
		expr := fmt.Sprintf("%s.isHttpHeaderName(%s, %t)", dartRuntimeAlias, valVar, strict)
		e.emitStringFormatCheck(valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("!%s.isHttpHeaderValue(%s, %t)", dartRuntimeAlias, valVar, strict)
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
		cond := fmt.Sprintf("!%s.bytesEqual(%s, %s)", dartRuntimeAlias, valVar, e.internBytes(br.Const))
		e.emitViolationIf(cond, "bytes.const", "value does not equal required bytes", parent, forKey)
	}
	if br.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.length != %d", valVar, *br.Len),
			"bytes.len", fmt.Sprintf("value length must be %d bytes", *br.Len), parent, forKey,
		)
	}
	if br.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.length < %d", valVar, *br.MinLen),
			"bytes.min_len", fmt.Sprintf("value length must be at least %d bytes", *br.MinLen), parent, forKey,
		)
	}
	if br.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.length > %d", valVar, *br.MaxLen),
			"bytes.max_len", fmt.Sprintf("value length must be at most %d bytes", *br.MaxLen), parent, forKey,
		)
	}
	if br.PatternAssetID != "" {
		utf8Var := e.nextVar("_utf8")
		e.wr.Linef("final %s = %s.decodeUtf8Strict(%s);", utf8Var, dartRuntimeAlias, valVar)
		e.wr.Linef("if (%s == null) {", utf8Var)
		e.wr.Indent()
		e.wr.Line(`st.setRuntimeError("value must be valid UTF-8 to apply regexp");`)
		e.wr.Line("return;")
		e.wr.Dedent()
		e.wr.Line("}")
		e.emitViolationIf(
			fmt.Sprintf("!%s.hasMatch(%s)", e.reVar(br.PatternAssetID), utf8Var),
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
	if br.HasPrefix {
		cond := fmt.Sprintf("!%s.bytesHasPrefix(%s, %s)", dartRuntimeAlias, valVar, e.internBytes(br.Prefix))
		e.emitViolationIf(cond, "bytes.prefix", "value does not have required prefix", parent, forKey)
	}
	if br.HasSuffix {
		cond := fmt.Sprintf("!%s.bytesHasSuffix(%s, %s)", dartRuntimeAlias, valVar, e.internBytes(br.Suffix))
		e.emitViolationIf(cond, "bytes.suffix", "value does not have required suffix", parent, forKey)
	}
	if br.HasContains {
		cond := fmt.Sprintf("!%s.bytesContains(%s, %s)", dartRuntimeAlias, valVar, e.internBytes(br.Contains))
		e.emitViolationIf(cond, "bytes.contains", "value does not contain required bytes", parent, forKey)
	}
	if len(br.In) > 0 {
		matchVar := e.nextVar("_bin")
		e.wr.Linef("var %s = false;", matchVar)
		for _, item := range br.In {
			e.wr.Linef("if (%s.bytesEqual(%s, %s)) { %s = true; }",
				dartRuntimeAlias, valVar, e.internBytes(item), matchVar)
		}
		e.emitViolationIf("!"+matchVar, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	for _, item := range br.NotIn {
		cond := fmt.Sprintf("%s.bytesEqual(%s, %s)", dartRuntimeAlias, valVar, e.internBytes(item))
		e.emitViolationIf(cond, "bytes.not_in", "value must not be in forbidden list", parent, forKey)
	}
}

func (e *fileEmitter) emitBytesWellKnown(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.IP {
		e.emitViolationIf(fmt.Sprintf("!%s.isIpBytes(%s)", dartRuntimeAlias, valVar),
			"bytes.ip", "value must be a valid IP address", parent, forKey)
	}
	if br.IPv4 {
		e.emitViolationIf(fmt.Sprintf("!%s.isIpv4Bytes(%s)", dartRuntimeAlias, valVar),
			"bytes.ipv4", "value must be a valid IPv4 address", parent, forKey)
	}
	if br.IPv6 {
		e.emitViolationIf(fmt.Sprintf("!%s.isIpv6Bytes(%s)", dartRuntimeAlias, valVar),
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
	e.wr.Linef("if (%s.isEmpty) {", valVar)
	e.wr.Indent()
	e.wr.Linef("if (st.addViolation(\"bytes.uuid_empty\", %s, %s, %s, %t, %t)) { return; }",
		dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, parent.Shadow)
	e.wr.Dedent()
	e.wr.Linef("} else if (!%s.isUuidBytes(%s)) {", dartRuntimeAlias, valVar)
	e.wr.Indent()
	e.wr.Linef("if (st.addViolation(\"bytes.uuid\", %s, %s, %s, %t, %t)) { return; }",
		dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, parent.Shadow)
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
	if er.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %d", valVar, *er.Const),
			"enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey,
		)
	}
	if er.DefinedOnly && fd != nil && fd.Enum() != nil {
		nums := definedEnumNumberLits(fd.Enum())
		e.emitSwitchSetCheck(valVar, nums, false, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		e.emitSwitchSetCheck(valVar, formatDartNumericLits(e, er.In), false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		e.emitSwitchSetCheck(valVar, formatDartNumericLits(e, er.NotIn), true, "enum.not_in", "value must not be in list", parent, forKey)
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
		out[idx] = strconv.FormatInt(int64(num), decimalBase)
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
	e.wr.Linef("final %s = %s.typeUrl;", tuVar, valVar)
	if len(ar.In) > 0 {
		e.emitSwitchSetCheck(tuVar, quoteSlice(ar.In), false, "any.in", "type URL must be in allowed list", parent, forKey)
	}
	if len(ar.NotIn) > 0 {
		e.emitSwitchSetCheck(tuVar, quoteSlice(ar.NotIn), true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
	}
}

func (e *fileEmitter) emitDurationRules(
	valVar string,
	dr *valir.DurationRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	dVar := e.nextVar("_dur")
	e.wr.Linef("final %s = %s.durationToNanos(%s.seconds, %s.nanos);", dVar, dartRuntimeAlias, valVar, valVar)
	if dr.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", dVar, e.internBigInt(strconv.FormatInt(int64(*dr.Const), decimalBase))),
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
		e.emitOrSetCheck(dVar, e.formatDurationNanosLits(dr.In), false, "duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		e.emitOrSetCheck(dVar, e.formatDurationNanosLits(dr.NotIn), true, "duration.not_in", "duration must not be in list", parent, forKey)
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
	lowLit := e.internBigInt(strconv.FormatInt(int64(lowVal), decimalBase))
	highLit := e.internBigInt(strconv.FormatInt(int64(highVal), decimalBase))
	lowExpr := fmt.Sprintf("%s %s %s", dVar, lowOp, lowLit)
	highExpr := fmt.Sprintf("%s %s %s", dVar, highOp, highLit)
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
		lit := e.internBigInt(strconv.FormatInt(int64(*dr.Lt), decimalBase))
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", dVar, lit), "duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		lit := e.internBigInt(strconv.FormatInt(int64(*dr.Lte), decimalBase))
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", dVar, lit), "duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		lit := e.internBigInt(strconv.FormatInt(int64(*dr.Gt), decimalBase))
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", dVar, lit), "duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		lit := e.internBigInt(strconv.FormatInt(int64(*dr.Gte), decimalBase))
		e.emitViolationIf(
			fmt.Sprintf("!(%s >= %s)", dVar, lit),
			"duration.gte", "duration must be greater than or equal to bound", parent, forKey,
		)
	}
}

func (e *fileEmitter) emitTimestampRules(
	valVar string,
	tr *valir.TimestampRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	tVar := e.nextVar("_ts")
	e.wr.Linef("final %s = %s.timestampToNanos(%s.seconds, %s.nanos);", tVar, dartRuntimeAlias, valVar, valVar)
	if tr.Const != nil {
		e.emitViolationIf(fmt.Sprintf("%s != %s", tVar, e.timeNanosLit(*tr.Const)),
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
	e.wr.Linef("final %s = st.nowNanos();", nowVar)
	if tr.LtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, nowVar),
			"timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, nowVar),
			"timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		wLit := e.internBigInt(strconv.FormatInt(int64(*tr.Within), decimalBase))
		cond := fmt.Sprintf("(%s - %s > %s || %s - %s > %s)", tVar, nowVar, wLit, nowVar, tVar, wLit)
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
	lowExpr := fmt.Sprintf("%s %s %s", tVar, lowOp, e.timeNanosLit(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", tVar, highOp, e.timeNanosLit(highVal))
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
		e.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, e.timeNanosLit(*tr.Lt)),
			"timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s <= %s)", tVar, e.timeNanosLit(*tr.Lte)),
			"timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, e.timeNanosLit(*tr.Gt)),
			"timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("!(%s >= %s)", tVar, e.timeNanosLit(*tr.Gte)),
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
	e.wr.Linef("final %s = %s.paths;", pVar, valVar)
	if fmr.HasConst {
		cond := fmt.Sprintf("!%s.fieldMaskEqual(%s, const <String>[%s])",
			dartRuntimeAlias, pVar, dartQuotedCSV(fmr.Const))
		e.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		itemVar := e.nextVar("_p")
		e.wr.Linef("for (final %s in %s) {", itemVar, pVar)
		e.wr.Indent()
		cond := fmt.Sprintf("!%s.fieldMaskMatchesAny(%s, const <String>[%s])",
			dartRuntimeAlias, itemVar, dartQuotedCSV(fmr.In))
		e.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
		e.wr.Dedent()
		e.wr.Line("}")
	}
	if len(fmr.NotIn) > 0 {
		itemVar := e.nextVar("_p")
		e.wr.Linef("for (final %s in %s) {", itemVar, pVar)
		e.wr.Indent()
		cond := fmt.Sprintf("%s.fieldMaskMatchesAny(%s, const <String>[%s])",
			dartRuntimeAlias, itemVar, dartQuotedCSV(fmr.NotIn))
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
	if itemsRules != nil && (itemsRules.Ignore == valir.IgnoreAlways || itemsRules.PGVMessageSkip) {
		return
	}
	if !hasExecutableElemRule(itemsRules, isMsgOrGroup(fld.Kind)) && !hasRepeatedMsg {
		return
	}

	idxVar := e.nextVar("_i")
	itemVar := e.nextVar("_item")
	e.wr.Linef("for (var %s = 0; %s < %s.length; %s++) {", idxVar, idxVar, valVar, idxVar)
	e.wr.Indent()
	e.wr.Linef("final %s = %s[%s];", itemVar, valVar, idxVar)
	e.wr.Linef("st.setTopIndex(%s);", idxVar)
	e.emitRepeatedItemRules(itemVar, fld, fd, itemsRules)
	if hasRepeatedMsg {
		e.emitSubMessageCall(itemVar, fd.Message())
	}
	e.wr.Line("if (st.stop()) { break; }")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("st.clearTopSubscript();")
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
			fmt.Sprintf("%s.length < %d", valVar, *rr.MinItems),
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s.length > %d", valVar, *rr.MaxItems),
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if !rr.Unique {
		return
	}
	if fld.Kind == protoreflect.BytesKind {
		e.emitViolationIf(
			fmt.Sprintf("!%s.uniqueBytes(%s)", dartRuntimeAlias, valVar),
			"repeated.unique", "repeated value must contain unique items", parent, false,
		)
	} else if !isMsgOrGroup(fld.Kind) {
		e.emitViolationIf(
			fmt.Sprintf("!%s.uniqueValues(%s)", dartRuntimeAlias, valVar),
			"repeated.unique", "repeated value must contain unique items", parent, false,
		)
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
			e.wr.Linef("final %s = %s.value;", wVar, itemVar)
			e.emitElemValueAndCEL(wVar, fld.WrapperKind, fd, itemsRules, false)

			return
		}
		targetVar := itemVar
		if fld.Kind == protoreflect.EnumKind {
			targetVar = e.nextVar("_en")
			e.wr.Linef("final %s = %s.value;", targetVar, itemVar)
		}
		e.emitElemValueAndCEL(targetVar, fld.Kind, fd, itemsRules, false)
	})
}

func (e *fileEmitter) emitElemValueAndCEL(
	valVar string,
	kind protoreflect.Kind,
	fd protoreflect.FieldDescriptor,
	elemRules *valir.FieldRules,
	forKey bool,
) {
	if elemRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(kind) {
		e.wr.Linef("if (%s) {", dartNonZeroExpr(valVar, kind))
		e.wr.Indent()
		e.emitValueRules(valVar, fd, elemRules, forKey)
		e.emitFieldCELRules(valVar, fd, elemRules, forKey)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}
	e.emitValueRules(valVar, fd, elemRules, forKey)
	e.emitFieldCELRules(valVar, fd, elemRules, forKey)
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

	e.emitMapEntryLoop(valVar, fld.Descriptor.MapKey(), valFD, keyRules, valRules, hasKeyChecks, hasValChecks, hasMapValMsg)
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
	keyFD, valFD protoreflect.FieldDescriptor,
	keyRules, valRules *valir.FieldRules,
	hasKeyChecks, hasValChecks, hasMapValMsg bool,
) {
	entryVar := e.nextVar("_me")
	kVar := e.nextVar("_mk")
	e.wr.Linef("for (final %s in %s.entries) {", entryVar, valVar)
	e.wr.Indent()
	e.wr.Linef("final %s = %s.key;", kVar, entryVar)
	e.emitMapKeySubscript(kVar, keyFD.Kind())
	if hasKeyChecks {
		e.emitMapKeyChecks(kVar, keyFD, keyRules)
	}
	if hasValChecks {
		vVar := e.nextVar("_mv")
		e.wr.Linef("final %s = %s.value;", vVar, entryVar)
		e.emitMapValueChecks(vVar, valFD, valRules, hasMapValMsg)
	}
	e.wr.Line("if (st.stop()) { break; }")
	e.wr.Dedent()
	e.wr.Line("}")
	e.wr.Line("st.clearTopSubscript();")
}

func (e *fileEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil || (mr.MinPairs == nil && mr.MaxPairs == nil) {
		return
	}
	cntVar := e.nextVar("_mcnt")
	e.wr.Linef("final %s = %s.length;", cntVar, valVar)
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
		e.wr.Linef("st.setTopStringKey(%s);", kVar)
	case protoreflect.BoolKind:
		e.wr.Linef("st.setTopBoolKey(%s);", kVar)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		e.needsFixnum = true
		e.wr.Linef("st.setTopUintKey(%s.Int64(%s));", dartFixnumAlias, kVar)
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		e.wr.Linef("st.setTopUintKey(%s);", kVar)
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		e.wr.Linef("st.setTopIntKey(%s);", kVar)
	default:
		e.needsFixnum = true
		e.wr.Linef("st.setTopIntKey(%s.Int64(%s));", dartFixnumAlias, kVar)
	}
}

func (e *fileEmitter) emitMapKeyChecks(kVar string, keyFD protoreflect.FieldDescriptor, keyRules *valir.FieldRules) {
	e.withRulePrefix("map.keys.", func() {
		e.emitElemValueAndCEL(kVar, keyFD.Kind(), keyFD, keyRules, true)
	})
}

func (e *fileEmitter) emitMapValueChecks(
	vVar string,
	valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
	hasMapValMsg bool,
) {
	if valRules != nil {
		e.withRulePrefix("map.values.", func() {
			e.emitMapValueRuleBody(vVar, valFD, valRules)
		})
	}
	if hasMapValMsg && valFD.Message() != nil {
		e.emitSubMessageCall(vVar, valFD.Message())
	}
}

func (e *fileEmitter) emitMapValueRuleBody(
	vVar string,
	valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
) {
	if valFD.Kind() == protoreflect.MessageKind && valFD.Message() != nil && isWrapperMsgName(string(valFD.Message().FullName())) {
		wVar := e.nextVar("_mw")
		e.wr.Linef("final %s = %s.value;", wVar, vVar)
		wKind := wrapperInnerKind(string(valFD.Message().FullName()))
		e.emitElemValueAndCEL(wVar, wKind, valFD, valRules, false)

		return
	}
	targetVar := vVar
	if valFD.Kind() == protoreflect.EnumKind {
		targetVar = e.nextVar("_en")
		e.wr.Linef("final %s = %s.value;", targetVar, vVar)
	}
	e.emitElemValueAndCEL(targetVar, valFD.Kind(), valFD, valRules, false)
}

func wrapperInnerKind(fullName string) protoreflect.Kind {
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
	if kind, ok := kindByName[fullName]; ok {
		return kind
	}

	return protoreflect.MessageKind
}

func (e *fileEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.wr.Linef("if (%s.isEmpty) {", valVar)
	e.wr.Indent()
	e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		dartQuote(ruleID+"_empty"), dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, rules.Shadow)
	e.wr.Dedent()
	e.wr.Linef("} else if (!(%s)) {", validExpr)
	e.wr.Indent()
	e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		dartQuote(ruleID), dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, rules.Shadow)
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
	e.wr.Linef("if (%s) {", cond)
	e.wr.Indent()
	e.wr.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		dartQuote(ruleID), dartQuote(rp), dartQuote(code), dartQuote(msg), forKey, rules.Shadow)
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

func formatDartNumericLits[T valir.NumericType](emitter *fileEmitter, vals []T) []string {
	out := make([]string, len(vals))
	for idx, val := range vals {
		out[idx] = formatDartNumericLit(emitter, val)
	}

	return out
}

func formatDartNumericLit[T valir.NumericType](emitter *fileEmitter, val T) string {
	switch typed := any(val).(type) {
	case float32:
		return formatDartFloat64Lit(float64(typed))
	case float64:
		return formatDartFloat64Lit(typed)
	case int32:
		return strconv.FormatInt(int64(typed), decimalBase)
	case int64:
		//nolint:gosec // Intentional 64-bit two's-complement bit reinterpretation for fixnum.Int64.fromInts.
		return emitter.internInt64(uint64(typed))
	case uint32:
		return strconv.FormatUint(uint64(typed), decimalBase)
	case uint64:
		return emitter.internInt64(typed)
	default:
		return fmt.Sprint(val)
	}
}

func formatDartFloat64Lit(val float64) string {
	switch {
	case math.IsNaN(val):
		return "double.nan"
	case math.IsInf(val, 1):
		return "double.infinity"
	case math.IsInf(val, -1):
		return "double.negativeInfinity"
	default:
		str := strconv.FormatFloat(val, 'g', -1, float64BitSize)
		if !strings.ContainsAny(str, ".eE") {
			return str + ".0"
		}

		return str
	}
}

func (e *fileEmitter) formatDurationNanosLits(durs []time.Duration) []string {
	out := make([]string, len(durs))
	for idx, dur := range durs {
		out[idx] = e.internBigInt(strconv.FormatInt(int64(dur), decimalBase))
	}

	return out
}

func (e *fileEmitter) timeNanosLit(ts time.Time) string {
	total := big.NewInt(ts.Unix())
	total.Mul(total, big.NewInt(nanosPerSecInt))
	total.Add(total, big.NewInt(int64(ts.Nanosecond())))

	return e.internBigInt(total.String())
}

func quoteSlice(items []string) []string {
	out := make([]string, len(items))
	for idx, item := range items {
		out[idx] = dartQuote(item)
	}

	return out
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

func skipKey(fields []string) string {
	return dartQuotedCSV(fields)
}

func collectSkipAssets(file *valir.File, fileHash string) ([]skipAsset, map[string]string) {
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
		id := fmt.Sprintf("_evSkip_%s_%d", fileHash, len(assets)+1)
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
	for _, msg := range file.Messages {
		walk(msg)
	}

	return assets, byKey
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
