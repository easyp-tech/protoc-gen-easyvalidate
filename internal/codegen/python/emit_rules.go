package python

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func (e *pyFileEmitter) withBlock(header string, body func()) {
	e.lineMaybeLong(header)
	e.w.Indent()
	before := e.w.Len()
	body()
	if e.w.Len() == before {
		e.w.Line("pass")
	}
	e.w.Dedent()
}

func (e *pyFileEmitter) emitOneofRequiredRules(msg *valir.Message, ctxIndex map[string]uint) {
	for _, oneof := range msg.Oneofs {
		if !oneof.Required {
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
			cond := fmt.Sprintf("not st.should_skip_field(%s) and msg.WhichOneof(%s) is None",
				pyStringLit(oneof.Name), pyStringLit(oneof.Name))
			e.withBlock("if "+cond+":", func() {
				e.lineMaybeLong(fmt.Sprintf("st.push_field(_ev_rt.FieldPathElement(field_name=%s))", pyStringLit(oneof.Name)))
				e.lineMaybeLong(fmt.Sprintf("_stop = st.add_violation(\"required\", \"\", %s, %s, False, False)",
					pyStringLit(code), pyStringLit(errMsg)))
				e.w.Line("st.pop_field()")
				e.withBlock("if _stop:", func() {
					e.w.Line("return")
				})
			})
		})
	}
}

func (e *pyFileEmitter) emitMessageOneofRules(msg *valir.Message) map[string]bool {
	msgOneofFields := make(map[string]bool)
	fieldByName := make(map[string]*valir.Field, len(msg.Fields))
	for _, fld := range msg.Fields {
		fieldByName[fld.Name] = fld
	}
	for _, mo := range msg.MessageOneofs {
		cntVar := e.nextVar("_mo_cnt")
		e.w.Linef("%s = 0", cntVar)
		for _, fn := range mo.Fields {
			msgOneofFields[fn] = true
			fld := fieldByName[fn]
			if fld == nil {
				continue
			}
			e.withBlock("if "+pyFieldPresenceExpr("msg", fld)+":", func() {
				e.w.Linef("%s += 1", cntVar)
			})
		}
		e.emitMessageOneofCheck(cntVar+" > 1", mo, "message.oneof", "only one of the fields may be set")
		if mo.Required {
			e.emitMessageOneofCheck(cntVar+" == 0", mo, "message.oneof.required", "at least one of the fields must be set")
		}
	}

	return msgOneofFields
}

func (e *pyFileEmitter) emitMessageOneofCheck(cond string, mo *valir.MessageOneofRule, codeRuleID, defMsg string) {
	code := mo.Code
	if code == "" {
		code, _ = valir.ResolveCode(e.irFile.CodePrefix, "", nil, codeRuleID)
	}
	errMsg := mo.ErrorMessage
	if errMsg == "" {
		errMsg = defMsg
	}
	addCall := fmt.Sprintf("st.add_violation(\"message.oneof\", \"\", %s, %s, False, False)",
		pyStringLit(code), pyStringLit(errMsg))
	e.withBlock(fmt.Sprintf("if %s and %s:", wrapPyCondForAnd(cond), addCall), func() {
		e.w.Line("return")
	})
}

func buildContextCond(ctxIndex map[string]uint, reqCtxs, skipCtxs []string, shadow bool) string {
	reqMask := computeContextMask(ctxIndex, reqCtxs)
	skipMask := computeContextMask(ctxIndex, skipCtxs)
	if reqMask == 0 && skipMask == 0 && !shadow {
		return ""
	}
	var condParts []string
	if shadow {
		condParts = append(condParts, "st.include_shadow")
	}
	if reqMask != 0 || skipMask != 0 {
		condParts = append(condParts, fmt.Sprintf("_ev_rt.context_allows(_ctx_mask, 0x%x, 0x%x)", reqMask, skipMask))
	}

	return strings.Join(condParts, " and ")
}

func (e *pyFileEmitter) emitContextWrapper(
	ctxIndex map[string]uint,
	reqCtxs, skipCtxs []string,
	shadow bool,
	body func(),
) {
	cond := buildContextCond(ctxIndex, reqCtxs, skipCtxs, shadow)
	if cond == "" {
		body()

		return
	}
	e.withBlock("if "+cond+":", body)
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

func (e *pyFileEmitter) emitNestedFieldRule(msg *valir.Message, nr *valir.NestedFieldRule, ctxIndex map[string]uint) {
	if nr.Rules == nil || len(nr.Steps) == 0 {
		return
	}
	_ = msg
	e.emitNestedStep("msg", nr.Steps, 0, nr.Rules, ctxIndex)
}

func (e *pyFileEmitter) emitNestedStep(
	curRecv string,
	steps []protoreflect.FieldDescriptor,
	idx int,
	leafRules *valir.FieldRules,
	ctxIndex map[string]uint,
) {
	if idx == len(steps)-1 {
		e.emitFieldOnRecv(curRecv, buildSyntheticField(steps[idx], leafRules), ctxIndex, false)

		return
	}
	stepDesc := steps[idx]
	stepName := string(stepDesc.Name())
	nextRecv := e.nextVar("_nr")
	e.withBlock(fmt.Sprintf("if %s.HasField(%s):", curRecv, pyStringLit(stepName)), func() {
		e.w.Linef("%s = %s", nextRecv, pyFieldAccess(curRecv, stepName))
		e.lineMaybeLong(fmt.Sprintf(
			"st.push_field(_ev_rt.FieldPathElement(field_number=%d, field_name=%s, field_type=%d))",
			stepDesc.Number(), pyStringLit(stepName), int32(stepDesc.Kind()),
		))
		e.emitNestedStep(nextRecv, steps, idx+1, leafRules, ctxIndex)
		e.w.Line("st.pop_field()")
	})
}

func buildSyntheticField(leafDesc protoreflect.FieldDescriptor, rules *valir.FieldRules) *valir.Field {
	synth := &valir.Field{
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
		msgName := string(leafDesc.Message().FullName())
		synth.MessageName = msgName
		if wk, isWrap := isWrapperMessage(msgName); isWrap {
			synth.IsWrapper = true
			synth.WrapperKind = wk
		}
	}

	return synth
}

func isSkippedField(rules *valir.FieldRules) bool {
	return rules != nil && (rules.Ignore == valir.IgnoreAlways || rules.PGVMessageSkip)
}

func (e *pyFileEmitter) emitFieldOnRecv(
	recv string,
	fld *valir.Field,
	ctxIndex map[string]uint,
	inMessageOneof bool,
) {
	rules := fld.Rules
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg := fieldMessageFlags(fld)
	if rules == nil && !hasNestedMsg && !hasRepeatedMsg && !hasMapValMsg {
		return
	}
	if isSkippedField(rules) {
		return
	}

	reqCtxs, skipCtxs, shadow := extractRuleContextSpec(rules)
	guardCond := fmt.Sprintf("not st.should_skip_field(%s)", pyStringLit(fld.Name))
	if ctxCond := buildContextCond(ctxIndex, reqCtxs, skipCtxs, shadow); ctxCond != "" {
		guardCond = ctxCond + " and " + guardCond
	}
	e.withBlock("if "+guardCond+":", func() {
		e.emitFieldCheckedBlock(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof)
	})
}

func extractRuleContextSpec(rules *valir.FieldRules) ([]string, []string, bool) {
	if rules == nil {
		return nil, nil, false
	}

	return rules.Contexts, rules.SkipContexts, rules.Shadow
}

func (e *pyFileEmitter) emitFieldCheckedBlock(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof bool,
) {
	e.lineMaybeLong("st.push_field(" + e.fieldPathElemExpr(fld) + ")")
	hasSkips := rules != nil && len(rules.SkippedFields) > 0
	if hasSkips {
		e.w.Linef("st.push_skips(%s)", e.skipVarByKey[skipKey(rules.SkippedFields)])
	}
	e.emitFieldBody(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof)
	if hasSkips {
		e.w.Line("st.pop_skips()")
	}
	e.w.Line("st.pop_field()")
	e.withBlock("if st.stop():", func() {
		e.w.Line("return")
	})
}

func fieldMessageFlags(fld *valir.Field) (bool, bool, bool) {
	isValidatedMsg := isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)
	hasNestedMsg := !fld.IsMap && fld.Cardinality != protoreflect.Repeated && isValidatedMsg
	hasRepeatedMsg := !fld.IsMap && fld.Cardinality == protoreflect.Repeated && isValidatedMsg
	hasMapValMsg := isValidatedMapValueMsg(fld)

	return hasNestedMsg, hasRepeatedMsg, hasMapValMsg
}

