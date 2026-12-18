package jvm

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func (em *jvmEmitter) emitMessageBody(msg *valir.Message) {
	if em.isKotlin {
		em.tw.Line("if (st.stop()) {")
	} else {
		em.tw.Line("if (msg == null || st.stop()) {")
	}
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")

	var fmf protoreflect.FieldDescriptor
	if msg.FieldMaskField != "" && msg.Descriptor != nil {
		fmf = msg.Descriptor.Fields().ByName(protoreflect.Name(msg.FieldMaskField))
	}
	hasFMGuard := fmf != nil
	var prevFMVar, pushedFMVar string
	if hasFMGuard {
		prevFMVar, pushedFMVar = em.emitFieldMaskGuardOpen(fmf)
		em.tw.Line("try {")
		em.tw.Indent()
	}

	ctxIndex := em.emitContextMaskSetup(msg)
	em.emitOneofRequiredRules(msg, ctxIndex)
	msgOneofFields := em.emitMessageOneofRules(msg)
	em.emitMessageBodyRules(msg, ctxIndex, msgOneofFields)

	if hasFMGuard {
		em.tw.Dedent()
		em.tw.Line("} finally {")
		em.tw.Indent()
		em.tw.Linef("if (%s) {", pushedFMVar)
		em.tw.Indent()
		em.stmt(fmt.Sprintf("st.setActiveFieldMask(%s)", prevFMVar))
		em.tw.Dedent()
		em.tw.Line("}")
		em.tw.Dedent()
		em.tw.Line("}")
	}
}

func (em *jvmEmitter) emitFieldMaskGuardOpen(fmf protoreflect.FieldDescriptor) (string, string) {
	prevFM := em.nextVar("_prevFM")
	pushedFM := em.nextVar("_pushedFM")
	fmPaths := em.nextVar("_fmPaths")

	em.declVar(javaList+"<String>", prevFM, "st.activeFieldMask()")
	if em.isKotlin {
		em.tw.Linef("var %s = false", pushedFM)
	} else {
		em.tw.Linef("boolean %s = false;", pushedFM)
	}
	em.tw.Linef("if (%s.isEmpty() && %s) {", prevFM, javaHasFieldExpr("msg", fmf))
	em.tw.Indent()
	em.declVar(javaList+"<String>", fmPaths, javaFieldReadExpr("msg", fmf)+".getPathsList()")
	em.tw.Linef("if (!%s.isEmpty()) {", fmPaths)
	em.tw.Indent()
	em.stmt(fmt.Sprintf("st.setActiveFieldMask(%s)", fmPaths))
	em.stmt(pushedFM + " = true")
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")

	return prevFM, pushedFM
}

func (em *jvmEmitter) emitContextMaskSetup(msg *valir.Message) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, name := range msg.ContextNames {
		ctxIndex[name] = uint(idx)
	}
	if len(msg.ContextNames) == 0 {
		return ctxIndex
	}
	knownArr := em.hoistStringArray("CTX_", msg.ContextNames)
	defExpr := jvmNullLit
	if len(msg.DefaultContexts) > 0 {
		defExpr = em.hoistStringArray("DEF_CTX_", msg.DefaultContexts)
	}
	em.declVar("long", "_ctxMask", fmt.Sprintf("st.resolveContextMask(%s, %s)", defExpr, knownArr))

	return ctxIndex
}

func (em *jvmEmitter) emitOneofRequiredRules(msg *valir.Message, ctxIndex map[string]uint) {
	for _, oneof := range msg.Oneofs {
		if !oneof.Required || oneof.Descriptor == nil {
			continue
		}
		em.emitContextWrapper(ctxIndex, oneof.Contexts, oneof.SkipContexts, false, func() {
			code := oneof.Code
			if code == "" {
				code, _ = valir.ResolveCode(em.irFile.CodePrefix, "", nil, "oneof.required")
			}
			errMsg := oneof.ErrorMessage
			if errMsg == "" {
				errMsg = "exactly one field is required in oneof"
			}
			em.tw.Linef("if (!st.shouldSkipField(%s) && !(%s)) {", em.strLit(oneof.Name), javaHasOneofExpr("msg", oneof.Descriptor))
			em.tw.Indent()
			em.stmt(fmt.Sprintf("st.pushOneof(%s)", em.strLit(oneof.Name)))
			stopVar := em.nextVar("_stop")
			em.declVar("boolean", stopVar, fmt.Sprintf(
				`st.addViolation("required", "", %s, %s, false, false)`,
				em.strLit(code), em.strLit(errMsg),
			))
			em.stmt("st.popField()")
			em.tw.Linef("if (%s) {", stopVar)
			em.tw.Indent()
			em.emitReturn()
			em.tw.Dedent()
			em.tw.Line("}")
			em.tw.Dedent()
			em.tw.Line("}")
		})
	}
}

func (em *jvmEmitter) emitMessageOneofRules(msg *valir.Message) map[string]bool {
	msgOneofFields := make(map[string]bool)
	for _, mo := range msg.MessageOneofs {
		cntVar := em.nextVar("_moCnt")
		em.declMutableInt(cntVar)
		for _, fieldName := range mo.Fields {
			msgOneofFields[fieldName] = true
			if msg.Descriptor == nil {
				continue
			}
			fd := msg.Descriptor.Fields().ByName(protoreflect.Name(fieldName))
			if fd == nil {
				continue
			}
			em.tw.Linef("if (%s) {", javaHasFieldExpr("msg", fd))
			em.tw.Indent()
			em.stmt(cntVar + "++")
			em.tw.Dedent()
			em.tw.Line("}")
		}
		em.emitMessageOneofCheck(cntVar, " > 1", mo, "message.oneof", "only one of the fields may be set")
		if mo.Required {
			em.emitMessageOneofCheck(cntVar, " == 0", mo, "message.oneof.required", "at least one of the fields must be set")
		}
	}

	return msgOneofFields
}