func isValidatedMapValueMsg(fld *valir.Field) bool {
	if !fld.IsMap || fld.MessageName == "" || isWKTLeaf(fld.MessageName) {
		return false
	}
	_, isWrap := isWrapperMessage(fld.MessageName)

	return !isWrap
}

func (e *pyFileEmitter) emitFieldBody(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof bool,
) {
	if rules != nil && rules.Required {
		e.emitRequiredFieldBody(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)

		return
	}

	skipCheck := buildFieldSkipCheck(recv, fld, rules, inMessageOneof)
	if skipCheck != "" {
		e.withBlock("if "+skipCheck+":", func() {
			e.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
		})

		return
	}
	e.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
}

func (e *pyFileEmitter) emitRequiredFieldBody(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, "required")
	msg := resolveMessage(rules, "required", "value is required")
	absentExpr := pyFieldAbsentExpr(recv, fld)
	e.withBlock("if "+absentExpr+":", func() {
		e.lineMaybeLong(fmt.Sprintf("st.add_violation(\"required\", %s, %s, %s, False, %s)",
			pyStringLit(e.rulePathPrefix+"required"), pyStringLit(code), pyStringLit(msg), pyBoolLit(rules.Shadow)))
	})
	e.withBlock("else:", func() {
		e.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
	})
}

func shouldIgnoreZeroValue(rules *valir.FieldRules, inMessageOneof bool) bool {
	if rules != nil && rules.Ignore == valir.IgnoreIfZeroValue {
		return true
	}

	return inMessageOneof && (rules == nil || rules.Ignore == valir.IgnoreUnspecified)
}

func buildPGVZeroSuffix(recv string, fld *valir.Field, rules *valir.FieldRules, ignoreZero bool) string {
	if ignoreZero && rules != nil && rules.PGVCompat && !isMsgOrGroup(fld.Kind) {
		return " and " + pyNonZeroExpr(pyFieldAccess(recv, fld.Name), fld.Kind)
	}

	return ""
}

func buildFieldSkipCheck(recv string, fld *valir.Field, rules *valir.FieldRules, inMessageOneof bool) string {
	ignoreZero := shouldIgnoreZeroValue(rules, inMessageOneof)
	pgvZeroSuffix := buildPGVZeroSuffix(recv, fld, rules, ignoreZero)

	switch {
	case fld.OneofName != "":
		return fmt.Sprintf("%s.WhichOneof(%s) == %s", recv, pyStringLit(fld.OneofName), pyStringLit(fld.Name)) + pgvZeroSuffix
	case fld.HasPresence:
		return fmt.Sprintf("%s.HasField(%s)", recv, pyStringLit(fld.Name)) + pgvZeroSuffix
	case ignoreZero:
		return buildImplicitZeroSkipCheck(recv, fld)
	default:
		return ""
	}
}

func buildImplicitZeroSkipCheck(recv string, fld *valir.Field) string {
	if fld.IsMap || fld.Cardinality == protoreflect.Repeated {
		return "len(" + pyFieldAccess(recv, fld.Name) + ") > 0"
	}
	if !isMsgOrGroup(fld.Kind) {
		return pyNonZeroExpr(pyFieldAccess(recv, fld.Name), fld.Kind)
	}

	return ""
}

func (e *pyFileEmitter) emitPresentFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	if e.emitSpecialPresentField(recv, fld, rules, hasRepeatedMsg, hasMapValMsg) {
		return
	}
	e.emitScalarOrMessageFieldValidation(recv, fld, rules, hasNestedMsg)
}

func (e *pyFileEmitter) emitSpecialPresentField(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasRepeatedMsg, hasMapValMsg bool,
) bool {
	if fld.IsWrapper && !fld.IsMap && fld.Cardinality != protoreflect.Repeated {
		e.emitWrapperFieldValidation(recv, fld, rules)

		return true
	}
	if fld.IsMap {
		e.emitMapFieldValidation(recv, fld, rules, hasMapValMsg)

		return true
	}
	if fld.Cardinality == protoreflect.Repeated {
		e.emitRepeatedFieldValidation(recv, fld, rules, hasRepeatedMsg)

		return true
	}

	return false
}

func (e *pyFileEmitter) emitScalarOrMessageFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg bool,
) {
	hasVal := hasExecutableValueRules(rules)
	hasCEL := hasCompiledCEL(rules)
	if !hasVal && !hasCEL && !hasNestedMsg {
		return
	}
	valVar := e.nextVar("_v")
	e.w.Linef("%s = %s", valVar, pyFieldAccess(recv, fld.Name))
	if hasVal {
		e.emitValueRules(valVar, fld.Descriptor, rules, false)
	}
	if hasCEL {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
	if hasNestedMsg {
		e.emitSubMessageCall(valVar, fld.MessageName)
	}
}

func (e *pyFileEmitter) emitWrapperFieldValidation(recv string, fld *valir.Field, rules *valir.FieldRules) {
	if rules == nil || (!hasExecutableValueRules(rules) && !hasCompiledCEL(rules)) {
		return
	}
	valVar := e.nextVar("_v")
	e.w.Linef("%s = %s", valVar, pyFieldAccess(recv, fld.Name))
	e.withBlock("if "+valVar+" is not None:", func() {
		unwrapped := e.nextVar("_w")
		e.w.Linef("%s = %s.value", unwrapped, valVar)
		if rules.Ignore == valir.IgnoreIfZeroValue {
			e.withBlock("if "+pyNonZeroExpr(unwrapped, fld.WrapperKind)+":", func() {
				e.emitValueRules(unwrapped, fld.Descriptor, rules, false)
				e.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
			})

			return
		}
		e.emitValueRules(unwrapped, fld.Descriptor, rules, false)
		e.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
	})
}

func (e *pyFileEmitter) emitMapFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	skipMapVal := rules != nil && rules.Map != nil && isSkippedField(rules.Map.Values)
	effMapValMsg := hasMapValMsg && !skipMapVal
	valIsMsg := isMsgOrGroup(fld.Descriptor.MapValue().Kind())
	if !effMapValMsg && !hasExecutableMapRules(rules, valIsMsg) && !hasCompiledCEL(rules) {
		return
	}
	valVar := e.nextVar("_v")
	e.w.Linef("%s = %s", valVar, pyFieldAccess(recv, fld.Name))
	e.emitMapValidation(valVar, fld, rules, effMapValMsg)
	if rules != nil {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
}

func (e *pyFileEmitter) emitRepeatedFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasRepeatedMsg bool,
) {
	skipRepItems := rules != nil && rules.Repeated != nil && isSkippedField(rules.Repeated.Items)
	effRepMsg := hasRepeatedMsg && !skipRepItems
	itemIsMsg := isMsgOrGroup(fld.Kind)
	if !effRepMsg && !hasExecutableRepeatedRules(rules, itemIsMsg) && !hasCompiledCEL(rules) {
		return
	}
	valVar := e.nextVar("_v")
	e.w.Linef("%s = %s", valVar, pyFieldAccess(recv, fld.Name))
	e.emitRepeatedValidation(valVar, fld, rules, effRepMsg)
	if rules != nil {
		e.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
}

func (e *pyFileEmitter) emitSubMessageCall(valVar, msgFullName string) {
	if msgFullName == "" || isWKTLeaf(msgFullName) {
		return
	}
	if subSlug, sameFile := e.slugByFullName[msgFullName]; sameFile {
		e.withBlock(fmt.Sprintf("if %s is not None and not st.stop():", valVar), func() {
			e.w.Linef("_validate_%s_state(%s, st)", subSlug, valVar)
		})

		return
	}
	md := e.msgDescByFull[msgFullName]
	if md == nil || md.ParentFile() == nil {
		return
	}
	extAlias, ok := e.extAliasByFile[md.ParentFile().Path()]
	if !ok {
		return
	}
	e.withBlock(fmt.Sprintf("if %s is not None and %s is not None and not st.stop():", valVar, extAlias), func() {
		e.w.Linef("%s.validate_with_state(%s, st)", extAlias, valVar)
	})
}

func (e *pyFileEmitter) emitFieldCELRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	for _, cr := range rules.CEL {
		if cr.Compiled == nil {
			continue
		}
		e.emitCELCheck(valVar, nil, fd, cr, forKey)
	}
	for _, pr := range rules.Predefined {
		for _, cr := range pr.Rules {
			if cr.Compiled == nil {
				continue
			}
			e.emitCELCheck(valVar, nil, fd, cr, forKey)
		}
	}
}

func (e *pyFileEmitter) emitValueRules(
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

func (e *pyFileEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
	switch {
	case rules.Float != nil:
		emitNumericRules(e, valVar, rules.Float, rules, forKey, true)
	case rules.Double != nil:
		emitNumericRules(e, valVar, rules.Double, rules, forKey, true)
	case rules.Int32 != nil:
		emitNumericRules(e, valVar, rules.Int32, rules, forKey, false)
	case rules.Int64 != nil:
		emitNumericRules(e, valVar, rules.Int64, rules, forKey, false)
	case rules.UInt32 != nil:
		emitNumericRules(e, valVar, rules.UInt32, rules, forKey, false)
	case rules.UInt64 != nil:
		emitNumericRules(e, valVar, rules.UInt64, rules, forKey, false)
	default:
		return false
	}

	return true
}

func (e *pyFileEmitter) emitNonNumericValueRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	forKey bool,
) {
	switch {
	case rules.Bool != nil:
		e.emitBoolRules(valVar, rules.Bool, rules, forKey)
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

func (e *pyFileEmitter) emitBoolRules(valVar string, br *valir.BoolRules, parent *valir.FieldRules, forKey bool) {
	if br.Const == nil {
		return
	}
	e.emitViolationIf(
		fmt.Sprintf("%s != %s", valVar, pyBoolLit(*br.Const)),
		"bool.const",
		fmt.Sprintf("value must equal %t", *br.Const),
		parent, forKey,
	)
}

func emitNumericRules[T valir.NumericType](
	emitter *pyFileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	isFloat bool,
) {
	emitNumericFiniteAndConst(emitter, valVar, num, parent, forKey, isFloat)
	hasLow := num.Gt != nil || num.Gte != nil
	hasHigh := num.Lt != nil || num.Lte != nil
	if hasLow && hasHigh {
		emitNumericRange(emitter, valVar, num, parent, forKey)
	} else {
		emitNumericSingleBounds(emitter, valVar, num, parent, forKey)
	}
	emitNumericSets(emitter, valVar, num, parent, forKey)
}

func emitNumericFiniteAndConst[T valir.NumericType](
	emitter *pyFileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	isFloat bool,
) {
	prefix := num.RulePrefix
	if isFloat && num.Finite != nil && *num.Finite {
		emitter.emitViolationIf(
			fmt.Sprintf("not _ev_rt.is_finite(%s)", valVar),
			prefix+".finite", "value must be finite", parent, forKey,
		)
	}
	if num.Const != nil {
		lit := pyNumericLit(*num.Const)
		emitter.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			prefix+".const", fmt.Sprintf("value must equal %v", *num.Const), parent, forKey,
		)
	}
}

func emitNumericSets[T valir.NumericType](
	emitter *pyFileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if len(num.In) > 0 {
		emitter.emitMembershipCheck(valVar, pyNumericLits(num.In), false, prefix+".in", "value must be in list", parent, forKey)
	}
	if len(num.NotIn) > 0 {
		emitter.emitMembershipCheck(valVar, pyNumericLits(num.NotIn), true, prefix+".not_in", "value must not be in list", parent, forKey)
	}
}

func emitNumericRange[T valir.NumericType](
	emitter *pyFileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit, highLit := pyNumericLit(lowVal), pyNumericLit(highVal)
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
		cond := fmt.Sprintf("not (%s %s %s and %s %s %s)", valVar, lowOp, lowLit, valVar, highOp, highLit)
		msg := fmt.Sprintf("value must be within range (%v, %v)", lowVal, highVal)
		emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix, rulePathLeaf, msg, parent, forKey)

		return
	}
	cond := fmt.Sprintf("not (%s %s %s or %s %s %s)", valVar, lowOp, lowLit, valVar, highOp, highLit)
	msg := fmt.Sprintf("value must be outside range (%v, %v)", highVal, lowVal)
	emitter.emitRuleViolationIf(cond, prefix+"."+ruleSuffix+"_exclusive", rulePathLeaf, msg, parent, forKey)
}

func emitNumericSingleBounds[T valir.NumericType](
	emitter *pyFileEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("not (%s < %s)", valVar, pyNumericLit(*num.Lt)),
			prefix+".lt", fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey,
		)
	}
	if num.Lte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("not (%s <= %s)", valVar, pyNumericLit(*num.Lte)),
			prefix+".lte", fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey,
		)
	}
	if num.Gt != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("not (%s > %s)", valVar, pyNumericLit(*num.Gt)),
			prefix+".gt", fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey,
		)
	}
	if num.Gte != nil {
		emitter.emitViolationIf(
			fmt.Sprintf("not (%s >= %s)", valVar, pyNumericLit(*num.Gte)),
			prefix+".gte", fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey,
		)
	}
}