func (em *jvmEmitter) emitMessageOneofCheck(cntVar, cmp string, mo *valir.MessageOneofRule, codeRuleID, defMsg string) {
	code := mo.Code
	if code == "" {
		code, _ = valir.ResolveCode(em.irFile.CodePrefix, "", nil, codeRuleID)
	}
	errMsg := mo.ErrorMessage
	if errMsg == "" {
		errMsg = defMsg
	}
	em.tw.Linef("if (%s%s) {", cntVar, cmp)
	em.tw.Indent()
	em.tw.Linef(`if (st.addViolation("message.oneof", "", %s, %s, false, false)) {`, em.strLit(code), em.strLit(errMsg))
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitMessageBodyRules(
	msg *valir.Message,
	ctxIndex map[string]uint,
	msgOneofFields map[string]bool,
) {
	for _, fld := range msg.Fields {
		if fld.Descriptor == nil {
			continue
		}
		em.emitFieldOnRecv("msg", fld, ctxIndex, msgOneofFields[fld.Name])
	}
	for _, nr := range msg.NestedRules {
		em.emitNestedFieldRule(nr, ctxIndex)
	}
	for _, cr := range msg.CEL {
		if cr.Compiled == nil {
			continue
		}
		em.emitContextWrapper(ctxIndex, cr.Contexts, cr.SkipContexts, cr.Shadow, func() {
			em.emitCELCheck("msg", msg.Descriptor, nil, cr, false)
		})
	}
}

func (em *jvmEmitter) emitContextWrapper(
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
		cond = "st.includeShadow()"
	}
	if reqMask != 0 || skipMask != 0 {
		allowsExpr := fmt.Sprintf(
			"%s.contextAllows(_ctxMask, %s, %s)",
			rtState,
			formatLongLit(uint64ToInt64Bits(reqMask), em.isKotlin),
			formatLongLit(uint64ToInt64Bits(skipMask), em.isKotlin),
		)
		if cond != "" {
			cond += " && " + allowsExpr
		} else {
			cond = allowsExpr
		}
	}
	em.tw.Linef("if (%s) {", cond)
	em.tw.Indent()
	body()
	em.tw.Dedent()
	em.tw.Line("}")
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

func (em *jvmEmitter) emitNestedFieldRule(nr *valir.NestedFieldRule, ctxIndex map[string]uint) {
	if nr.Rules == nil || len(nr.Steps) == 0 {
		return
	}
	curRecv := "msg"
	opened := 0
	for idx := range len(nr.Steps) - 1 {
		stepDesc := nr.Steps[idx]
		if stepDesc.Message() == nil {
			return
		}
		em.tw.Linef("if (%s) {", javaHasFieldExpr(curRecv, stepDesc))
		em.tw.Indent()
		opened++
		vName := em.nextVar("_nr")
		em.declVar(em.typeFQN(stepDesc.Message()), vName, javaFieldReadExpr(curRecv, stepDesc))
		em.stmt(fmt.Sprintf("st.pushField(%d, %s, %d)", stepDesc.Number(), em.strLit(string(stepDesc.Name())), int32(stepDesc.Kind())))
		curRecv = vName
	}

	leafDesc := nr.Steps[len(nr.Steps)-1]
	em.emitFieldOnRecv(curRecv, buildSyntheticField(leafDesc, nr.Rules), ctxIndex, false)

	for range opened {
		em.stmt("st.popField()")
		em.tw.Dedent()
		em.tw.Line("}")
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

func (em *jvmEmitter) emitFieldOnRecv(
	recv string,
	fld *valir.Field,
	ctxIndex map[string]uint,
	inMessageOneof bool,
) {
	rules := fld.Rules
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg := fieldMessageFlags(fld)
	if !shouldEmitField(rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg) {
		return
	}

	reqCtxs, skipCtxs, shadow := fieldContextFlags(rules)
	em.emitContextWrapper(ctxIndex, reqCtxs, skipCtxs, shadow, func() {
		em.tw.Linef("if (!st.shouldSkipField(%s)) {", em.strLit(fld.Name))
		em.tw.Indent()
		em.emitPushField(fld)
		hasSkips := em.emitFieldSkipPush(rules)
		em.emitFieldBody(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof)
		if hasSkips {
			em.stmt("st.popSkips()")
		}
		em.stmt("st.popField()")
		em.tw.Line("if (st.stop()) {")
		em.tw.Indent()
		em.emitReturn()
		em.tw.Dedent()
		em.tw.Line("}")
		em.tw.Dedent()
		em.tw.Line("}")
	})
}

func shouldEmitField(rules *valir.FieldRules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool) bool {
	if rules == nil && !hasNestedMsg && !hasRepeatedMsg && !hasMapValMsg {
		return false
	}

	return !isIgnoredRule(rules)
}

func isIgnoredRule(rules *valir.FieldRules) bool {
	return rules != nil && (rules.Ignore == valir.IgnoreAlways || rules.PGVMessageSkip)
}

func fieldContextFlags(rules *valir.FieldRules) ([]string, []string, bool) {
	if rules == nil {
		return nil, nil, false
	}

	return rules.Contexts, rules.SkipContexts, rules.Shadow
}

func (em *jvmEmitter) emitFieldSkipPush(rules *valir.FieldRules) bool {
	if rules == nil || len(rules.SkippedFields) == 0 {
		return false
	}
	skipVar := em.hoistStringArray("SKIP_", rules.SkippedFields)
	em.stmt(fmt.Sprintf("st.pushSkips(%s)", skipVar))

	return true
}

func (em *jvmEmitter) emitPushField(fld *valir.Field) {
	if fld.IsMap {
		em.stmt(fmt.Sprintf(
			"st.pushMapField(%d, %s, %d, %d, %d)",
			fld.Number,
			em.strLit(fld.Name),
			int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()),
			int32(fld.Descriptor.MapValue().Kind()),
		))

		return
	}
	em.stmt(fmt.Sprintf("st.pushField(%d, %s, %d)", fld.Number, em.strLit(fld.Name), int32(fld.Kind)))
}

func fieldMessageFlags(fld *valir.Field) (bool, bool, bool) {
	isValidatedMsg := isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)
	hasNestedMsg := !fld.IsMap && fld.Cardinality != protoreflect.Repeated && isValidatedMsg
	hasRepeatedMsg := !fld.IsMap && fld.Cardinality == protoreflect.Repeated && isValidatedMsg
	hasMapValMsg := fld.IsMap && fld.MessageName != "" && !isWKTLeaf(fld.MessageName)

	return hasNestedMsg, hasRepeatedMsg, hasMapValMsg
}

func (em *jvmEmitter) emitFieldBody(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof bool,
) {
	if rules != nil && rules.Required {
		em.emitRequiredFieldBody(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)

		return
	}

	skipCheck := buildFieldSkipCheck(recv, fld, rules, inMessageOneof)
	if skipCheck != "" {
		em.tw.Linef("if (%s) {", skipCheck)
		em.tw.Indent()
		em.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	em.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
}

func (em *jvmEmitter) emitRequiredFieldBody(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, rules.Code, rules.RuleCodes, "required")
	msg := resolveMessage(rules, "required", "value is required")

	presentExpr := javaHasFieldExpr(recv, fld.Descriptor)
	em.tw.Linef("if (!(%s)) {", presentExpr)
	em.tw.Indent()
	em.stmt(fmt.Sprintf(
		`st.addViolation("required", %s, %s, %s, false, %t)`,
		em.strLit(em.rulePathPrefix+"required"),
		em.strLit(code),
		em.strLit(msg),
		rules.Shadow,
	))
	em.tw.Dedent()
	em.tw.Line("} else {")
	em.tw.Indent()
	em.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
	em.tw.Dedent()
	em.tw.Line("}")
}

func buildFieldSkipCheck(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	inMessageOneof bool,
) string {
	ignoreZero := shouldIgnoreFieldZero(rules, inMessageOneof)
	switch {
	case fld.OneofName != "", fld.HasPresence:
		return javaHasFieldExpr(recv, fld.Descriptor) + pgvZeroSuffixExpr(recv, fld, rules, ignoreZero)
	case ignoreZero:
		if fld.IsMap || fld.Cardinality == protoreflect.Repeated {
			return javaHasFieldExpr(recv, fld.Descriptor)
		}
		if !isMsgOrGroup(fld.Kind) {
			return jvmNonZeroExpr(javaFieldReadExpr(recv, fld.Descriptor), fld.Kind)
		}
	}

	return ""
}

func shouldIgnoreFieldZero(rules *valir.FieldRules, inMessageOneof bool) bool {
	if rules != nil && rules.Ignore == valir.IgnoreIfZeroValue {
		return true
	}

	return inMessageOneof && (rules == nil || rules.Ignore == valir.IgnoreUnspecified)
}

func pgvZeroSuffixExpr(recv string, fld *valir.Field, rules *valir.FieldRules, ignoreZero bool) string {
	if !ignoreZero || rules == nil || !rules.PGVCompat || isMsgOrGroup(fld.Kind) {
		return ""
	}

	return " && " + jvmNonZeroExpr(javaFieldReadExpr(recv, fld.Descriptor), fld.Kind)
}

func (em *jvmEmitter) emitPresentFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	switch {
	case fld.IsWrapper && !fld.IsMap && fld.Cardinality != protoreflect.Repeated:
		em.emitWrapperFieldValidation(recv, fld, rules)
	case fld.IsMap:
		em.emitMapFieldValidation(recv, fld, rules, hasMapValMsg)
	case fld.Cardinality == protoreflect.Repeated:
		em.emitRepeatedFieldValidation(recv, fld, rules, hasRepeatedMsg)
	default:
		em.emitScalarPresentFieldValidation(recv, fld, rules, hasNestedMsg)
	}
}