func (e *pyFileEmitter) emitMembershipCheck(
	valVar string,
	lits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	container := pySetLit(lits)
	op := "not in"
	if negate {
		op = "in"
	}
	e.emitViolationIf(fmt.Sprintf("%s %s %s", valVar, op, container), ruleID, defMsg, parent, forKey)
}

func (e *pyFileEmitter) emitStringRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	e.emitStringLengthRules(valVar, str, parent, forKey)
	e.emitStringPatternAndMatchRules(valVar, str, parent, forKey)
	e.emitStringWellKnownRules(valVar, str, parent, forKey)
}

func (e *pyFileEmitter) emitStringLengthRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	if str.Const != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, pyStringLit(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len != nil || str.MinLen != nil || str.MaxLen != nil {
		lenVar := e.nextVar("_rlen")
		e.w.Linef("%s = len(%s)", lenVar, valVar)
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
	e.emitStringByteLengthRules(valVar, str, parent, forKey)
}

func (e *pyFileEmitter) emitStringByteLengthRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.LenBytes == nil && str.MinBytes == nil && str.MaxBytes == nil {
		return
	}
	blenVar := e.nextVar("_blen")
	e.w.Linef("%s = _ev_rt.utf8_byte_len(%s)", blenVar, valVar)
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

func (e *pyFileEmitter) emitStringPatternAndMatchRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if str.PatternAssetID != "" {
		e.emitViolationIf(
			fmt.Sprintf("%s.search(%s) is None", e.reVar(str.PatternAssetID), valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		e.emitViolationIf(
			fmt.Sprintf("not %s.startswith(%s)", valVar, pyStringLit(*str.Prefix)),
			"string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey,
		)
	}
	if str.Suffix != nil {
		e.emitViolationIf(
			fmt.Sprintf("not %s.endswith(%s)", valVar, pyStringLit(*str.Suffix)),
			"string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey,
		)
	}
	if str.Contains != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s not in %s", pyStringLit(*str.Contains), valVar),
			"string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey,
		)
	}
	if str.NotContains != nil {
		e.emitViolationIf(
			fmt.Sprintf("%s in %s", pyStringLit(*str.NotContains), valVar),
			"string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *str.NotContains), parent, forKey,
		)
	}
	if len(str.In) > 0 {
		e.emitMembershipCheck(valVar, pyQuotedList(str.In), false, "string.in", "value must be in list", parent, forKey)
	}
	if len(str.NotIn) > 0 {
		e.emitMembershipCheck(valVar, pyQuotedList(str.NotIn), true, "string.not_in", "value must not be in list", parent, forKey)
	}
}

type pyFormatSpec struct {
	enabled bool
	rtFunc  string
	extra   string
	ruleID  string
	msg     string
	noEmpty bool
}

func buildStringFormatSpecs(str *valir.StringRules) []pyFormatSpec {
	return []pyFormatSpec{
		{str.Email, "is_email", "", "string.email", "value must be a valid email address", false},
		{str.Hostname, "is_hostname", "", "string.hostname", "value must be a valid hostname", false},
		{str.IP, "is_ip", "", "string.ip", "value must be a valid IP address", false},
		{str.IPv4, "is_ipv4", "", "string.ipv4", "value must be a valid IPv4 address", false},
		{str.IPv6, "is_ipv6", "", "string.ipv6", "value must be a valid IPv6 address", false},
		{str.URI, "is_uri", "", "string.uri", "value must be a valid URI", false},
		{str.URIRef, "is_uri_ref", "", "string.uri_ref", "value must be a valid URI reference", true},
		{str.Address, "is_address", "", "string.address", "value must be a valid hostname or IP address", false},
		{str.UUID, "is_uuid", "", "string.uuid", "value must be a valid UUID", false},
		{str.TUUID, "is_tuuid", "", "string.tuuid", "value must be a valid trimmed UUID", false},
		{str.IPWithPrefixLen, "is_ip_with_prefixlen", "", "string.ip_with_prefixlen", "value must be a valid IP with prefix length", false},
		{
			str.IPv4WithPrefixLn, "is_ipv4_with_prefixlen", "",
			"string.ipv4_with_prefixlen", "value must be a valid IPv4 with prefix length", false,
		},
		{
			str.IPv6WithPrefixLn, "is_ipv6_with_prefixlen", "",
			"string.ipv6_with_prefixlen", "value must be a valid IPv6 with prefix length", false,
		},
		{str.IPPrefix, "is_ip_prefix", "", "string.ip_prefix", "value must be a valid IP network prefix", false},
		{str.IPv4Prefix, "is_ipv4_prefix", "", "string.ipv4_prefix", "value must be a valid IPv4 network prefix", false},
		{str.IPv6Prefix, "is_ipv6_prefix", "", "string.ipv6_prefix", "value must be a valid IPv6 network prefix", false},
		{str.HostAndPort, "is_host_and_port", ", True", "string.host_and_port", "value must be a valid host:port", false},
		{str.ULID, "is_ulid", "", "string.ulid", "value must be a valid ULID", false},
		{str.ProtobufFQN, "is_protobuf_fqn", "", "string.protobuf_fqn", "value must be a valid protobuf FQN", false},
		{str.ProtobufDotFQN, "is_protobuf_dot_fqn", "", "string.protobuf_dot_fqn", "value must be a valid dot-prefixed protobuf FQN", false},
	}
}

func (e *pyFileEmitter) emitStringWellKnownRules(
	valVar string,
	str *valir.StringRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	for _, spec := range buildStringFormatSpecs(str) {
		if !spec.enabled {
			continue
		}
		expr := fmt.Sprintf("_ev_rt.%s(%s%s)", spec.rtFunc, valVar, spec.extra)
		if spec.noEmpty {
			e.emitViolationIf("not "+expr, spec.ruleID, spec.msg, parent, forKey)
		} else {
			e.emitStringFormatCheck(valVar, expr, spec.ruleID, spec.ruleID, spec.msg, parent, forKey)
		}
	}
	e.emitStringWellKnownRegex(valVar, str, parent, forKey)
}

func (e *pyFileEmitter) emitStringWellKnownRegex(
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
		expr := fmt.Sprintf("_ev_rt.is_http_header_name(%s, %s)", valVar, pyBoolLit(strict))
		e.emitStringFormatCheck(valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("not _ev_rt.is_http_header_value(%s, %s)", valVar, pyBoolLit(strict))
		e.emitRuleViolationIf(cond, "string.well_known_regex.header_value",
			"string.well_known_regex", "value must be a valid HTTP header value", parent, forKey)
	}
}

func (e *pyFileEmitter) emitBytesRules(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	e.emitBytesLengthAndPattern(valVar, br, parent, forKey)
	e.emitBytesSubstringAndSet(valVar, br, parent, forKey)
	e.emitBytesWellKnown(valVar, br, parent, forKey)
}