func (em *jvmEmitter) emitScalarPresentFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg bool,
) {
	hasVal := rules != nil && hasExecutableValueRules(rules)
	hasCEL := rules != nil && hasCompiledCEL(rules)
	if !hasVal && !hasCEL && !hasNestedMsg {
		return
	}
	valVar := em.nextVar("_v")
	em.declVar(em.fieldLocalType(fld.Descriptor), valVar, javaFieldReadExpr(recv, fld.Descriptor))
	if hasVal {
		em.emitValueRules(valVar, fld.Descriptor, rules, false)
	}
	if hasCEL {
		em.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
	if hasNestedMsg {
		em.emitSubMessageCall(valVar, fld.Descriptor.Message())
	}
}

func (em *jvmEmitter) emitWrapperFieldValidation(recv string, fld *valir.Field, rules *valir.FieldRules) {
	if rules == nil || (!hasExecutableValueRules(rules) && !hasCompiledCEL(rules)) {
		return
	}
	valVar := em.nextVar("_v")
	em.declVar(em.typeFQN(fld.Descriptor.Message()), valVar, javaFieldReadExpr(recv, fld.Descriptor))
	unwrapped := em.nextVar("_w")
	em.declVar(jvmScalarTypeName(fld.WrapperKind, em.isKotlin), unwrapped, valVar+".getValue()")
	if rules.Ignore == valir.IgnoreIfZeroValue {
		em.tw.Linef("if (%s) {", jvmNonZeroExpr(unwrapped, fld.WrapperKind))
		em.tw.Indent()
		em.emitValueRules(unwrapped, fld.Descriptor, rules, false)
		em.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	em.emitValueRules(unwrapped, fld.Descriptor, rules, false)
	em.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
}

func (em *jvmEmitter) emitSubMessageCall(valVar string, subMD protoreflect.MessageDescriptor) {
	callExpr := em.subMessageValidatorCall(subMD, valVar)
	if callExpr == "" {
		return
	}
	if em.isKotlin {
		em.tw.Line("if (!st.stop()) {")
	} else {
		em.tw.Linef("if (%s != null && !st.stop()) {", valVar)
	}
	em.tw.Indent()
	em.stmt(callExpr)
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitFieldCELRules(valVar string, fd protoreflect.FieldDescriptor, rules *valir.FieldRules, forKey bool) {
	for _, cr := range rules.CEL {
		if cr.Compiled == nil {
			continue
		}
		em.emitCELCheck(valVar, nil, fd, cr, forKey)
	}
	for _, pr := range rules.Predefined {
		for _, cr := range pr.Rules {
			if cr.Compiled == nil {
				continue
			}
			em.emitCELCheck(valVar, nil, fd, cr, forKey)
		}
	}
}

func (em *jvmEmitter) emitValueRules(valVar string, fd protoreflect.FieldDescriptor, rules *valir.FieldRules, forKey bool) {
	if rules == nil {
		return
	}
	if em.emitNumericValueRules(valVar, rules, forKey) {
		return
	}
	em.emitNonNumericValueRules(valVar, fd, rules, forKey)
}

func (em *jvmEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
	switch {
	case rules.Float != nil:
		emitNumericRules(em, valVar, rules.Float, rules, forKey, numKindFloat32)
	case rules.Double != nil:
		emitNumericRules(em, valVar, rules.Double, rules, forKey, numKindFloat64)
	case rules.Int32 != nil:
		emitNumericRules(em, valVar, rules.Int32, rules, forKey, numKindInt32)
	case rules.Int64 != nil:
		emitNumericRules(em, valVar, rules.Int64, rules, forKey, numKindInt64)
	case rules.UInt32 != nil:
		emitNumericRules(em, valVar, rules.UInt32, rules, forKey, numKindUint32)
	case rules.UInt64 != nil:
		emitNumericRules(em, valVar, rules.UInt64, rules, forKey, numKindUint64)
	default:
		return false
	}

	return true
}

type numFlavor uint8

const (
	numKindFloat32 numFlavor = iota
	numKindFloat64
	numKindInt32
	numKindInt64
	numKindUint32
	numKindUint64
)

func (em *jvmEmitter) emitNonNumericValueRules(valVar string, fd protoreflect.FieldDescriptor, rules *valir.FieldRules, forKey bool) {
	switch {
	case rules.Bool != nil && rules.Bool.Const != nil:
		em.emitViolationIf(
			fmt.Sprintf("%s != %t", valVar, *rules.Bool.Const),
			"bool.const",
			fmt.Sprintf("value must equal %t", *rules.Bool.Const),
			rules, forKey,
		)
	case rules.String != nil:
		em.emitStringRules(valVar, rules.String, rules, forKey)
	case rules.Bytes != nil:
		em.emitBytesRules(valVar, rules.Bytes, rules, forKey)
	case rules.Enum != nil:
		em.emitEnumRules(valVar, fd, rules.Enum, rules, forKey)
	case rules.Any != nil:
		em.emitAnyRules(valVar, rules.Any, rules, forKey)
	case rules.Duration != nil:
		em.emitDurationRules(valVar, rules.Duration, rules, forKey)
	case rules.Timestamp != nil:
		em.emitTimestampRules(valVar, rules.Timestamp, rules, forKey)
	case rules.FieldMask != nil:
		em.emitFieldMaskRules(valVar, rules.FieldMask, rules, forKey)
	}
}

func emitNumericRules[T valir.NumericType](
	em *jvmEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	emitNumericFiniteAndConst(em, valVar, num, parent, forKey, flavor)
	hasLow := num.Gt != nil || num.Gte != nil
	hasHigh := num.Lt != nil || num.Lte != nil
	if hasLow && hasHigh {
		emitNumericRange(em, valVar, num, parent, forKey, flavor)
	} else {
		emitNumericSingleBounds(em, valVar, num, parent, forKey, flavor)
	}
	emitNumericMembership(em, valVar, num, parent, forKey, flavor)
}

func emitNumericFiniteAndConst[T valir.NumericType](
	em *jvmEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	if (flavor == numKindFloat32 || flavor == numKindFloat64) && num.Finite != nil && *num.Finite {
		em.emitViolationIf(
			fmt.Sprintf("!%s.isFinite(%s)", rtFormats, valVar),
			prefix+".finite", "value must be finite", parent, forKey,
		)
	}
	if num.Const != nil {
		lit := formatNumericLit(*num.Const, flavor, em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			prefix+".const",
			fmt.Sprintf("value must equal %v", *num.Const),
			parent, forKey,
		)
	}
}

func emitNumericMembership[T valir.NumericType](
	em *jvmEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	if len(num.In) > 0 {
		lits := formatNumericLits(num.In, flavor, em.isKotlin)
		em.emitNumericSetCheck(valVar, lits, false, prefix+".in", "value must be in list", parent, forKey)
	}
	if len(num.NotIn) > 0 {
		lits := formatNumericLits(num.NotIn, flavor, em.isKotlin)
		em.emitNumericSetCheck(valVar, lits, true, prefix+".not_in", "value must not be in list", parent, forKey)
	}
}

func (em *jvmEmitter) numCmpExpr(left, op, right string, flavor numFlavor) string {
	switch flavor {
	case numKindUint32:
		return fmt.Sprintf("%s %s 0", em.compareUnsignedIntExpr(left, right), op)
	case numKindUint64:
		return fmt.Sprintf("%s %s 0", em.compareUnsignedLongExpr(left, right), op)
	default:
		return fmt.Sprintf("%s %s %s", left, op, right)
	}
}

func emitNumericRange[T valir.NumericType](
	em *jvmEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit := formatNumericLit(lowVal, flavor, em.isKotlin)
	highLit := formatNumericLit(highVal, flavor, em.isKotlin)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	lowCheck := em.numCmpExpr(valVar, lowOp, lowLit, flavor)
	highCheck := em.numCmpExpr(valVar, highOp, highLit, flavor)
	ruleSuffix := rangeRuleSuffix(lowInc, highInc)
	rulePathLeaf := prefix + ".gt"
	if lowInc {
		rulePathLeaf = prefix + ".gte"
	}
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		cond := fmt.Sprintf("!(%s && %s)", lowCheck, highCheck)
		msg := fmt.Sprintf("value must be within range (%v, %v)", lowVal, highVal)
		em.emitRuleViolationIf(cond, prefix+"."+ruleSuffix, rulePathLeaf, msg, parent, forKey)

		return
	}
	cond := fmt.Sprintf("!(%s || %s)", lowCheck, highCheck)
	msg := fmt.Sprintf("value must be outside range (%v, %v)", highVal, lowVal)
	em.emitRuleViolationIf(cond, prefix+"."+ruleSuffix+"_exclusive", rulePathLeaf, msg, parent, forKey)
}

func emitNumericSingleBounds[T valir.NumericType](
	em *jvmEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		lit := formatNumericLit(*num.Lt, flavor, em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("!(%s)", em.numCmpExpr(valVar, "<", lit, flavor)),
			prefix+".lt", fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey,
		)
	}
	if num.Lte != nil {
		lit := formatNumericLit(*num.Lte, flavor, em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("!(%s)", em.numCmpExpr(valVar, "<=", lit, flavor)),
			prefix+".lte", fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey,
		)
	}
	if num.Gt != nil {
		lit := formatNumericLit(*num.Gt, flavor, em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("!(%s)", em.numCmpExpr(valVar, ">", lit, flavor)),
			prefix+".gt", fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey,
		)
	}
	if num.Gte != nil {
		lit := formatNumericLit(*num.Gte, flavor, em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("!(%s)", em.numCmpExpr(valVar, ">=", lit, flavor)),
			prefix+".gte", fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey,
		)
	}
}

func (em *jvmEmitter) emitNumericSetCheck(
	valVar string,
	lits []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	parts := make([]string, len(lits))
	for idx, lit := range lits {
		parts[idx] = fmt.Sprintf("%s == %s", valVar, lit)
	}
	matchExpr := strings.Join(parts, " || ")
	cond := matchExpr
	if !negate {
		cond = "!(" + matchExpr + ")"
	}
	em.emitViolationIf(cond, ruleID, defMsg, parent, forKey)
}

func (em *jvmEmitter) emitStringRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	em.emitStringLengthRules(valVar, str, parent, forKey)
	em.emitStringPatternAndMatchRules(valVar, str, parent, forKey)
	em.emitStringWellKnownRules(valVar, str, parent, forKey)
}

func (em *jvmEmitter) emitStringLengthRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	if str.Const != nil {
		em.emitViolationIf(
			fmt.Sprintf("!%s.equals(%s)", valVar, em.strLit(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len != nil || str.MinLen != nil || str.MaxLen != nil {
		lenVar := em.nextVar("_rlen")
		em.declVar("long", lenVar, fmt.Sprintf("%s.utf8Len(%s)", rtFormats, valVar))
		em.emitUnsignedLenBounds(lenVar, str.Len, str.MinLen, str.MaxLen, "string", "characters", parent, forKey)
	}
	if str.LenBytes != nil || str.MinBytes != nil || str.MaxBytes != nil {
		blenVar := em.nextVar("_blen")
		em.declVar("long", blenVar, fmt.Sprintf("%s.utf8ByteLen(%s)", rtFormats, valVar))
		em.emitUnsignedByteLenBounds(blenVar, str.LenBytes, str.MinBytes, str.MaxBytes, parent, forKey)
	}
}

func (em *jvmEmitter) emitUnsignedLenBounds(
	lenVar string,
	exact, minVal, maxVal *uint64,
	prefix, unit string,
	parent *valir.FieldRules,
	forKey bool,
) {
	if exact != nil {
		lit := formatLongLit(uint64ToInt64Bits(*exact), em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", lenVar, lit),
			prefix+".len", fmt.Sprintf("value length must be %d %s", *exact, unit), parent, forKey,
		)
	}
	if minVal != nil {
		lit := formatLongLit(uint64ToInt64Bits(*minVal), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(lenVar, lit)+" < 0",
			prefix+".min_len", fmt.Sprintf("value length must be at least %d %s", *minVal, unit), parent, forKey,
		)
	}
	if maxVal != nil {
		lit := formatLongLit(uint64ToInt64Bits(*maxVal), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(lenVar, lit)+" > 0",
			prefix+".max_len", fmt.Sprintf("value length must be at most %d %s", *maxVal, unit), parent, forKey,
		)
	}
}

func (em *jvmEmitter) emitUnsignedByteLenBounds(
	lenVar string,
	exact, minVal, maxVal *uint64,
	parent *valir.FieldRules,
	forKey bool,
) {
	if exact != nil {
		lit := formatLongLit(uint64ToInt64Bits(*exact), em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", lenVar, lit),
			"string.len_bytes", fmt.Sprintf("value length must be %d bytes", *exact), parent, forKey,
		)
	}
	if minVal != nil {
		lit := formatLongLit(uint64ToInt64Bits(*minVal), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(lenVar, lit)+" < 0",
			"string.min_bytes", fmt.Sprintf("value length must be at least %d bytes", *minVal), parent, forKey,
		)
	}
	if maxVal != nil {
		lit := formatLongLit(uint64ToInt64Bits(*maxVal), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(lenVar, lit)+" > 0",
			"string.max_bytes", fmt.Sprintf("value length must be at most %d bytes", *maxVal), parent, forKey,
		)
	}
}

func (em *jvmEmitter) emitStringPatternAndMatchRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	if str.PatternAssetID != "" {
		reField := em.useRegex(str.PatternAssetID)
		em.emitViolationIf(
			fmt.Sprintf("!%s.matcher(%s).find()", reField, valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		em.emitViolationIf(
			fmt.Sprintf("!%s.startsWith(%s)", valVar, em.strLit(*str.Prefix)),
			"string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey,
		)
	}
	if str.Suffix != nil {
		em.emitViolationIf(
			fmt.Sprintf("!%s.endsWith(%s)", valVar, em.strLit(*str.Suffix)),
			"string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey,
		)
	}
	if str.Contains != nil {
		em.emitViolationIf(
			fmt.Sprintf("!%s.contains(%s)", valVar, em.strLit(*str.Contains)),
			"string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey,
		)
	}
	if str.NotContains != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s.contains(%s)", valVar, em.strLit(*str.NotContains)),
			"string.not_contains", fmt.Sprintf("value contains forbidden substring %q", *str.NotContains), parent, forKey,
		)
	}
	if len(str.In) > 0 {
		em.emitStringSetCheck(valVar, str.In, false, "string.in", "value must be in list", parent, forKey)
	}
	if len(str.NotIn) > 0 {
		em.emitStringSetCheck(valVar, str.NotIn, true, "string.not_in", "value must not be in list", parent, forKey)
	}
}

func (em *jvmEmitter) emitStringSetCheck(
	valVar string,
	vals []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	arrName := em.hoistStringArray("STR_SET_", vals)
	cond := fmt.Sprintf("!%s.containsString(%s, %s)", rtFormats, valVar, arrName)
	if negate {
		cond = fmt.Sprintf("%s.containsString(%s, %s)", rtFormats, valVar, arrName)
	}
	em.emitViolationIf(cond, ruleID, defMsg, parent, forKey)
}

func (em *jvmEmitter) emitStringWellKnownRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	type formatSpec struct {
		enabled bool
		rtFunc  string
		extra   string
		ruleID  string
		msg     string
		noEmpty bool
	}
	specs := []formatSpec{
		{str.Email, "isEmail", "", "string.email", "value must be a valid email address", false},
		{str.Hostname, "isHostname", "", "string.hostname", "value must be a valid hostname", false},
		{str.IP, "isIp", "", "string.ip", "value must be a valid IP address", false},
		{str.IPv4, "isIpv4", "", "string.ipv4", "value must be a valid IPv4 address", false},
		{str.IPv6, "isIpv6", "", "string.ipv6", "value must be a valid IPv6 address", false},
		{str.URI, "isUri", "", "string.uri", "value must be a valid URI", false},
		{str.URIRef, "isUriRef", "", "string.uri_ref", "value must be a valid URI reference", true},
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
	for _, spec := range specs {
		if !spec.enabled {
			continue
		}
		expr := fmt.Sprintf("%s.%s(%s%s)", rtFormats, spec.rtFunc, valVar, spec.extra)
		if spec.noEmpty {
			em.emitViolationIf("!"+expr, spec.ruleID, spec.msg, parent, forKey)
		} else {
			em.emitStringFormatCheck(valVar, expr, spec.ruleID, spec.ruleID, spec.msg, parent, forKey)
		}
	}
	em.emitStringWellKnownRegex(valVar, str, parent, forKey)
}

func (em *jvmEmitter) emitStringWellKnownRegex(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	strict := true
	if str.Strict != nil {
		strict = *str.Strict
	}
	switch str.WellKnownRegex {
	case valir.KnownRegexUnspecified:
	case valir.KnownRegexHTTPHeaderName:
		expr := fmt.Sprintf("%s.isHttpHeaderName(%s, %t)", rtFormats, valVar, strict)
		em.emitStringFormatCheck(
			valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey,
		)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("!%s.isHttpHeaderValue(%s, %t)", rtFormats, valVar, strict)
		em.emitRuleViolationIf(
			cond, "string.well_known_regex.header_value",
			"string.well_known_regex", "value must be a valid HTTP header value", parent, forKey,
		)
	}
}

func (em *jvmEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := em.rulePathPrefix + rulePathLeaf

	em.tw.Linef("if (%s.isEmpty()) {", valVar)
	em.tw.Indent()
	em.tw.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) {",
		em.strLit(ruleID+"_empty"), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, rules.Shadow)
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Linef("} else if (!%s) {", validExpr)
	em.tw.Indent()
	em.tw.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) {",
		em.strLit(ruleID), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, rules.Shadow)
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitBytesRules(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	em.emitBytesLengthAndPattern(valVar, br, parent, forKey)
	em.emitBytesSubstringAndSet(valVar, br, parent, forKey)
	em.emitBytesWellKnown(valVar, br, parent, forKey)
}

func (em *jvmEmitter) emitBytesLengthAndPattern(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	if br.HasConst {
		cond := fmt.Sprintf("!%s.equals(%s)", valVar, em.bytesExpr(br.Const))
		em.emitViolationIf(cond, "bytes.const", "value does not equal required bytes", parent, forKey)
	}
	if br.Len != nil || br.MinLen != nil || br.MaxLen != nil {
		lenVar := em.nextVar("_blen")
		em.declVar("long", lenVar, em.toLongExpr(valVar+".size()"))
		em.emitUnsignedLenBounds(lenVar, br.Len, br.MinLen, br.MaxLen, "bytes", "bytes", parent, forKey)
	}
	if br.PatternAssetID != "" {
		em.tw.Linef("if (!%s.isValidUtf8(%s)) {", rtFormats, valVar)
		em.tw.Indent()
		em.stmt(`st.setRuntimeError("value must be valid UTF-8 to apply regexp")`)
		em.emitReturn()
		em.tw.Dedent()
		em.tw.Line("}")
		reField := em.useRegex(br.PatternAssetID)
		cond := fmt.Sprintf("!%s.matcher(%s.toStringUtf8()).find()", reField, valVar)
		em.emitViolationIf(cond, "bytes.pattern", "value does not match regex pattern", parent, forKey)
	}
}

func (em *jvmEmitter) emitBytesSubstringAndSet(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	if br.HasPrefix {
		cond := fmt.Sprintf("!%s.bytesStartsWith(%s, %s)", rtFormats, valVar, em.bytesExpr(br.Prefix))
		em.emitViolationIf(cond, "bytes.prefix", "value does not have required prefix", parent, forKey)
	}
	if br.HasSuffix {
		cond := fmt.Sprintf("!%s.bytesEndsWith(%s, %s)", rtFormats, valVar, em.bytesExpr(br.Suffix))
		em.emitViolationIf(cond, "bytes.suffix", "value does not have required suffix", parent, forKey)
	}
	if br.HasContains {
		cond := fmt.Sprintf("!%s.bytesContains(%s, %s)", rtFormats, valVar, em.bytesExpr(br.Contains))
		em.emitViolationIf(cond, "bytes.contains", "value does not contain required bytes", parent, forKey)
	}
	if len(br.In) > 0 {
		arr := em.hoistBytesArray("BYTES_SET_", br.In)
		cond := fmt.Sprintf("!%s.containsBytes(%s, %s)", rtFormats, valVar, arr)
		em.emitViolationIf(cond, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	if len(br.NotIn) > 0 {
		arr := em.hoistBytesArray("BYTES_SET_", br.NotIn)
		cond := fmt.Sprintf("%s.containsBytes(%s, %s)", rtFormats, valVar, arr)
		em.emitViolationIf(cond, "bytes.not_in", "value must not be in forbidden list", parent, forKey)
	}
}

func (em *jvmEmitter) emitBytesWellKnown(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	if br.IP {
		em.emitViolationIf(
			fmt.Sprintf("!%s.isIpBytes(%s)", rtFormats, valVar),
			"bytes.ip", "value must be a valid IP address", parent, forKey,
		)
	}
	if br.IPv4 {
		em.emitViolationIf(
			fmt.Sprintf("!%s.isIpv4Bytes(%s)", rtFormats, valVar),
			"bytes.ipv4", "value must be a valid IPv4 address", parent, forKey,
		)
	}
	if br.IPv6 {
		em.emitViolationIf(
			fmt.Sprintf("!%s.isIpv6Bytes(%s)", rtFormats, valVar),
			"bytes.ipv6", "value must be a valid IPv6 address", parent, forKey,
		)
	}
	if br.UUID {
		em.emitBytesUUIDCheck(valVar, parent, forKey)
	}
}

func (em *jvmEmitter) emitBytesUUIDCheck(valVar string, parent *valir.FieldRules, forKey bool) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
	msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
	rp := em.rulePathPrefix + "bytes.uuid"
	em.tw.Linef("if (%s.isEmpty()) {", valVar)
	em.tw.Indent()
	em.tw.Linef(`if (st.addViolation("bytes.uuid_empty", %s, %s, %s, %t, %t)) {`,
		em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, parent.Shadow)
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Linef("} else if (!%s.isUuidBytes(%s)) {", rtFormats, valVar)
	em.tw.Indent()
	em.tw.Linef(`if (st.addViolation("bytes.uuid", %s, %s, %s, %t, %t)) {`,
		em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, parent.Shadow)
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitEnumRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	er *valir.EnumRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if er.Const != nil {
		lit := formatIntLit(*er.Const, em.isKotlin)
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			"enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey,
		)
	}
	if er.DefinedOnly && fd != nil && fd.Enum() != nil {
		cond := fmt.Sprintf("%s.forNumber(%s) == null", em.enumFQN(fd.Enum()), valVar)
		em.emitViolationIf(cond, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		lits := formatNumericLits(er.In, numKindInt32, em.isKotlin)
		em.emitNumericSetCheck(valVar, lits, false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		lits := formatNumericLits(er.NotIn, numKindInt32, em.isKotlin)
		em.emitNumericSetCheck(valVar, lits, true, "enum.not_in", "value must not be in list", parent, forKey)
	}
}

func (em *jvmEmitter) emitAnyRules(valVar string, ar *valir.AnyRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s != null) {", valVar)
	em.tw.Indent()
	tuVar := em.nextVar("_tu")
	em.declVar("String", tuVar, valVar+".getTypeUrl()")
	if len(ar.In) > 0 {
		em.emitStringSetCheck(tuVar, ar.In, false, "any.in", "type URL must be in allowed list", parent, forKey)
	}
	if len(ar.NotIn) > 0 {
		em.emitStringSetCheck(tuVar, ar.NotIn, true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitDurationRules(valVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s != null) {", valVar)
	em.tw.Indent()
	dVar := em.nextVar("_dur")
	em.declVar(javaDuration, dVar, fmt.Sprintf("%s.toDuration(%s)", rtFormats, valVar))
	if dr.Const != nil {
		cond := fmt.Sprintf("!%s.equals(%s)", dVar, em.durationLit(*dr.Const))
		em.emitViolationIf(cond, "duration.const", "duration must equal required value", parent, forKey)
	}
	hasLow := dr.Gt != nil || dr.Gte != nil
	hasHigh := dr.Lt != nil || dr.Lte != nil
	if hasLow && hasHigh {
		em.emitDurationRange(dVar, dr, parent, forKey)
	} else {
		em.emitDurationSingleBounds(dVar, dr, parent, forKey)
	}
	if len(dr.In) > 0 {
		arr := em.hoistDurationArray("DUR_SET_", durationsToNanos(dr.In))
		em.emitViolationIf(fmt.Sprintf("!%s.containsDuration(%s, %s)", rtFormats, dVar, arr),
			"duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		arr := em.hoistDurationArray("DUR_SET_", durationsToNanos(dr.NotIn))
		em.emitViolationIf(fmt.Sprintf("%s.containsDuration(%s, %s)", rtFormats, dVar, arr),
			"duration.not_in", "duration must not be in list", parent, forKey)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitDurationRange(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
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
	lowExpr := fmt.Sprintf("%s.compareTo(%s) %s 0", dVar, em.durationLit(lowVal), lowOp)
	highExpr := fmt.Sprintf("%s.compareTo(%s) %s 0", dVar, em.durationLit(highVal), highOp)
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		em.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr), "duration."+suf, rpLeaf, "duration out of range", parent, forKey)

		return
	}
	em.emitRuleViolationIf(
		fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey,
	)
}

func (em *jvmEmitter) emitDurationSingleBounds(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	if dr.Lt != nil {
		cond := fmt.Sprintf("!(%s.compareTo(%s) < 0)", dVar, em.durationLit(*dr.Lt))
		em.emitViolationIf(cond, "duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		cond := fmt.Sprintf("!(%s.compareTo(%s) <= 0)", dVar, em.durationLit(*dr.Lte))
		em.emitViolationIf(cond, "duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		cond := fmt.Sprintf("!(%s.compareTo(%s) > 0)", dVar, em.durationLit(*dr.Gt))
		em.emitViolationIf(cond, "duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		cond := fmt.Sprintf("!(%s.compareTo(%s) >= 0)", dVar, em.durationLit(*dr.Gte))
		em.emitViolationIf(cond, "duration.gte", "duration must be greater than or equal to bound", parent, forKey)
	}
}

func (em *jvmEmitter) emitTimestampRules(valVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s != null) {", valVar)
	em.tw.Indent()
	tVar := em.nextVar("_ts")
	em.declVar(javaInstant, tVar, fmt.Sprintf("%s.toInstant(%s)", rtFormats, valVar))
	if tr.Const != nil {
		em.emitViolationIf(fmt.Sprintf("!%s.equals(%s)", tVar, em.instantLit(*tr.Const)),
			"timestamp.const", "timestamp must equal required value", parent, forKey)
	}
	if tr.LtNow {
		em.emitViolationIf(fmt.Sprintf("!%s.isBefore(st.now())", tVar),
			"timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		em.emitViolationIf(fmt.Sprintf("!%s.isAfter(st.now())", tVar),
			"timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		cond := fmt.Sprintf("!%s.timestampWithin(%s, st.now(), %s)", rtFormats, tVar, em.durationLit(*tr.Within))
		em.emitViolationIf(cond, "timestamp.within", "timestamp must be within duration of now", parent, forKey)
	}
	hasLow := tr.Gt != nil || tr.Gte != nil
	hasHigh := tr.Lt != nil || tr.Lte != nil
	if hasLow && hasHigh {
		em.emitTimestampRange(tVar, tr, parent, forKey)
	} else {
		em.emitTimestampSingleBounds(tVar, tr, parent, forKey)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitTimestampRange(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	lowVal, lowInc := timeBound(tr.Gt, tr.Gte)
	highVal, highInc := timeBound(tr.Lt, tr.Lte)
	lowCheck := fmt.Sprintf("%s.isAfter(%s)", tVar, em.instantLit(lowVal))
	if lowInc {
		lowCheck = fmt.Sprintf("!%s.isBefore(%s)", tVar, em.instantLit(lowVal))
	}
	highCheck := fmt.Sprintf("%s.isBefore(%s)", tVar, em.instantLit(highVal))
	if highInc {
		highCheck = fmt.Sprintf("!%s.isAfter(%s)", tVar, em.instantLit(highVal))
	}
	suf := rangeRuleSuffix(lowInc, highInc)
	rpLeaf := "timestamp.gt"
	if lowInc {
		rpLeaf = "timestamp.gte"
	}
	if lowVal.Before(highVal) || (lowVal.Equal(highVal) && lowInc && highInc) {
		em.emitRuleViolationIf(
			fmt.Sprintf("!(%s && %s)", lowCheck, highCheck),
			"timestamp."+suf, rpLeaf, "timestamp out of range", parent, forKey,
		)

		return
	}
	em.emitRuleViolationIf(
		fmt.Sprintf("!(%s || %s)", lowCheck, highCheck),
		"timestamp."+suf+"_exclusive", rpLeaf, "timestamp must be outside range", parent, forKey,
	)
}

func (em *jvmEmitter) emitTimestampSingleBounds(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	if tr.Lt != nil {
		em.emitViolationIf(fmt.Sprintf("!%s.isBefore(%s)", tVar, em.instantLit(*tr.Lt)),
			"timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		em.emitViolationIf(fmt.Sprintf("%s.isAfter(%s)", tVar, em.instantLit(*tr.Lte)),
			"timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		em.emitViolationIf(fmt.Sprintf("!%s.isAfter(%s)", tVar, em.instantLit(*tr.Gt)),
			"timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		em.emitViolationIf(fmt.Sprintf("%s.isBefore(%s)", tVar, em.instantLit(*tr.Gte)),
			"timestamp.gte", "timestamp must be at or after bound", parent, forKey)
	}
}

func (em *jvmEmitter) emitFieldMaskRules(valVar string, fmr *valir.FieldMaskRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s != null) {", valVar)
	em.tw.Indent()
	pVar := em.nextVar("_fmp")
	em.declVar(javaList+"<String>", pVar, valVar+".getPathsList()")
	if fmr.HasConst {
		arr := em.hoistStringArray("FM_CONST_", fmr.Const)
		cond := fmt.Sprintf("!%s.fieldMaskEqual(%s, %s)", rtFormats, pVar, arr)
		em.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		arr := em.hoistStringArray("FM_IN_", fmr.In)
		em.emitStringListLoop(pVar, func(elemVar string) {
			cond := fmt.Sprintf("!%s.fieldMaskMatchesAny(%s, %s)", rtFormats, elemVar, arr)
			em.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
		})
	}
	if len(fmr.NotIn) > 0 {
		arr := em.hoistStringArray("FM_NOT_IN_", fmr.NotIn)
		em.emitStringListLoop(pVar, func(elemVar string) {
			cond := fmt.Sprintf("%s.fieldMaskMatchesAny(%s, %s)", rtFormats, elemVar, arr)
			em.emitViolationIf(cond, "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
		})
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitStringListLoop(listVar string, body func(elemVar string)) {
	elemVar := em.nextVar("_p")
	if em.isKotlin {
		em.tw.Linef("for (%s in %s) {", elemVar, listVar)
	} else {
		em.tw.Linef("for (final String %s : %s) {", elemVar, listVar)
	}
	em.tw.Indent()
	body(elemVar)
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitRepeatedFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasRepeatedMsg bool,
) {
	effRepMsg := hasRepeatedMsg && !isRepeatedItemsIgnored(rules)
	if !hasRepeatedWork(fld, rules, effRepMsg) {
		return
	}
	valVar := em.nextVar("_v")
	em.declVar(em.fieldLocalType(fld.Descriptor), valVar, javaFieldReadExpr(recv, fld.Descriptor))
	em.emitRepeatedValidation(valVar, fld, rules, effRepMsg)
	if rules != nil {
		em.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
}

func isRepeatedItemsIgnored(rules *valir.FieldRules) bool {
	return rules != nil && rules.Repeated != nil && isIgnoredRule(rules.Repeated.Items)
}

func hasRepeatedWork(fld *valir.Field, rules *valir.FieldRules, effRepMsg bool) bool {
	if effRepMsg {
		return true
	}

	return rules != nil && (hasExecutableRepeatedRules(rules, isMsgOrGroup(fld.Kind)) || hasCompiledCEL(rules))
}

func (em *jvmEmitter) emitRepeatedValidation(
	valVar string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasRepeatedMsg bool,
) {
	var rr *valir.RepeatedRules
	if rules != nil {
		rr = rules.Repeated
	}
	em.emitRepeatedBoundsAndUnique(valVar, fld, rr, rules)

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

	idxVar := em.nextVar("_i")
	itemVar := em.nextVar("_item")
	if em.isKotlin {
		em.tw.Linef("for (%s in 0 until %s.size) {", idxVar, valVar)
	} else {
		em.tw.Linef("for (int %s = 0; %s < %s.size(); %s++) {", idxVar, idxVar, valVar, idxVar)
	}
	em.tw.Indent()
	em.emitRepeatedElemRead(itemVar, valVar, idxVar, fld)
	em.stmt(fmt.Sprintf("st.setTopIndex(%s)", em.toLongExpr(idxVar)))
	em.emitRepeatedItemRules(itemVar, fld, itemsRules)
	if hasRepeatedMsg {
		em.emitSubMessageCall(itemVar, fld.Descriptor.Message())
	}
	em.tw.Line("if (st.stop()) {")
	em.tw.Indent()
	em.emitBreak()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
	em.stmt("st.clearTopSubscript()")
}

func (em *jvmEmitter) emitRepeatedElemRead(itemVar, listVar, idxVar string, fld *valir.Field) {
	if fld.Kind == protoreflect.EnumKind && isEnumClosed(fld.Descriptor) {
		em.declVar("int", itemVar, fmt.Sprintf("%s.get(%s).getNumber()", listVar, idxVar))

		return
	}
	em.declVar(em.elemLocalType(fld.Descriptor), itemVar, fmt.Sprintf("%s.get(%s)", listVar, idxVar))
}

func (em *jvmEmitter) emitRepeatedBoundsAndUnique(
	valVar string,
	fld *valir.Field,
	rr *valir.RepeatedRules,
	parent *valir.FieldRules,
) {
	if rr == nil {
		return
	}
	if rr.MinItems != nil {
		lit := formatLongLit(uint64ToInt64Bits(*rr.MinItems), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(em.toLongExpr(em.collectionSizeExpr(valVar)), lit)+" < 0",
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		lit := formatLongLit(uint64ToInt64Bits(*rr.MaxItems), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(em.toLongExpr(em.collectionSizeExpr(valVar)), lit)+" > 0",
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if !rr.Unique || isMsgOrGroup(fld.Kind) {
		return
	}
	fn := "uniqueList"
	switch fld.Kind {
	case protoreflect.FloatKind:
		fn = "uniqueFloats"
	case protoreflect.DoubleKind:
		fn = "uniqueDoubles"
	default:
	}
	em.emitViolationIf(
		fmt.Sprintf("!%s.%s(%s)", rtFormats, fn, valVar),
		"repeated.unique", "repeated value must contain unique items", parent, false,
	)
}

func (em *jvmEmitter) emitRepeatedItemRules(itemVar string, fld *valir.Field, itemsRules *valir.FieldRules) {
	if itemsRules == nil {
		return
	}
	em.withRulePrefix("repeated.items.", func() {
		if itemsRules.Required && isMsgOrGroup(fld.Kind) {
			code, _ := valir.ResolveCode(em.irFile.CodePrefix, itemsRules.Code, itemsRules.RuleCodes, "required")
			msg := resolveMessage(itemsRules, "required", "value is required")
			em.tw.Linef("if (%s == null) {", itemVar)
			em.tw.Indent()
			em.stmt(fmt.Sprintf(
				`st.addViolation("required", %s, %s, %s, false, %t)`,
				em.strLit(em.rulePathPrefix+"required"), em.strLit(code), em.strLit(msg), itemsRules.Shadow,
			))
			em.tw.Line("if (st.stop()) {")
			em.tw.Indent()
			em.emitBreak()
			em.tw.Dedent()
			em.tw.Line("}")
			em.emitContinue()
			em.tw.Dedent()
			em.tw.Line("}")
		}
		if fld.IsWrapper {
			em.tw.Linef("if (%s != null) {", itemVar)
			em.tw.Indent()
			wVar := em.nextVar("_iw")
			em.declVar(jvmScalarTypeName(fld.WrapperKind, em.isKotlin), wVar, itemVar+".getValue()")
			em.emitValueRules(wVar, fld.Descriptor, itemsRules, false)
			em.emitFieldCELRules(wVar, fld.Descriptor, itemsRules, false)
			em.tw.Dedent()
			em.tw.Line("}")

			return
		}
		if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(fld.Kind) {
			em.tw.Linef("if (%s) {", jvmNonZeroExpr(itemVar, fld.Kind))
			em.tw.Indent()
			em.emitValueRules(itemVar, fld.Descriptor, itemsRules, false)
			em.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
			em.tw.Dedent()
			em.tw.Line("}")

			return
		}
		em.emitValueRules(itemVar, fld.Descriptor, itemsRules, false)
		em.emitFieldCELRules(itemVar, fld.Descriptor, itemsRules, false)
	})
}

func (em *jvmEmitter) emitMapFieldValidation(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	effMapValMsg := hasMapValMsg && !isMapValuesIgnored(rules)
	if !hasMapWork(fld, rules, effMapValMsg) {
		return
	}
	valVar := em.nextVar("_v")
	em.declVar(em.fieldLocalType(fld.Descriptor), valVar, javaFieldReadExpr(recv, fld.Descriptor))
	em.emitMapValidation(valVar, fld, rules, effMapValMsg)
	if rules != nil {
		em.emitFieldCELRules(valVar, fld.Descriptor, rules, false)
	}
}

func isMapValuesIgnored(rules *valir.FieldRules) bool {
	return rules != nil && rules.Map != nil && isIgnoredRule(rules.Map.Values)
}

func hasMapWork(fld *valir.Field, rules *valir.FieldRules, effMapValMsg bool) bool {
	if effMapValMsg {
		return true
	}
	valIsMsg := isMsgOrGroup(fld.Descriptor.MapValue().Kind())

	return rules != nil && (hasExecutableMapRules(rules, valIsMsg) || hasCompiledCEL(rules))
}

type mapLoopPlan struct {
	keyFD        protoreflect.FieldDescriptor
	valFD        protoreflect.FieldDescriptor
	keyRules     *valir.FieldRules
	valRules     *valir.FieldRules
	noSparse     bool
	hasKeyChecks bool
	hasValChecks bool
}

func buildMapLoopPlan(fld *valir.Field, mr *valir.MapRules, hasMapValMsg bool) mapLoopPlan {
	plan := mapLoopPlan{
		keyFD: fld.Descriptor.MapKey(),
		valFD: fld.Descriptor.MapValue(),
	}
	if mr != nil {
		plan.keyRules, plan.valRules, plan.noSparse = mr.Keys, mr.Values, mr.NoSparse
	}
	plan.hasKeyChecks = plan.keyRules != nil &&
		hasExecutableElemRule(plan.keyRules, false) &&
		plan.keyRules.Ignore != valir.IgnoreAlways
	plan.hasValChecks = !isIgnoredRule(plan.valRules) &&
		(hasExecutableElemRule(plan.valRules, isMsgOrGroup(plan.valFD.Kind())) || hasMapValMsg || plan.noSparse)

	return plan
}

func (em *jvmEmitter) emitMapValidation(
	valVar string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasMapValMsg bool,
) {
	var mr *valir.MapRules
	if rules != nil {
		mr = rules.Map
	}
	em.emitMapPairBounds(valVar, mr, rules)

	plan := buildMapLoopPlan(fld, mr, hasMapValMsg)
	if !plan.hasKeyChecks && !plan.hasValChecks {
		return
	}

	kVar := em.nextVar("_mk")
	vVar := em.nextVar("_mv")
	em.emitMapLoopHeader(valVar, kVar, vVar, plan.keyFD, plan.valFD, plan.hasValChecks)
	em.tw.Indent()
	em.emitMapKeySubscript(kVar, plan.keyFD.Kind())
	if plan.hasKeyChecks {
		em.emitMapKeyChecks(kVar, plan.keyFD, plan.keyRules)
	}
	if plan.hasValChecks {
		em.emitMapValueChecks(vVar, plan.valFD, plan.valRules, rules, plan.noSparse, hasMapValMsg)
	}
	em.tw.Line("if (st.stop()) {")
	em.tw.Indent()
	em.emitBreak()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
	em.stmt("st.clearTopSubscript()")
}

func (em *jvmEmitter) emitMapLoopHeader(
	mapVar, kVar, vVar string,
	keyFD, valFD protoreflect.FieldDescriptor,
	hasValChecks bool,
) {
	if em.isKotlin {
		if !hasValChecks {
			em.tw.Linef("for (%s in %s.keys) {", kVar, mapVar)

			return
		}
		if valFD.Kind() == protoreflect.EnumKind && isEnumClosed(valFD) {
			rawVar := em.nextVar("_mvRaw")
			em.tw.Linef("for ((%s, %s) in %s) {", kVar, rawVar, mapVar)
			em.tw.Indent()
			em.tw.Linef("val %s = %s.getNumber()", vVar, rawVar)
			em.tw.Dedent()

			return
		}
		em.tw.Linef("for ((%s, %s) in %s) {", kVar, vVar, mapVar)

		return
	}

	entVar := em.nextVar("_ent")
	keyBox := javaBoxedTypeName(keyFD.Kind())
	valBox := em.javaMapValueBoxedType(valFD)
	em.tw.Linef("for (final %s.Entry<%s, %s> %s : %s.entrySet()) {", javaMap, keyBox, valBox, entVar, mapVar)
	em.tw.Indent()
	em.declVar(javaScalarTypeName(keyFD.Kind()), kVar, entVar+".getKey()")
	if hasValChecks {
		if valFD.Kind() == protoreflect.EnumKind && isEnumClosed(valFD) {
			em.declVar("int", vVar, entVar+".getValue().getNumber()")
		} else {
			em.declVar(em.elemLocalType(valFD), vVar, entVar+".getValue()")
		}
	}
	em.tw.Dedent()
}

func (em *jvmEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil {
		return
	}
	if mr.MinPairs != nil {
		lit := formatLongLit(uint64ToInt64Bits(*mr.MinPairs), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(em.toLongExpr(em.collectionSizeExpr(valVar)), lit)+" < 0",
			"map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), parent, false,
		)
	}
	if mr.MaxPairs != nil {
		lit := formatLongLit(uint64ToInt64Bits(*mr.MaxPairs), em.isKotlin)
		em.emitViolationIf(
			em.compareUnsignedLongExpr(em.toLongExpr(em.collectionSizeExpr(valVar)), lit)+" > 0",
			"map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), parent, false,
		)
	}
}

func (em *jvmEmitter) emitMapKeySubscript(kVar string, keyKind protoreflect.Kind) {
	switch keyKind {
	case protoreflect.StringKind:
		em.stmt(fmt.Sprintf("st.setTopStringKey(%s)", kVar))
	case protoreflect.BoolKind:
		em.stmt(fmt.Sprintf("st.setTopBoolKey(%s)", kVar))
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		em.stmt(fmt.Sprintf("st.setTopUintKey(%s)", em.toUnsignedLongFromIntExpr(kVar)))
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		em.stmt(fmt.Sprintf("st.setTopUintKey(%s)", kVar))
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		em.stmt(fmt.Sprintf("st.setTopIntKey(%s)", em.toLongExpr(kVar)))
	default:
		em.stmt(fmt.Sprintf("st.setTopIntKey(%s)", kVar))
	}
}

func (em *jvmEmitter) emitMapKeyChecks(kVar string, keyFD protoreflect.FieldDescriptor, keyRules *valir.FieldRules) {
	em.withRulePrefix("map.keys.", func() {
		if keyRules.Ignore == valir.IgnoreIfZeroValue {
			em.tw.Linef("if (%s) {", jvmNonZeroExpr(kVar, keyFD.Kind()))
			em.tw.Indent()
			em.emitValueRules(kVar, keyFD, keyRules, true)
			em.emitFieldCELRules(kVar, keyFD, keyRules, true)
			em.tw.Dedent()
			em.tw.Line("}")

			return
		}
		em.emitValueRules(kVar, keyFD, keyRules, true)
		em.emitFieldCELRules(kVar, keyFD, keyRules, true)
	})
}

func (em *jvmEmitter) emitMapValueChecks(
	vVar string,
	valFD protoreflect.FieldDescriptor,
	valRules, parent *valir.FieldRules,
	noSparse, hasMapValMsg bool,
) {
	if noSparse && isMsgOrGroup(valFD.Kind()) {
		em.emitViolationIf(vVar+" == null", "map.no_sparse", "map value must not be nil", parent, false)
	}
	if valRules != nil {
		em.withRulePrefix("map.values.", func() {
			em.emitMapValueRuleBody(vVar, valFD, valRules)
		})
	}
	if hasMapValMsg && valFD.Message() != nil {
		em.emitSubMessageCall(vVar, valFD.Message())
	}
}

func (em *jvmEmitter) emitMapValueRuleBody(vVar string, valFD protoreflect.FieldDescriptor, valRules *valir.FieldRules) {
	if valRules.Required && isMsgOrGroup(valFD.Kind()) {
		code, _ := valir.ResolveCode(em.irFile.CodePrefix, valRules.Code, valRules.RuleCodes, "required")
		msg := resolveMessage(valRules, "required", "value is required")
		em.tw.Linef("if (%s == null) {", vVar)
		em.tw.Indent()
		em.stmt(fmt.Sprintf(
			`st.addViolation("required", %s, %s, %s, false, %t)`,
			em.strLit(em.rulePathPrefix+"required"), em.strLit(code), em.strLit(msg), valRules.Shadow,
		))
		em.tw.Line("if (st.stop()) {")
		em.tw.Indent()
		em.emitBreak()
		em.tw.Dedent()
		em.tw.Line("}")
		em.emitContinue()
		em.tw.Dedent()
		em.tw.Line("}")
	}
	if isWrapperMessage(valFD) {
		em.tw.Linef("if (%s != null) {", vVar)
		em.tw.Indent()
		wVar := em.nextVar("_mw")
		wKind := wrapperInnerKind(valFD.Message())
		em.declVar(jvmScalarTypeName(wKind, em.isKotlin), wVar, vVar+".getValue()")
		if valRules.Ignore == valir.IgnoreIfZeroValue {
			em.tw.Linef("if (%s) {", jvmNonZeroExpr(wVar, wKind))
			em.tw.Indent()
			em.emitValueRules(wVar, valFD, valRules, false)
			em.emitFieldCELRules(wVar, valFD, valRules, false)
			em.tw.Dedent()
			em.tw.Line("}")
		} else {
			em.emitValueRules(wVar, valFD, valRules, false)
			em.emitFieldCELRules(wVar, valFD, valRules, false)
		}
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(valFD.Kind()) {
		em.tw.Linef("if (%s) {", jvmNonZeroExpr(vVar, valFD.Kind()))
		em.tw.Indent()
		em.emitValueRules(vVar, valFD, valRules, false)
		em.emitFieldCELRules(vVar, valFD, valRules, false)
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	em.emitValueRules(vVar, valFD, valRules, false)
	em.emitFieldCELRules(vVar, valFD, valRules, false)
}

func (em *jvmEmitter) emitViolationIf(cond, ruleID, defMsg string, rules *valir.FieldRules, forKey bool) {
	em.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, rules, forKey)
}

func (em *jvmEmitter) emitRuleViolationIf(cond, ruleID, rulePathLeaf, defMsg string, rules *valir.FieldRules, forKey bool) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := em.rulePathPrefix + rulePathLeaf

	em.tw.Linef("if (%s) {", cond)
	em.tw.Indent()
	em.tw.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) {",
		em.strLit(ruleID), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, rules.Shadow)
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) fieldLocalType(fd protoreflect.FieldDescriptor) string {
	if fd.IsMap() {
		keyBox := javaBoxedTypeName(fd.MapKey().Kind())
		valBox := em.javaMapValueBoxedType(fd.MapValue())

		return fmt.Sprintf("%s<%s, %s>", javaMap, keyBox, valBox)
	}
	if fd.Cardinality() == protoreflect.Repeated {
		return fmt.Sprintf("%s<%s>", javaList, em.javaRepeatedElemBoxedType(fd))
	}

	return em.elemLocalType(fd)
}

func (em *jvmEmitter) elemLocalType(fd protoreflect.FieldDescriptor) string {
	if isMsgOrGroup(fd.Kind()) {
		return em.typeFQN(fd.Message())
	}

	return jvmScalarTypeName(fd.Kind(), em.isKotlin)
}

func (em *jvmEmitter) javaRepeatedElemBoxedType(fd protoreflect.FieldDescriptor) string {
	if isMsgOrGroup(fd.Kind()) {
		return em.typeFQN(fd.Message())
	}
	if fd.Kind() == protoreflect.EnumKind && isEnumClosed(fd) {
		return em.enumFQN(fd.Enum())
	}

	return javaBoxedTypeName(fd.Kind())
}

func (em *jvmEmitter) javaMapValueBoxedType(valFD protoreflect.FieldDescriptor) string {
	if isMsgOrGroup(valFD.Kind()) {
		return em.typeFQN(valFD.Message())
	}
	if valFD.Kind() == protoreflect.EnumKind && isEnumClosed(valFD) {
		return em.enumFQN(valFD.Enum())
	}

	return javaBoxedTypeName(valFD.Kind())
}

func (em *jvmEmitter) collectionSizeExpr(varName string) string {
	if em.isKotlin {
		return varName + ".size"
	}

	return varName + ".size()"
}

func (em *jvmEmitter) toLongExpr(intExpr string) string {
	if em.isKotlin {
		return "(" + intExpr + ").toLong()"
	}

	return "(long) (" + intExpr + ")"
}

func (em *jvmEmitter) durationLit(dur time.Duration) string {
	return fmt.Sprintf("%s.ofNanos(%s)", javaDuration, formatLongLit(int64(dur), em.isKotlin))
}

func (em *jvmEmitter) instantLit(ts time.Time) string {
	return fmt.Sprintf(
		"%s.ofEpochSecond(%s, %s)",
		javaInstant,
		formatLongLit(ts.Unix(), em.isKotlin),
		formatLongLit(int64(ts.Nanosecond()), em.isKotlin),
	)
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

func isWrapperMessage(fd protoreflect.FieldDescriptor) bool {
	if fd == nil || fd.Kind() != protoreflect.MessageKind || fd.Message() == nil {
		return false
	}

	return wrapperInnerKind(fd.Message()) != 0
}

func wrapperInnerKind(md protoreflect.MessageDescriptor) protoreflect.Kind {
	if md == nil {
		return 0
	}
	wrapperKinds := map[string]protoreflect.Kind{
		"google.protobuf.DoubleValue": protoreflect.DoubleKind,
		wktFloatValue:                 protoreflect.FloatKind,
		"google.protobuf.Int64Value":  protoreflect.Int64Kind,
		"google.protobuf.UInt64Value": protoreflect.Uint64Kind,
		wktInt32Value:                 protoreflect.Int32Kind,
		wktUInt32Value:                protoreflect.Uint32Kind,
		"google.protobuf.BoolValue":   protoreflect.BoolKind,
		"google.protobuf.StringValue": protoreflect.StringKind,
		"google.protobuf.BytesValue":  protoreflect.BytesKind,
	}

	return wrapperKinds[string(md.FullName())]
}

func formatNumericLits[T valir.NumericType](vals []T, flavor numFlavor, isKotlin bool) []string {
	lits := make([]string, len(vals))
	for idx, val := range vals {
		lits[idx] = formatNumericLit(val, flavor, isKotlin)
	}

	return lits
}

func formatNumericLit[T valir.NumericType](val T, flavor numFlavor, isKotlin bool) string {
	switch typed := any(val).(type) {
	case float32:
		return formatFloat32Lit(typed)
	case float64:
		return formatFloat64Lit(typed)
	case int32:
		return formatIntLit(typed, isKotlin)
	case int64:
		return formatLongLit(typed, isKotlin)
	case uint32:
		return formatIntLit(uint32ToInt32Bits(typed), isKotlin)
	case uint64:
		return formatLongLit(uint64ToInt64Bits(typed), isKotlin)
	default:
		_ = flavor

		return fmt.Sprint(val)
	}
}

func formatFloat32Lit(val float32) string {
	f64 := float64(val)
	switch {
	case math.IsNaN(f64):
		return "Float.NaN"
	case math.IsInf(f64, 1):
		return "Float.POSITIVE_INFINITY"
	case math.IsInf(f64, -1):
		return "Float.NEGATIVE_INFINITY"
	default:
		str := strconv.FormatFloat(f64, 'g', -1, 32)
		if !strings.ContainsAny(str, ".eE") {
			str += ".0"
		}

		return str + "f"
	}
}

func formatFloat64Lit(val float64) string {
	switch {
	case math.IsNaN(val):
		return "Double.NaN"
	case math.IsInf(val, 1):
		return "Double.POSITIVE_INFINITY"
	case math.IsInf(val, -1):
		return "Double.NEGATIVE_INFINITY"
	default:
		str := strconv.FormatFloat(val, 'g', -1, 64)
		if !strings.ContainsAny(str, ".eE") {
			str += ".0"
		}

		return str
	}
}

func durationsToNanos(durs []time.Duration) []int64 {
	out := make([]int64, len(durs))
	for idx, dur := range durs {
		out[idx] = int64(dur)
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

	return hasAnyNumericExec(rules) || hasNonNumericExec(rules)
}

func hasAnyNumericExec(rules *valir.FieldRules) bool {
	return hasNumericExec(rules.Float) || hasNumericExec(rules.Double) || hasNumericExec(rules.Int32) ||
		hasNumericExec(rules.Int64) || hasNumericExec(rules.UInt32) || hasNumericExec(rules.UInt64)
}

func hasNonNumericExec(rules *valir.FieldRules) bool {
	return hasScalarNonNumericExec(rules) || hasWKTNonNumericExec(rules)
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

func hasEnumExec(er *valir.EnumRules) bool {
	return er.Const != nil || er.DefinedOnly || len(er.In) > 0 || len(er.NotIn) > 0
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
	return hasBytesMatchExec(br) || hasBytesFormatExec(br)
}

func hasBytesMatchExec(br *valir.BytesRules) bool {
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