func (e *pyFileEmitter) emitBytesLengthAndPattern(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.HasConst {
		e.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, pyBytesLit(br.Const)),
			"bytes.const", "value does not equal required bytes", parent, forKey,
		)
	}
	if br.Len != nil {
		e.emitViolationIf(
			fmt.Sprintf("len(%s) != %d", valVar, *br.Len),
			"bytes.len", fmt.Sprintf("value length must be %d bytes", *br.Len), parent, forKey,
		)
	}
	if br.MinLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("len(%s) < %d", valVar, *br.MinLen),
			"bytes.min_len", fmt.Sprintf("value length must be at least %d bytes", *br.MinLen), parent, forKey,
		)
	}
	if br.MaxLen != nil {
		e.emitViolationIf(
			fmt.Sprintf("len(%s) > %d", valVar, *br.MaxLen),
			"bytes.max_len", fmt.Sprintf("value length must be at most %d bytes", *br.MaxLen), parent, forKey,
		)
	}
	if br.PatternAssetID != "" {
		matchVar := e.nextVar("_bm")
		e.w.Linef("%s = _ev_rt.bytes_regex_match(%s, %s, st.set_runtime_error)", matchVar, e.reVar(br.PatternAssetID), valVar)
		e.withBlock(fmt.Sprintf("if %s is None:", matchVar), func() {
			e.w.Line("return")
		})
		e.emitViolationIf("not "+matchVar, "bytes.pattern", "value does not match regex pattern", parent, forKey)
	}
}

func (e *pyFileEmitter) emitBytesSubstringAndSet(
	valVar string,
	br *valir.BytesRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if br.HasPrefix {
		e.emitViolationIf(
			fmt.Sprintf("not %s.startswith(%s)", valVar, pyBytesLit(br.Prefix)),
			"bytes.prefix", "value does not have required prefix", parent, forKey,
		)
	}
	if br.HasSuffix {
		e.emitViolationIf(
			fmt.Sprintf("not %s.endswith(%s)", valVar, pyBytesLit(br.Suffix)),
			"bytes.suffix", "value does not have required suffix", parent, forKey,
		)
	}
	if br.HasContains {
		e.emitViolationIf(
			fmt.Sprintf("%s not in %s", pyBytesLit(br.Contains), valVar),
			"bytes.contains", "value does not contain required bytes", parent, forKey,
		)
	}
	if len(br.In) > 0 {
		lits := make([]string, len(br.In))
		for idx, item := range br.In {
			lits[idx] = pyBytesLit(item)
		}
		e.emitMembershipCheck(valVar, lits, false, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	if len(br.NotIn) > 0 {
		lits := make([]string, len(br.NotIn))
		for idx, item := range br.NotIn {
			lits[idx] = pyBytesLit(item)
		}
		e.emitMembershipCheck(valVar, lits, true, "bytes.not_in", "value must not be in forbidden list", parent, forKey)
	}
}

func (e *pyFileEmitter) emitBytesWellKnown(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	if br.IP {
		e.emitViolationIf(fmt.Sprintf("not _ev_rt.is_ip_bytes(%s)", valVar), "bytes.ip", "value must be a valid IP address", parent, forKey)
	}
	if br.IPv4 {
		e.emitViolationIf(
			fmt.Sprintf("not _ev_rt.is_ipv4_bytes(%s)", valVar),
			"bytes.ipv4", "value must be a valid IPv4 address", parent, forKey,
		)
	}
	if br.IPv6 {
		e.emitViolationIf(
			fmt.Sprintf("not _ev_rt.is_ipv6_bytes(%s)", valVar),
			"bytes.ipv6", "value must be a valid IPv6 address", parent, forKey,
		)
	}
	if br.UUID {
		code, _ := valir.ResolveCode(e.irFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
		msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
		rp := e.rulePathPrefix + "bytes.uuid"
		e.withBlock(fmt.Sprintf("if len(%s) == 0:", valVar), func() {
			e.emitAddViolationReturn("bytes.uuid_empty", rp, code, msg, forKey, parent.Shadow)
		})
		e.withBlock(fmt.Sprintf("elif not _ev_rt.is_uuid_bytes(%s) and %s:",
			valVar, formatAddViolationCall("bytes.uuid", rp, code, msg, forKey, parent.Shadow)), func() {
			e.w.Line("return")
		})
	}
}

func (e *pyFileEmitter) emitEnumRules(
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
		vals := collectDefinedEnumNums(fd.Enum())
		e.emitMembershipCheck(valVar, vals, false, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		e.emitMembershipCheck(valVar, pyNumericLits(er.In), false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		e.emitMembershipCheck(valVar, pyNumericLits(er.NotIn), true, "enum.not_in", "value must not be in list", parent, forKey)
	}
}

func collectDefinedEnumNums(ed protoreflect.EnumDescriptor) []string {
	seen := make(map[int32]struct{}, ed.Values().Len())
	nums := make([]int32, 0, ed.Values().Len())
	for idx := range ed.Values().Len() {
		num := int32(ed.Values().Get(idx).Number())
		if _, exists := seen[num]; exists {
			continue
		}
		seen[num] = struct{}{}
		nums = append(nums, num)
	}
	slices.Sort(nums)
	out := make([]string, len(nums))
	for idx, num := range nums {
		out[idx] = strconv.FormatInt(int64(num), decimalBase)
	}

	return out
}

func (e *pyFileEmitter) emitAnyRules(valVar string, ar *valir.AnyRules, parent *valir.FieldRules, forKey bool) {
	e.withBlock("if "+valVar+" is not None:", func() {
		tuVar := e.nextVar("_tu")
		e.w.Linef("%s = %s.type_url", tuVar, valVar)
		if len(ar.In) > 0 {
			e.emitMembershipCheck(tuVar, pyQuotedList(ar.In), false, "any.in", "type URL must be in allowed list", parent, forKey)
		}
		if len(ar.NotIn) > 0 {
			e.emitMembershipCheck(tuVar, pyQuotedList(ar.NotIn), true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
		}
	})
}

func (e *pyFileEmitter) emitDurationRules(valVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	e.withBlock("if "+valVar+" is not None:", func() {
		dVar := e.nextVar("_dur")
		e.w.Linef("%s = _ev_rt.dur_to_ns(%s)", dVar, valVar)
		if dr.Const != nil {
			e.emitViolationIf(
				fmt.Sprintf("%s != %s", dVar, pyDurationNanosLit(*dr.Const)),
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
			e.emitMembershipCheck(dVar, pyDurationNanosList(dr.In), false, "duration.in", "duration must be in list", parent, forKey)
		}
		if len(dr.NotIn) > 0 {
			e.emitMembershipCheck(dVar, pyDurationNanosList(dr.NotIn), true, "duration.not_in", "duration must not be in list", parent, forKey)
		}
	})
}

func (e *pyFileEmitter) emitDurationRange(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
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
	lowExpr := fmt.Sprintf("%s %s %s", dVar, lowOp, pyDurationNanosLit(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", dVar, highOp, pyDurationNanosLit(highVal))
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("not (%s and %s)", lowExpr, highExpr),
			"duration."+suf, rpLeaf, "duration out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(fmt.Sprintf("not (%s or %s)", lowExpr, highExpr),
		"duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey)
}

func (e *pyFileEmitter) emitDurationSingleBounds(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	if dr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s < %s)", dVar, pyDurationNanosLit(*dr.Lt)),
			"duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s <= %s)", dVar, pyDurationNanosLit(*dr.Lte)),
			"duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s > %s)", dVar, pyDurationNanosLit(*dr.Gt)),
			"duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s >= %s)", dVar, pyDurationNanosLit(*dr.Gte)),
			"duration.gte", "duration must be greater than or equal to bound", parent, forKey)
	}
}

func (e *pyFileEmitter) emitTimestampRules(valVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	e.withBlock("if "+valVar+" is not None:", func() {
		tVar := e.nextVar("_ts")
		e.w.Linef("%s = _ev_rt.ts_to_ns(%s)", tVar, valVar)
		if tr.Const != nil {
			e.emitViolationIf(
				fmt.Sprintf("%s != %s", tVar, pyTimestampNanosLit(*tr.Const)),
				"timestamp.const", "timestamp must equal required value", parent, forKey,
			)
		}
		if tr.LtNow {
			e.emitViolationIf(fmt.Sprintf("not (%s < st.now_ns())", tVar),
				"timestamp.lt_now", "timestamp must be before now", parent, forKey)
		}
		if tr.GtNow {
			e.emitViolationIf(fmt.Sprintf("not (%s > st.now_ns())", tVar),
				"timestamp.gt_now", "timestamp must be after now", parent, forKey)
		}
		if tr.Within != nil {
			wLit := pyDurationNanosLit(*tr.Within)
			e.emitViolationIf(fmt.Sprintf("abs(%s - st.now_ns()) > %s", tVar, wLit),
				"timestamp.within", "timestamp must be within duration of now", parent, forKey)
		}
		hasLow := tr.Gt != nil || tr.Gte != nil
		hasHigh := tr.Lt != nil || tr.Lte != nil
		if hasLow && hasHigh {
			e.emitTimestampRange(tVar, tr, parent, forKey)
		} else {
			e.emitTimestampSingleBounds(tVar, tr, parent, forKey)
		}
	})
}

func (e *pyFileEmitter) emitTimestampRange(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	lowVal, lowInc := timeBound(tr.Gt, tr.Gte)
	highVal, highInc := timeBound(tr.Lt, tr.Lte)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	suf := rangeRuleSuffix(lowInc, highInc)
	rpLeaf := "timestamp.gt"
	if lowInc {
		rpLeaf = "timestamp.gte"
	}
	lowExpr := fmt.Sprintf("%s %s %s", tVar, lowOp, pyTimestampNanosLit(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", tVar, highOp, pyTimestampNanosLit(highVal))
	if lowVal.Before(highVal) || (lowVal.Equal(highVal) && lowInc && highInc) {
		e.emitRuleViolationIf(fmt.Sprintf("not (%s and %s)", lowExpr, highExpr),
			"timestamp."+suf, rpLeaf, "timestamp out of range", parent, forKey)

		return
	}
	e.emitRuleViolationIf(fmt.Sprintf("not (%s or %s)", lowExpr, highExpr),
		"timestamp."+suf+"_exclusive", rpLeaf, "timestamp must be outside range", parent, forKey)
}

func (e *pyFileEmitter) emitTimestampSingleBounds(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	if tr.Lt != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s < %s)", tVar, pyTimestampNanosLit(*tr.Lt)),
			"timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s <= %s)", tVar, pyTimestampNanosLit(*tr.Lte)),
			"timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s > %s)", tVar, pyTimestampNanosLit(*tr.Gt)),
			"timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		e.emitViolationIf(fmt.Sprintf("not (%s >= %s)", tVar, pyTimestampNanosLit(*tr.Gte)),
			"timestamp.gte", "timestamp must be at or after bound", parent, forKey)
	}
}

func (e *pyFileEmitter) emitFieldMaskRules(valVar string, fmr *valir.FieldMaskRules, parent *valir.FieldRules, forKey bool) {
	e.withBlock("if "+valVar+" is not None:", func() {
		pVar := e.nextVar("_fmp")
		e.w.Linef("%s = %s.paths", pVar, valVar)
		if fmr.HasConst {
			cond := fmt.Sprintf("not _ev_rt.field_mask_equal(%s, %s)", pVar, pyTupleLit(pyQuotedList(fmr.Const)))
			e.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
		}
		if len(fmr.In) > 0 {
			itemVar := e.nextVar("_p")
			e.withBlock(fmt.Sprintf("for %s in %s:", itemVar, pVar), func() {
				cond := fmt.Sprintf("not _ev_rt.field_mask_matches_any(%s, %s)", itemVar, pyTupleLit(pyQuotedList(fmr.In)))
				e.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
			})
		}
		if len(fmr.NotIn) > 0 {
			itemVar := e.nextVar("_p")
			e.withBlock(fmt.Sprintf("for %s in %s:", itemVar, pVar), func() {
				cond := fmt.Sprintf("_ev_rt.field_mask_matches_any(%s, %s)", itemVar, pyTupleLit(pyQuotedList(fmr.NotIn)))
				e.emitViolationIf(cond, "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
			})
		}
	})
}

func (e *pyFileEmitter) emitRepeatedValidation(
	valVar string,
	fld *valir.Field,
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
	e.withBlock(fmt.Sprintf("for %s, %s in enumerate(%s):", idxVar, itemVar, valVar), func() {
		e.w.Linef("st.set_top_index(%s)", idxVar)
		e.emitRepeatedItemRules(itemVar, fld, itemsRules)
		if hasRepeatedMsg {
			e.emitSubMessageCall(itemVar, fld.MessageName)
		}
		e.withBlock("if st.stop():", func() {
			e.w.Line("break")
		})
	})
	e.w.Line("st.clear_top_subscript()")
}

func (e *pyFileEmitter) emitRepeatedBoundsAndUnique(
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
			fmt.Sprintf("len(%s) < %d", valVar, *rr.MinItems),
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		e.emitViolationIf(
			fmt.Sprintf("len(%s) > %d", valVar, *rr.MaxItems),
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if rr.Unique && !isMsgOrGroup(fld.Kind) {
		e.emitViolationIf(
			fmt.Sprintf("not _ev_rt.unique_items(%s)", valVar),
			"repeated.unique", "repeated value must contain unique items", parent, false,
		)
	}
}

func (e *pyFileEmitter) emitRepeatedItemRules(itemVar string, fld *valir.Field, itemsRules *valir.FieldRules) {
	if itemsRules == nil {
		return
	}
	e.withRulePrefix("repeated.items.", func() {
		if itemsRules.Required && isMsgOrGroup(fld.Kind) {
			code, _ := valir.ResolveCode(e.irFile.CodePrefix, itemsRules.Code, itemsRules.RuleCodes, "required")
			msg := resolveMessage(itemsRules, "required", "value is required")
			e.withBlock(fmt.Sprintf("if %s is None:", itemVar), func() {
				e.lineMaybeLong(fmt.Sprintf("st.add_violation(\"required\", %s, %s, %s, False, %s)",
					pyStringLit(e.rulePathPrefix+"required"), pyStringLit(code), pyStringLit(msg), pyBoolLit(itemsRules.Shadow)))
				e.withBlock("if st.stop():", func() {
					e.w.Line("break")
				})
				e.w.Line("continue")
			})
		}
		if fld.IsWrapper {
			e.withBlock(fmt.Sprintf("if %s is not None:", itemVar), func() {
				wVar := e.nextVar("_iw")
				e.w.Linef("%s = %s.value", wVar, itemVar)
				e.emitValueRules(wVar, fld.Descriptor, itemsRules, false)
				e.emitFieldCELRules(wVar, fld.Descriptor, itemsRules, false)
			})

			return
		}
		if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(fld.Kind) {
			e.withBlock("if "+pyNonZeroExpr(itemVar, fld.Kind)+":", func() {
				e.emitValueRules(itemVar, fld.Descriptor, itemsRules, false)
				e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
			})

			return
		}
		e.emitValueRules(itemVar, fld.Descriptor, itemsRules, false)
		e.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
	})
}

type mapCheckPlan struct {
	keyRules     *valir.FieldRules
	valRules     *valir.FieldRules
	noSparse     bool
	hasKeyChecks bool
	hasValChecks bool
}

func buildMapCheckPlan(mr *valir.MapRules, valFD protoreflect.FieldDescriptor, hasMapValMsg bool) mapCheckPlan {
	var plan mapCheckPlan
	if mr != nil {
		plan.keyRules = mr.Keys
		plan.valRules = mr.Values
		plan.noSparse = mr.NoSparse
	}
	plan.hasKeyChecks = plan.keyRules != nil && plan.keyRules.Ignore != valir.IgnoreAlways &&
		hasExecutableElemRule(plan.keyRules, false)
	skipVal := isSkippedField(plan.valRules)
	plan.hasValChecks = !skipVal && (hasExecutableElemRule(plan.valRules, isMsgOrGroup(valFD.Kind())) || hasMapValMsg || plan.noSparse)

	return plan
}

func (e *pyFileEmitter) emitMapValidation(
	valVar string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	var mr *valir.MapRules
	if rules != nil {
		mr = rules.Map
	}
	e.emitMapPairBounds(valVar, mr, rules)

	valFD := fld.Descriptor.MapValue()
	plan := buildMapCheckPlan(mr, valFD, hasMapValMsg)
	if !plan.hasKeyChecks && !plan.hasValChecks {
		return
	}

	e.emitMapLoop(valVar, fld, rules, valFD, plan, hasMapValMsg)
	e.w.Line("st.clear_top_subscript()")
}

func (e *pyFileEmitter) emitMapLoop(
	valVar string,
	fld *valir.Field,
	rules *valir.FieldRules,
	valFD protoreflect.FieldDescriptor,
	plan mapCheckPlan,
	hasMapValMsg bool,
) {
	kVar := e.nextVar("_mk")
	keyFD := fld.Descriptor.MapKey()
	if plan.hasValChecks {
		vVar := e.nextVar("_mv")
		e.withBlock(fmt.Sprintf("for %s, %s in %s.items():", kVar, vVar, valVar), func() {
			e.emitMapKeySubscript(kVar, keyFD.Kind())
			if plan.hasKeyChecks {
				e.emitMapKeyChecks(kVar, keyFD, plan.keyRules)
			}
			e.emitMapValueChecks(vVar, fld.MessageName, valFD, plan.valRules, rules, plan.noSparse, hasMapValMsg)
			e.withBlock("if st.stop():", func() {
				e.w.Line("break")
			})
		})

		return
	}
	e.withBlock(fmt.Sprintf("for %s in %s:", kVar, valVar), func() {
		e.emitMapKeySubscript(kVar, keyFD.Kind())
		e.emitMapKeyChecks(kVar, keyFD, plan.keyRules)
		e.withBlock("if st.stop():", func() {
			e.w.Line("break")
		})
	})
}

func (e *pyFileEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil {
		return
	}
	if mr.MinPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("len(%s) < %d", valVar, *mr.MinPairs),
			"map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), parent, false,
		)
	}
	if mr.MaxPairs != nil {
		e.emitViolationIf(
			fmt.Sprintf("len(%s) > %d", valVar, *mr.MaxPairs),
			"map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), parent, false,
		)
	}
}

func (e *pyFileEmitter) emitMapKeySubscript(kVar string, keyKind protoreflect.Kind) {
	switch keyKind {
	case protoreflect.StringKind:
		e.w.Linef("st.set_top_string_key(%s)", kVar)
	case protoreflect.BoolKind:
		e.w.Linef("st.set_top_bool_key(%s)", kVar)
	case protoreflect.Uint32Kind, protoreflect.Uint64Kind, protoreflect.Fixed32Kind, protoreflect.Fixed64Kind:
		e.w.Linef("st.set_top_uint_key(%s)", kVar)
	default:
		e.w.Linef("st.set_top_int_key(%s)", kVar)
	}
}

func (e *pyFileEmitter) emitMapKeyChecks(kVar string, keyFD protoreflect.FieldDescriptor, keyRules *valir.FieldRules) {
	e.withRulePrefix("map.keys.", func() {
		if keyRules.Ignore == valir.IgnoreIfZeroValue {
			e.withBlock("if "+pyNonZeroExpr(kVar, keyFD.Kind())+":", func() {
				e.emitValueRules(kVar, keyFD, keyRules, true)
				e.emitFieldCELRules(kVar, keyFD, keyRules, true)
			})

			return
		}
		e.emitValueRules(kVar, keyFD, keyRules, true)
		e.emitFieldCELRules(kVar, keyFD, keyRules, true)
	})
}

func (e *pyFileEmitter) emitMapValueChecks(
	vVar, msgName string,
	valFD protoreflect.FieldDescriptor,
	valRules, parent *valir.FieldRules,
	noSparse, hasMapValMsg bool,
) {
	if noSparse && valFD.Kind() == protoreflect.MessageKind {
		e.emitViolationIf(vVar+" is None", "map.no_sparse", "map value must not be nil", parent, false)
	}
	if valRules != nil {
		e.withRulePrefix("map.values.", func() {
			e.emitMapValueRuleBody(vVar, msgName, valFD, valRules)
		})
	}
	if hasMapValMsg {
		e.emitSubMessageCall(vVar, msgName)
	}
}

func (e *pyFileEmitter) emitMapValueRuleBody(
	vVar, msgName string,
	valFD protoreflect.FieldDescriptor,
	valRules *valir.FieldRules,
) {
	if valRules.Required && isMsgOrGroup(valFD.Kind()) {
		code, _ := valir.ResolveCode(e.irFile.CodePrefix, valRules.Code, valRules.RuleCodes, "required")
		msg := resolveMessage(valRules, "required", "value is required")
		e.withBlock(fmt.Sprintf("if %s is None:", vVar), func() {
			e.lineMaybeLong(fmt.Sprintf("st.add_violation(\"required\", %s, %s, %s, False, %s)",
				pyStringLit(e.rulePathPrefix+"required"), pyStringLit(code), pyStringLit(msg), pyBoolLit(valRules.Shadow)))
			e.withBlock("if st.stop():", func() {
				e.w.Line("break")
			})
			e.w.Line("continue")
		})
	}
	if _, isWrap := isWrapperMessage(msgName); isWrap {
		e.withBlock(fmt.Sprintf("if %s is not None:", vVar), func() {
			wVar := e.nextVar("_mw")
			e.w.Linef("%s = %s.value", wVar, vVar)
			e.emitValueRules(wVar, valFD, valRules, false)
			e.emitFieldCELRules(wVar, valFD, valRules, false)
		})

		return
	}
	if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(valFD.Kind()) {
		e.withBlock("if "+pyNonZeroExpr(vVar, valFD.Kind())+":", func() {
			e.emitValueRules(vVar, valFD, valRules, false)
			e.emitFieldCELRules(vVar, valFD, valRules, false)
		})

		return
	}
	e.emitValueRules(vVar, valFD, valRules, false)
	e.emitFieldCELRules(vVar, valFD, valRules, false)
}

func (e *pyFileEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	e.withBlock(fmt.Sprintf(`if %s == "":`, valVar), func() {
		e.emitAddViolationReturn(ruleID+"_empty", rp, code, msg, forKey, rules.Shadow)
	})
	e.withBlock(fmt.Sprintf("elif not %s and %s:", validExpr, formatAddViolationCall(ruleID, rp, code, msg, forKey, rules.Shadow)), func() {
		e.w.Line("return")
	})
}

func (e *pyFileEmitter) emitViolationIf(cond, ruleID, defMsg string, rules *valir.FieldRules, forKey bool) {
	e.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, rules, forKey)
}

func (e *pyFileEmitter) emitRuleViolationIf(
	cond, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(e.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := e.rulePathPrefix + rulePathLeaf
	addCall := formatAddViolationCall(ruleID, rp, code, msg, forKey, rules.Shadow)
	e.withBlock(fmt.Sprintf("if %s and %s:", wrapPyCondForAnd(cond), addCall), func() {
		e.w.Line("return")
	})
}

func (e *pyFileEmitter) emitAddViolationReturn(ruleID, rulePath, code, msg string, forKey, shadow bool) {
	e.withBlock("if "+formatAddViolationCall(ruleID, rulePath, code, msg, forKey, shadow)+":", func() {
		e.w.Line("return")
	})
}

func formatAddViolationCall(ruleID, rulePath, code, msg string, forKey, shadow bool) string {
	return fmt.Sprintf("st.add_violation(%s, %s, %s, %s, %s, %s)",
		pyStringLit(ruleID), pyStringLit(rulePath), pyStringLit(code), pyStringLit(msg), pyBoolLit(forKey), pyBoolLit(shadow))
}

func wrapPyCondForAnd(cond string) string {
	if strings.Contains(cond, " or ") {
		return "(" + cond + ")"
	}

	return cond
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

func (e *pyFileEmitter) fieldPathElemExpr(fld *valir.Field) string {
	if !fld.IsMap && fld.Cardinality != protoreflect.Repeated {
		if id, ok := e.fpVarByKey[fpAssetKey(fld.Number, fld.Name, int32(fld.Kind))]; ok {
			return id
		}
	}

	return pyFieldPathElemLiteral(fld)
}

func fpAssetKey(num int32, name string, kind int32) string {
	return fmt.Sprintf("%d:%s:%d", num, name, kind)
}

func collectScalarFPAssets(file *valir.File, fileHash string) ([]fpAsset, map[string]string) {
	var assets []fpAsset
	byKey := make(map[string]string)
	add := func(num int32, name string, kind int32) {
		key := fpAssetKey(num, name, kind)
		if _, exists := byKey[key]; exists {
			return
		}
		id := fmt.Sprintf("_ev_fp_%s_%d", fileHash, len(assets)+1)
		byKey[key] = id
		assets = append(assets, fpAsset{ID: id, Number: num, Name: name, Kind: kind})
	}
	var walk func(msg *valir.Message)
	walk = func(msg *valir.Message) {
		collectMessageScalarFPs(msg, add)
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range file.Messages {
		walk(msg)
	}

	return assets, byKey
}

func collectMessageScalarFPs(msg *valir.Message, add func(int32, string, int32)) {
	if !msg.HasValidation || msg.PGVDisabled || msg.PGVIgnored {
		return
	}
	for _, fld := range msg.Fields {
		if fld.IsMap || fld.Cardinality == protoreflect.Repeated || isSkippedField(fld.Rules) {
			continue
		}
		hasNested, _, _ := fieldMessageFlags(fld)
		if fld.Rules != nil || hasNested {
			add(fld.Number, fld.Name, int32(fld.Kind))
		}
	}
}

func pyFieldPathElemLiteral(fld *valir.Field) string {
	if fld.IsMap {
		return fmt.Sprintf(
			"_ev_rt.FieldPathElement(field_number=%d, field_name=%s, field_type=%d, key_type=%d, value_type=%d)",
			fld.Number, pyStringLit(fld.Name), int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()), int32(fld.Descriptor.MapValue().Kind()),
		)
	}

	return fmt.Sprintf(
		"_ev_rt.FieldPathElement(field_number=%d, field_name=%s, field_type=%d)",
		fld.Number, pyStringLit(fld.Name), int32(fld.Kind),
	)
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
	return strings.Join(pyQuotedList(fields), ", ")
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
		id := fmt.Sprintf("_ev_skip_%s_%d", fileHash, len(assets)+1)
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
	if hasNumericExec(rules.Float) || hasNumericExec(rules.Double) || hasNumericExec(rules.Int32) ||
		hasNumericExec(rules.Int64) || hasNumericExec(rules.UInt32) || hasNumericExec(rules.UInt64) {
		return true
	}

	return hasNonNumericExec(rules)
}

func hasNonNumericExec(rules *valir.FieldRules) bool {
	if hasScalarNonNumericExec(rules) {
		return true
	}

	return hasWKTNonNumericExec(rules)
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
		return hasEnumExec(rules.Enum)
	default:
		return false
	}
}

func hasWKTNonNumericExec(rules *valir.FieldRules) bool {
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

func hasEnumExec(er *valir.EnumRules) bool {
	return er.Const != nil || er.DefinedOnly || len(er.In) > 0 || len(er.NotIn) > 0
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
	return hasBytesLenPatternExec(br) || hasBytesMatchExec(br) || hasBytesFormatExec(br)
}

func hasBytesLenPatternExec(br *valir.BytesRules) bool {
	return br.HasConst || br.Len != nil || br.MinLen != nil || br.MaxLen != nil || br.PatternAssetID != ""
}

func hasBytesMatchExec(br *valir.BytesRules) bool {
	return br.HasPrefix || br.HasSuffix || br.HasContains || len(br.In) > 0 || len(br.NotIn) > 0
}

func hasBytesFormatExec(br *valir.BytesRules) bool {
	return br.IP || br.IPv4 || br.IPv6 || br.UUID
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
	case "google.protobuf.Timestamp",
		"google.protobuf.Duration",
		"google.protobuf.Any",
		"google.protobuf.FieldMask",
		"google.protobuf.Empty",
		"google.protobuf.Struct",
		"google.protobuf.Value",
		"google.protobuf.ListValue":
		return true
	default:
		return false
	}
}
