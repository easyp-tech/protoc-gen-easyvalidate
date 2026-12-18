package csharp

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

type numFlavor uint8

const (
	numKindFloat32 numFlavor = iota
	numKindFloat64
	numKindInt32
	numKindInt64
	numKindUint32
	numKindUint64
)

func (em *csEmitter) emitMessageBody(msg *valir.Message) {
	em.tw.Line("if (st.Stop()) { return; }")

	var fmf protoreflect.FieldDescriptor
	if msg.FieldMaskField != "" && msg.Descriptor != nil {
		fmf = msg.Descriptor.Fields().ByName(protoreflect.Name(msg.FieldMaskField))
	}
	hasFMGuard := fmf != nil
	var prevFMVar, pushedFMVar string
	if hasFMGuard {
		prevFMVar, pushedFMVar = em.emitFieldMaskGuardOpen(fmf)
		em.tw.Line("try")
		em.tw.Line("{")
		em.tw.Indent()
	}

	ctxIndex := em.emitContextMaskSetup(msg)
	em.emitOneofRequiredRules(msg, ctxIndex)
	msgOneofFields := em.emitMessageOneofRules(msg)
	em.emitMessageBodyRules(msg, ctxIndex, msgOneofFields)

	if hasFMGuard {
		em.tw.Dedent()
		em.tw.Line("}")
		em.tw.Line("finally")
		em.tw.Line("{")
		em.tw.Indent()
		em.tw.Linef("if (%s) { st.SetActiveFieldMask(%s); }", pushedFMVar, prevFMVar)
		em.tw.Dedent()
		em.tw.Line("}")
	}
}

func (em *csEmitter) emitFieldMaskGuardOpen(fmf protoreflect.FieldDescriptor) (string, string) {
	prevFM := em.nextVar("_prevFM")
	pushedFM := em.nextVar("_pushedFM")
	fmPaths := em.nextVar("_fmPaths")

	em.tw.Linef("var %s = st.ActiveFieldMask;", prevFM)
	em.tw.Linef("bool %s = false;", pushedFM)
	em.tw.Linef("if (%s.Count == 0 && %s)", prevFM, csharpHasFieldExpr(csThisRecv, fmf))
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("var %s = %s.Paths;", fmPaths, csharpFieldReadExpr(csThisRecv, fmf))
	em.tw.Linef("if (%s.Count > 0)", fmPaths)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("st.SetActiveFieldMask(%s);", fmPaths)
	em.tw.Linef("%s = true;", pushedFM)
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")

	return prevFM, pushedFM
}

func (em *csEmitter) emitContextMaskSetup(msg *valir.Message) map[string]uint {
	ctxIndex := make(map[string]uint, len(msg.ContextNames))
	for idx, name := range msg.ContextNames {
		ctxIndex[name] = uint(idx)
	}
	if len(msg.ContextNames) == 0 {
		return ctxIndex
	}
	knownArr := em.hoistStringArray("CTX_", msg.ContextNames)
	defExpr := csNullLit
	if len(msg.DefaultContexts) > 0 {
		defExpr = em.hoistStringArray("DEF_CTX_", msg.DefaultContexts)
	}
	em.tw.Linef("ulong _ctxMask = st.ResolveContextMask(%s, %s);", defExpr, knownArr)
	em.tw.Line("_ = _ctxMask;")

	return ctxIndex
}

func (em *csEmitter) emitOneofRequiredRules(msg *valir.Message, ctxIndex map[string]uint) {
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
			em.tw.Linef(
				"if (!st.ShouldSkipField(%s) && !(%s))",
				em.strLit(oneof.Name),
				csharpHasOneofExpr(csThisRecv, oneof.Descriptor),
			)
			em.tw.Line("{")
			em.tw.Indent()
			em.tw.Linef("st.PushOneof(%s);", em.strLit(oneof.Name))
			stopVar := em.nextVar("_stop")
			em.tw.Linef(
				`bool %s = st.AddViolation("required", "", %s, %s, false, false);`,
				stopVar, em.strLit(code), em.strLit(errMsg),
			)
			em.tw.Line("st.PopField();")
			em.tw.Linef("if (%s) { return; }", stopVar)
			em.tw.Dedent()
			em.tw.Line("}")
		})
	}
}

func (em *csEmitter) emitMessageOneofRules(msg *valir.Message) map[string]bool {
	msgOneofFields := make(map[string]bool)
	for _, mo := range msg.MessageOneofs {
		cntVar := em.nextVar("_moCnt")
		em.tw.Linef("int %s = 0;", cntVar)
		for _, fieldName := range mo.Fields {
			msgOneofFields[fieldName] = true
			if msg.Descriptor == nil {
				continue
			}
			fd := msg.Descriptor.Fields().ByName(protoreflect.Name(fieldName))
			if fd == nil {
				continue
			}
			em.tw.Linef("if (%s) { %s++; }", csharpHasFieldExpr(csThisRecv, fd), cntVar)
		}
		em.emitMessageOneofCheck(cntVar, " > 1", mo, "message.oneof", "only one of the fields may be set")
		if mo.Required {
			em.emitMessageOneofCheck(cntVar, " == 0", mo, "message.oneof.required", "at least one of the fields must be set")
		}
	}

	return msgOneofFields
}

func (em *csEmitter) emitMessageOneofCheck(cntVar, cmp string, mo *valir.MessageOneofRule, codeRuleID, defMsg string) {
	code := mo.Code
	if code == "" {
		code, _ = valir.ResolveCode(em.irFile.CodePrefix, "", nil, codeRuleID)
	}
	errMsg := mo.ErrorMessage
	if errMsg == "" {
		errMsg = defMsg
	}
	em.tw.Linef("if (%s%s)", cntVar, cmp)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef(`if (st.AddViolation("message.oneof", "", %s, %s, false, false)) { return; }`, em.strLit(code), em.strLit(errMsg))
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitMessageBodyRules(
	msg *valir.Message,
	ctxIndex map[string]uint,
	msgOneofFields map[string]bool,
) {
	for _, fld := range msg.Fields {
		if fld.Descriptor == nil {
			continue
		}
		em.emitFieldOnRecv(csThisRecv, fld, ctxIndex, msgOneofFields[fld.Name])
	}
	for _, nr := range msg.NestedRules {
		em.emitNestedFieldRule(nr, ctxIndex)
	}
	for _, cr := range msg.CEL {
		if cr.Compiled == nil {
			continue
		}
		em.emitContextWrapper(ctxIndex, cr.Contexts, cr.SkipContexts, cr.Shadow, func() {
			em.emitCELCheck(csThisRecv, msg.Descriptor, nil, cr, false)
		})
	}
}

func (em *csEmitter) emitContextWrapper(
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
		cond = "st.IncludeShadow"
	}
	if reqMask != 0 || skipMask != 0 {
		allowsExpr := fmt.Sprintf(
			"%s.ContextAllows(_ctxMask, %s, %s)",
			rtState, formatUint64Lit(reqMask), formatUint64Lit(skipMask),
		)
		if cond != "" {
			cond += " && " + allowsExpr
		} else {
			cond = allowsExpr
		}
	}
	em.tw.Linef("if (%s)", cond)
	em.tw.Line("{")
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

func (em *csEmitter) emitNestedFieldRule(nr *valir.NestedFieldRule, ctxIndex map[string]uint) {
	if nr.Rules == nil || len(nr.Steps) == 0 {
		return
	}
	curRecv := csThisRecv
	opened := 0
	for idx := range len(nr.Steps) - 1 {
		stepDesc := nr.Steps[idx]
		if stepDesc.Message() == nil {
			return
		}
		vName := em.nextVar("_nr")
		em.tw.Linef("var %s = %s;", vName, csharpFieldReadExpr(curRecv, stepDesc))
		em.tw.Linef("if (%s is not null)", vName)
		em.tw.Line("{")
		em.tw.Indent()
		opened++
		em.tw.Linef("st.PushField(%d, %s, %d);", stepDesc.Number(), em.strLit(string(stepDesc.Name())), int32(stepDesc.Kind()))
		curRecv = vName
	}

	leafDesc := nr.Steps[len(nr.Steps)-1]
	em.emitFieldOnRecv(curRecv, buildSyntheticField(leafDesc, nr.Rules), ctxIndex, false)

	for range opened {
		em.tw.Line("st.PopField();")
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
	if od := leafDesc.ContainingOneof(); od != nil && !od.IsSynthetic() {
		synthField.OneofName = string(od.Name())
	}
	if leafDesc.Kind() == protoreflect.MessageKind && leafDesc.Message() != nil {
		synthField.MessageName = string(leafDesc.Message().FullName())
		if wk := wrapperInnerKind(leafDesc.Message()); wk != 0 {
			synthField.IsWrapper = true
			synthField.WrapperKind = wk
		}
	}

	return synthField
}

func (em *csEmitter) emitFieldOnRecv(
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
		em.tw.Linef("if (!st.ShouldSkipField(%s))", em.strLit(fld.Name))
		em.tw.Line("{")
		em.tw.Indent()
		em.emitPushField(fld)
		hasSkips := em.emitFieldSkipPush(rules)
		em.emitFieldBody(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg, inMessageOneof)
		if hasSkips {
			em.tw.Line("st.PopSkips();")
		}
		em.tw.Line("st.PopField();")
		em.tw.Line("if (st.Stop()) { return; }")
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

func (em *csEmitter) emitFieldSkipPush(rules *valir.FieldRules) bool {
	if rules == nil || len(rules.SkippedFields) == 0 {
		return false
	}
	skipVar := em.hoistStringArray("SKIP_", rules.SkippedFields)
	em.tw.Linef("st.PushSkips(%s);", skipVar)

	return true
}

func (em *csEmitter) emitPushField(fld *valir.Field) {
	if fld.IsMap {
		em.tw.Linef(
			"st.PushMapField(%d, %s, %d, %d, %d);",
			fld.Number,
			em.strLit(fld.Name),
			int32(fld.Kind),
			int32(fld.Descriptor.MapKey().Kind()),
			int32(fld.Descriptor.MapValue().Kind()),
		)

		return
	}
	em.tw.Linef("st.PushField(%d, %s, %d);", fld.Number, em.strLit(fld.Name), int32(fld.Kind))
}

func fieldMessageFlags(fld *valir.Field) (bool, bool, bool) {
	isValidatedMsg := isMsgOrGroup(fld.Kind) && !fld.IsWrapper && !isWKTLeaf(fld.MessageName)
	hasNestedMsg := !fld.IsMap && fld.Cardinality != protoreflect.Repeated && isValidatedMsg
	hasRepeatedMsg := !fld.IsMap && fld.Cardinality == protoreflect.Repeated && isValidatedMsg
	hasMapValMsg := fld.IsMap && fld.MessageName != "" && !isWKTLeaf(fld.MessageName)

	return hasNestedMsg, hasRepeatedMsg, hasMapValMsg
}

func (em *csEmitter) emitFieldBody(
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
		em.tw.Linef("if (%s)", skipCheck)
		em.tw.Line("{")
		em.tw.Indent()
		em.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	em.emitPresentFieldValidation(recv, fld, rules, hasNestedMsg, hasRepeatedMsg, hasMapValMsg)
}

func (em *csEmitter) emitRequiredFieldBody(
	recv string,
	fld *valir.Field,
	rules *valir.FieldRules,
	hasNestedMsg, hasRepeatedMsg, hasMapValMsg bool,
) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, rules.Code, rules.RuleCodes, "required")
	msg := resolveMessage(rules, "required", "value is required")

	presentExpr := csharpHasFieldExpr(recv, fld.Descriptor)
	em.tw.Linef("if (!(%s))", presentExpr)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef(
		`st.AddViolation("required", %s, %s, %s, false, %t);`,
		em.strLit(em.rulePathPrefix+"required"),
		em.strLit(code),
		em.strLit(msg),
		rules.Shadow,
	)
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Line("else")
	em.tw.Line("{")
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
		return csharpHasFieldExpr(recv, fld.Descriptor) + pgvZeroSuffixExpr(recv, fld, rules, ignoreZero)
	case ignoreZero:
		if fld.IsMap || fld.Cardinality == protoreflect.Repeated {
			return csharpHasFieldExpr(recv, fld.Descriptor)
		}
		if !isMsgOrGroup(fld.Kind) {
			return csharpNonZeroExpr(csharpFieldReadExpr(recv, fld.Descriptor), fld.Kind)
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

	return " && " + csharpNonZeroExpr(csharpFieldReadExpr(recv, fld.Descriptor), fld.Kind)
}

func (em *csEmitter) emitPresentFieldValidation(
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

func (em *csEmitter) emitScalarPresentFieldValidation(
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
	em.tw.Linef("var %s = %s;", valVar, csharpFieldReadExpr(recv, fld.Descriptor))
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

func (em *csEmitter) emitWrapperFieldValidation(recv string, fld *valir.Field, rules *valir.FieldRules) {
	if rules == nil || (!hasExecutableValueRules(rules) && !hasCompiledCEL(rules)) {
		return
	}
	valVar := em.nextVar("_v")
	em.tw.Linef("var %s = %s;", valVar, csharpFieldReadExpr(recv, fld.Descriptor))
	em.tw.Linef("if (%s is not null)", valVar)
	em.tw.Line("{")
	em.tw.Indent()
	unwrapped := em.nextVar("_w")
	if isValueTypeWrapper(fld.WrapperKind) {
		em.tw.Linef("%s %s = %s.Value;", csharpScalarTypeName(fld.WrapperKind), unwrapped, valVar)
	} else {
		em.tw.Linef("%s %s = %s;", csharpScalarTypeName(fld.WrapperKind), unwrapped, valVar)
	}
	if rules.Ignore == valir.IgnoreIfZeroValue {
		em.tw.Linef("if (%s)", csharpNonZeroExpr(unwrapped, fld.WrapperKind))
		em.tw.Line("{")
		em.tw.Indent()
		em.emitValueRules(unwrapped, fld.Descriptor, rules, false)
		em.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
		em.tw.Dedent()
		em.tw.Line("}")
	} else {
		em.emitValueRules(unwrapped, fld.Descriptor, rules, false)
		em.emitFieldCELRules(unwrapped, fld.Descriptor, rules, false)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitSubMessageCall(valVar string, subMD protoreflect.MessageDescriptor) {
	if subMD == nil {
		return
	}
	fullName := string(subMD.FullName())
	if _, generated := em.generatedMsgs[fullName]; generated {
		em.tw.Linef("if (%s is not null && !st.Stop())", valVar)
		em.tw.Line("{")
		em.tw.Indent()
		em.tw.Linef("%s.ValidateWithState(st);", valVar)
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	// If subMD is absent from descIndex (external assembly), check IValidatable via object cast to avoid CS0184.
	if _, knownLocal := em.descIndex[fullName]; !knownLocal {
		subVar := em.nextVar("_sub")
		em.tw.Linef("if ((object?)%s is %s %s && !st.Stop())", valVar, rtValidatable, subVar)
		em.tw.Line("{")
		em.tw.Indent()
		em.tw.Linef("%s.ValidateWithState(st);", subVar)
		em.tw.Dedent()
		em.tw.Line("}")
	}
}

func (em *csEmitter) emitFieldCELRules(valVar string, fd protoreflect.FieldDescriptor, rules *valir.FieldRules, forKey bool) {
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

func (em *csEmitter) emitValueRules(valVar string, fd protoreflect.FieldDescriptor, rules *valir.FieldRules, forKey bool) {
	if rules == nil {
		return
	}
	if em.emitNumericValueRules(valVar, rules, forKey) {
		return
	}
	em.emitNonNumericValueRules(valVar, fd, rules, forKey)
}

func (em *csEmitter) emitNumericValueRules(valVar string, rules *valir.FieldRules, forKey bool) bool {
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

func (em *csEmitter) emitNonNumericValueRules(valVar string, fd protoreflect.FieldDescriptor, rules *valir.FieldRules, forKey bool) {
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
	em *csEmitter,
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
	em *csEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	if (flavor == numKindFloat32 || flavor == numKindFloat64) && num.Finite != nil && *num.Finite {
		em.emitViolationIf(
			fmt.Sprintf("!%s.IsFinite(%s)", rtFormats, valVar),
			prefix+".finite", "value must be finite", parent, forKey,
		)
	}
	if num.Const != nil {
		lit := formatNumericLit(*num.Const, flavor)
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			prefix+".const",
			fmt.Sprintf("value must equal %v", *num.Const),
			parent, forKey,
		)
	}
}

func emitNumericMembership[T valir.NumericType](
	em *csEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	if len(num.In) > 0 {
		lits := formatNumericLits(num.In, flavor)
		em.emitNumericSetCheck(valVar, lits, false, prefix+".in", "value must be in list", parent, forKey)
	}
	if len(num.NotIn) > 0 {
		lits := formatNumericLits(num.NotIn, flavor)
		em.emitNumericSetCheck(valVar, lits, true, prefix+".not_in", "value must not be in list", parent, forKey)
	}
}

func emitNumericRange[T valir.NumericType](
	em *csEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	lowVal, lowInc := boundVal(num.Gt, num.Gte)
	highVal, highInc := boundVal(num.Lt, num.Lte)
	lowLit := formatNumericLit(lowVal, flavor)
	highLit := formatNumericLit(highVal, flavor)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	lowCheck := fmt.Sprintf("%s %s %s", valVar, lowOp, lowLit)
	highCheck := fmt.Sprintf("%s %s %s", valVar, highOp, highLit)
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
	em *csEmitter,
	valVar string,
	num *valir.NumericRules[T],
	parent *valir.FieldRules,
	forKey bool,
	flavor numFlavor,
) {
	prefix := num.RulePrefix
	if num.Lt != nil {
		lit := formatNumericLit(*num.Lt, flavor)
		em.emitViolationIf(
			fmt.Sprintf("!(%s < %s)", valVar, lit),
			prefix+".lt", fmt.Sprintf("value must be less than %v", *num.Lt), parent, forKey,
		)
	}
	if num.Lte != nil {
		lit := formatNumericLit(*num.Lte, flavor)
		em.emitViolationIf(
			fmt.Sprintf("!(%s <= %s)", valVar, lit),
			prefix+".lte", fmt.Sprintf("value must be less than or equal to %v", *num.Lte), parent, forKey,
		)
	}
	if num.Gt != nil {
		lit := formatNumericLit(*num.Gt, flavor)
		em.emitViolationIf(
			fmt.Sprintf("!(%s > %s)", valVar, lit),
			prefix+".gt", fmt.Sprintf("value must be greater than %v", *num.Gt), parent, forKey,
		)
	}
	if num.Gte != nil {
		lit := formatNumericLit(*num.Gte, flavor)
		em.emitViolationIf(
			fmt.Sprintf("!(%s >= %s)", valVar, lit),
			prefix+".gte", fmt.Sprintf("value must be greater than or equal to %v", *num.Gte), parent, forKey,
		)
	}
}

func (em *csEmitter) emitNumericSetCheck(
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

func (em *csEmitter) emitStringRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	em.emitStringLengthRules(valVar, str, parent, forKey)
	em.emitStringPatternAndMatchRules(valVar, str, parent, forKey)
	em.emitStringWellKnownRules(valVar, str, parent, forKey)
}

func (em *csEmitter) emitStringLengthRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	if str.Const != nil {
		em.emitViolationIf(
			fmt.Sprintf("!global::System.String.Equals(%s, %s, global::System.StringComparison.Ordinal)", valVar, em.strLit(*str.Const)),
			"string.const", fmt.Sprintf("value must equal %q", *str.Const), parent, forKey,
		)
	}
	if str.Len != nil || str.MinLen != nil || str.MaxLen != nil {
		lenVar := em.nextVar("_rlen")
		em.tw.Linef("ulong %s = %s.Utf8Len(%s);", lenVar, rtFormats, valVar)
		em.emitUnsignedLenBounds(lenVar, str.Len, str.MinLen, str.MaxLen, "string", "characters", parent, forKey)
	}
	if str.LenBytes != nil || str.MinBytes != nil || str.MaxBytes != nil {
		blenVar := em.nextVar("_blen")
		em.tw.Linef("ulong %s = %s.Utf8ByteLen(%s);", blenVar, rtFormats, valVar)
		em.emitUnsignedByteLenBounds(blenVar, str.LenBytes, str.MinBytes, str.MaxBytes, parent, forKey)
	}
}

func (em *csEmitter) emitUnsignedLenBounds(
	lenVar string,
	exact, minVal, maxVal *uint64,
	prefix, unit string,
	parent *valir.FieldRules,
	forKey bool,
) {
	if exact != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", lenVar, formatUint64Lit(*exact)),
			prefix+".len", fmt.Sprintf("value length must be %d %s", *exact, unit), parent, forKey,
		)
	}
	if minVal != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s < %s", lenVar, formatUint64Lit(*minVal)),
			prefix+".min_len", fmt.Sprintf("value length must be at least %d %s", *minVal, unit), parent, forKey,
		)
	}
	if maxVal != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s > %s", lenVar, formatUint64Lit(*maxVal)),
			prefix+".max_len", fmt.Sprintf("value length must be at most %d %s", *maxVal, unit), parent, forKey,
		)
	}
}

func (em *csEmitter) emitUnsignedByteLenBounds(
	lenVar string,
	exact, minVal, maxVal *uint64,
	parent *valir.FieldRules,
	forKey bool,
) {
	if exact != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", lenVar, formatUint64Lit(*exact)),
			"string.len_bytes", fmt.Sprintf("value length must be %d bytes", *exact), parent, forKey,
		)
	}
	if minVal != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s < %s", lenVar, formatUint64Lit(*minVal)),
			"string.min_bytes", fmt.Sprintf("value length must be at least %d bytes", *minVal), parent, forKey,
		)
	}
	if maxVal != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s > %s", lenVar, formatUint64Lit(*maxVal)),
			"string.max_bytes", fmt.Sprintf("value length must be at most %d bytes", *maxVal), parent, forKey,
		)
	}
}

func (em *csEmitter) emitStringPatternAndMatchRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	if str.PatternAssetID != "" {
		reField := em.useRegex(str.PatternAssetID)
		em.emitViolationIf(
			fmt.Sprintf("!%s.IsMatch(%s)", reField, valVar),
			"string.pattern", "value does not match regex pattern", parent, forKey,
		)
	}
	if str.Prefix != nil {
		em.emitViolationIf(
			fmt.Sprintf("!%s.StartsWith(%s, global::System.StringComparison.Ordinal)", valVar, em.strLit(*str.Prefix)),
			"string.prefix", fmt.Sprintf("value does not have prefix %q", *str.Prefix), parent, forKey,
		)
	}
	if str.Suffix != nil {
		em.emitViolationIf(
			fmt.Sprintf("!%s.EndsWith(%s, global::System.StringComparison.Ordinal)", valVar, em.strLit(*str.Suffix)),
			"string.suffix", fmt.Sprintf("value does not have suffix %q", *str.Suffix), parent, forKey,
		)
	}
	if str.Contains != nil {
		em.emitViolationIf(
			fmt.Sprintf("!%s.Contains(%s, global::System.StringComparison.Ordinal)", valVar, em.strLit(*str.Contains)),
			"string.contains", fmt.Sprintf("value does not contain substring %q", *str.Contains), parent, forKey,
		)
	}
	if str.NotContains != nil {
		em.emitViolationIf(
			fmt.Sprintf("%s.Contains(%s, global::System.StringComparison.Ordinal)", valVar, em.strLit(*str.NotContains)),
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

func (em *csEmitter) emitStringSetCheck(
	valVar string,
	vals []string,
	negate bool,
	ruleID, defMsg string,
	parent *valir.FieldRules,
	forKey bool,
) {
	arrName := em.hoistStringArray("STR_SET_", vals)
	cond := fmt.Sprintf("!%s.ContainsString(%s, %s)", rtFormats, valVar, arrName)
	if negate {
		cond = fmt.Sprintf("%s.ContainsString(%s, %s)", rtFormats, valVar, arrName)
	}
	em.emitViolationIf(cond, ruleID, defMsg, parent, forKey)
}

func (em *csEmitter) emitStringWellKnownRules(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	type formatSpec struct {
		enabled bool
		rtFunc  string
		extra   string
		ruleID  string
		msg     string
		noEmpty bool
	}
	specs := []formatSpec{
		{str.Email, "IsEmail", "", "string.email", "value must be a valid email address", false},
		{str.Hostname, "IsHostname", "", "string.hostname", "value must be a valid hostname", false},
		{str.IP, "IsIp", "", "string.ip", "value must be a valid IP address", false},
		{str.IPv4, "IsIpv4", "", "string.ipv4", "value must be a valid IPv4 address", false},
		{str.IPv6, "IsIpv6", "", "string.ipv6", "value must be a valid IPv6 address", false},
		{str.URI, "IsUri", "", "string.uri", "value must be a valid URI", false},
		{str.URIRef, "IsUriRef", "", "string.uri_ref", "value must be a valid URI reference", true},
		{str.Address, "IsAddress", "", "string.address", "value must be a valid hostname or IP address", false},
		{str.UUID, "IsUuid", "", "string.uuid", "value must be a valid UUID", false},
		{str.TUUID, "IsTuuid", "", "string.tuuid", "value must be a valid trimmed UUID", false},
		{str.IPWithPrefixLen, "IsIpWithPrefixLen", "", "string.ip_with_prefixlen", "value must be a valid IP with prefix length", false},
		{str.IPv4WithPrefixLn, "IsIpv4WithPrefixLen", "", "string.ipv4_with_prefixlen", "value must be a valid IPv4 with prefix length", false},
		{str.IPv6WithPrefixLn, "IsIpv6WithPrefixLen", "", "string.ipv6_with_prefixlen", "value must be a valid IPv6 with prefix length", false},
		{str.IPPrefix, "IsIpPrefix", "", "string.ip_prefix", "value must be a valid IP network prefix", false},
		{str.IPv4Prefix, "IsIpv4Prefix", "", "string.ipv4_prefix", "value must be a valid IPv4 network prefix", false},
		{str.IPv6Prefix, "IsIpv6Prefix", "", "string.ipv6_prefix", "value must be a valid IPv6 network prefix", false},
		{str.HostAndPort, "IsHostAndPort", ", true", "string.host_and_port", "value must be a valid host:port", false},
		{str.ULID, "IsUlid", "", "string.ulid", "value must be a valid ULID", false},
		{str.ProtobufFQN, "IsProtobufFqn", "", "string.protobuf_fqn", "value must be a valid protobuf FQN", false},
		{str.ProtobufDotFQN, "IsProtobufDotFqn", "", "string.protobuf_dot_fqn", "value must be a valid dot-prefixed protobuf FQN", false},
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

func (em *csEmitter) emitStringWellKnownRegex(valVar string, str *valir.StringRules, parent *valir.FieldRules, forKey bool) {
	strict := true
	if str.Strict != nil {
		strict = *str.Strict
	}
	switch str.WellKnownRegex {
	case valir.KnownRegexUnspecified:
	case valir.KnownRegexHTTPHeaderName:
		expr := fmt.Sprintf("%s.IsHttpHeaderName(%s, %t)", rtFormats, valVar, strict)
		em.emitStringFormatCheck(
			valVar, expr, "string.well_known_regex.header_name",
			"string.well_known_regex", "value must be a valid HTTP header name", parent, forKey,
		)
	case valir.KnownRegexHTTPHeaderValue:
		cond := fmt.Sprintf("!%s.IsHttpHeaderValue(%s, %t)", rtFormats, valVar, strict)
		em.emitRuleViolationIf(
			cond, "string.well_known_regex.header_value",
			"string.well_known_regex", "value must be a valid HTTP header value", parent, forKey,
		)
	}
}

func (em *csEmitter) emitStringFormatCheck(
	valVar, validExpr, ruleID, rulePathLeaf, defMsg string,
	rules *valir.FieldRules,
	forKey bool,
) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := em.rulePathPrefix + rulePathLeaf

	em.tw.Linef("if (%s.Length == 0)", valVar)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		em.strLit(ruleID+"_empty"), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, rules.Shadow)
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Linef("else if (!%s)", validExpr)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		em.strLit(ruleID), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, rules.Shadow)
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitBytesRules(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	em.emitBytesLengthAndPattern(valVar, br, parent, forKey)
	em.emitBytesSubstringAndSet(valVar, br, parent, forKey)
	em.emitBytesWellKnown(valVar, br, parent, forKey)
}

func (em *csEmitter) emitBytesLengthAndPattern(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	if br.HasConst {
		cond := fmt.Sprintf("!%s.Equals(%s)", valVar, em.bytesExpr(br.Const))
		em.emitViolationIf(cond, "bytes.const", "value does not equal required bytes", parent, forKey)
	}
	if br.Len != nil || br.MinLen != nil || br.MaxLen != nil {
		lenVar := em.nextVar("_blen")
		em.tw.Linef("ulong %s = (ulong)%s.Length;", lenVar, valVar)
		em.emitUnsignedLenBounds(lenVar, br.Len, br.MinLen, br.MaxLen, "bytes", "bytes", parent, forKey)
	}
	if br.PatternAssetID != "" {
		em.tw.Linef("if (!%s.IsValidUtf8(%s))", rtFormats, valVar)
		em.tw.Line("{")
		em.tw.Indent()
		em.tw.Line(`st.SetRuntimeError("value must be valid UTF-8 to apply regexp");`)
		em.tw.Line("return;")
		em.tw.Dedent()
		em.tw.Line("}")
		reField := em.useRegex(br.PatternAssetID)
		cond := fmt.Sprintf("!%s.IsMatch(%s.DecodeStrictUtf8(%s))", reField, rtFormats, valVar)
		em.emitViolationIf(cond, "bytes.pattern", "value does not match regex pattern", parent, forKey)
	}
}

func (em *csEmitter) emitBytesSubstringAndSet(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	if br.HasPrefix {
		cond := fmt.Sprintf("!%s.BytesStartsWith(%s, %s)", rtFormats, valVar, em.bytesExpr(br.Prefix))
		em.emitViolationIf(cond, "bytes.prefix", "value does not have required prefix", parent, forKey)
	}
	if br.HasSuffix {
		cond := fmt.Sprintf("!%s.BytesEndsWith(%s, %s)", rtFormats, valVar, em.bytesExpr(br.Suffix))
		em.emitViolationIf(cond, "bytes.suffix", "value does not have required suffix", parent, forKey)
	}
	if br.HasContains {
		cond := fmt.Sprintf("!%s.BytesContains(%s, %s)", rtFormats, valVar, em.bytesExpr(br.Contains))
		em.emitViolationIf(cond, "bytes.contains", "value does not contain required bytes", parent, forKey)
	}
	if len(br.In) > 0 {
		arr := em.hoistBytesArray("BYTES_SET_", br.In)
		cond := fmt.Sprintf("!%s.ContainsBytes(%s, %s)", rtFormats, valVar, arr)
		em.emitViolationIf(cond, "bytes.in", "value must be in allowed list", parent, forKey)
	}
	if len(br.NotIn) > 0 {
		arr := em.hoistBytesArray("BYTES_SET_", br.NotIn)
		cond := fmt.Sprintf("%s.ContainsBytes(%s, %s)", rtFormats, valVar, arr)
		em.emitViolationIf(cond, "bytes.not_in", "value must not be in forbidden list", parent, forKey)
	}
}

func (em *csEmitter) emitBytesWellKnown(valVar string, br *valir.BytesRules, parent *valir.FieldRules, forKey bool) {
	if br.IP {
		em.emitViolationIf(
			fmt.Sprintf("!%s.IsIpBytes(%s)", rtFormats, valVar),
			"bytes.ip", "value must be a valid IP address", parent, forKey,
		)
	}
	if br.IPv4 {
		em.emitViolationIf(
			fmt.Sprintf("!%s.IsIpv4Bytes(%s)", rtFormats, valVar),
			"bytes.ipv4", "value must be a valid IPv4 address", parent, forKey,
		)
	}
	if br.IPv6 {
		em.emitViolationIf(
			fmt.Sprintf("!%s.IsIpv6Bytes(%s)", rtFormats, valVar),
			"bytes.ipv6", "value must be a valid IPv6 address", parent, forKey,
		)
	}
	if br.UUID {
		em.emitBytesUUIDCheck(valVar, parent, forKey)
	}
}

func (em *csEmitter) emitBytesUUIDCheck(valVar string, parent *valir.FieldRules, forKey bool) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, parent.Code, parent.RuleCodes, "bytes.uuid")
	msg := resolveMessage(parent, "bytes.uuid", "value must be a valid 16-byte UUID")
	rp := em.rulePathPrefix + "bytes.uuid"
	em.tw.Linef("if (%s.IsEmpty)", valVar)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef(`if (st.AddViolation("bytes.uuid_empty", %s, %s, %s, %t, %t)) { return; }`,
		em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, parent.Shadow)
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Linef("else if (!%s.IsUuidBytes(%s))", rtFormats, valVar)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef(`if (st.AddViolation("bytes.uuid", %s, %s, %s, %t, %t)) { return; }`,
		em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, parent.Shadow)
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitEnumRules(
	valVar string,
	fd protoreflect.FieldDescriptor,
	er *valir.EnumRules,
	parent *valir.FieldRules,
	forKey bool,
) {
	if er.Const != nil {
		lit := formatInt32Lit(*er.Const)
		em.emitViolationIf(
			fmt.Sprintf("%s != %s", valVar, lit),
			"enum.const", fmt.Sprintf("value must equal %d", *er.Const), parent, forKey,
		)
	}
	if er.DefinedOnly && fd != nil && fd.Enum() != nil {
		cond := formatEnumUndefinedCond(valVar, fd.Enum())
		em.emitViolationIf(cond, "enum.defined_only", "value must be a defined enum value", parent, forKey)
	}
	if len(er.In) > 0 {
		lits := formatNumericLits(er.In, numKindInt32)
		em.emitNumericSetCheck(valVar, lits, false, "enum.in", "value must be in list", parent, forKey)
	}
	if len(er.NotIn) > 0 {
		lits := formatNumericLits(er.NotIn, numKindInt32)
		em.emitNumericSetCheck(valVar, lits, true, "enum.not_in", "value must not be in list", parent, forKey)
	}
}

// formatEnumUndefinedCond builds an O(1), zero-reflection, AOT-safe C# pattern match
// checking whether valVar is NOT one of the deduplicated defined proto enum numbers.
func formatEnumUndefinedCond(valVar string, ed protoreflect.EnumDescriptor) string {
	vals := ed.Values()
	nums := make([]int32, 0, vals.Len())
	seen := make(map[int32]bool, vals.Len())
	for idx := range vals.Len() {
		num := int32(vals.Get(idx).Number())
		if !seen[num] {
			seen[num] = true
			nums = append(nums, num)
		}
	}
	if len(nums) == 0 {
		return csTrueLit
	}
	slices.Sort(nums)
	parts := make([]string, len(nums))
	for idx, num := range nums {
		parts[idx] = formatInt32Lit(num)
	}

	return fmt.Sprintf("!(%s is %s)", valVar, strings.Join(parts, " or "))
}

func (em *csEmitter) emitAnyRules(valVar string, ar *valir.AnyRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s is not null)", valVar)
	em.tw.Line("{")
	em.tw.Indent()
	tuVar := em.nextVar("_tu")
	em.tw.Linef("string %s = %s.TypeUrl;", tuVar, valVar)
	if len(ar.In) > 0 {
		em.emitStringSetCheck(tuVar, ar.In, false, "any.in", "type URL must be in allowed list", parent, forKey)
	}
	if len(ar.NotIn) > 0 {
		em.emitStringSetCheck(tuVar, ar.NotIn, true, "any.not_in", "type URL must not be in forbidden list", parent, forKey)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitDurationRules(valVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s is not null)", valVar)
	em.tw.Line("{")
	em.tw.Indent()
	dVar := em.nextVar("_dur")
	em.tw.Linef("var %s = %s.ToDuration(%s);", dVar, rtFormats, valVar)
	if dr.Const != nil {
		cond := fmt.Sprintf("%s != %s", dVar, durationLit(*dr.Const))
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
		em.emitViolationIf(fmt.Sprintf("!%s.ContainsDuration(%s, %s)", rtFormats, dVar, arr),
			"duration.in", "duration must be in list", parent, forKey)
	}
	if len(dr.NotIn) > 0 {
		arr := em.hoistDurationArray("DUR_SET_", durationsToNanos(dr.NotIn))
		em.emitViolationIf(fmt.Sprintf("%s.ContainsDuration(%s, %s)", rtFormats, dVar, arr),
			"duration.not_in", "duration must not be in list", parent, forKey)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitDurationRange(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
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
	lowExpr := fmt.Sprintf("%s %s %s", dVar, lowOp, durationLit(lowVal))
	highExpr := fmt.Sprintf("%s %s %s", dVar, highOp, durationLit(highVal))
	if lowVal < highVal || (lowVal == highVal && lowInc && highInc) {
		em.emitRuleViolationIf(fmt.Sprintf("!(%s && %s)", lowExpr, highExpr), "duration."+suf, rpLeaf, "duration out of range", parent, forKey)

		return
	}
	em.emitRuleViolationIf(
		fmt.Sprintf("!(%s || %s)", lowExpr, highExpr),
		"duration."+suf+"_exclusive", rpLeaf, "duration must be outside range", parent, forKey,
	)
}

func (em *csEmitter) emitDurationSingleBounds(dVar string, dr *valir.DurationRules, parent *valir.FieldRules, forKey bool) {
	if dr.Lt != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s < %s)", dVar, durationLit(*dr.Lt)),
			"duration.lt", "duration must be less than bound", parent, forKey)
	}
	if dr.Lte != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s <= %s)", dVar, durationLit(*dr.Lte)),
			"duration.lte", "duration must be less than or equal to bound", parent, forKey)
	}
	if dr.Gt != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s > %s)", dVar, durationLit(*dr.Gt)),
			"duration.gt", "duration must be greater than bound", parent, forKey)
	}
	if dr.Gte != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s >= %s)", dVar, durationLit(*dr.Gte)),
			"duration.gte", "duration must be greater than or equal to bound", parent, forKey)
	}
}

func (em *csEmitter) emitTimestampRules(valVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s is not null)", valVar)
	em.tw.Line("{")
	em.tw.Indent()
	tVar := em.nextVar("_ts")
	em.tw.Linef("var %s = %s.ToInstant(%s);", tVar, rtFormats, valVar)
	if tr.Const != nil {
		em.emitViolationIf(fmt.Sprintf("%s != %s", tVar, instantLit(*tr.Const)),
			"timestamp.const", "timestamp must equal required value", parent, forKey)
	}
	if tr.LtNow {
		em.emitViolationIf(fmt.Sprintf("!(%s < st.Now())", tVar),
			"timestamp.lt_now", "timestamp must be before now", parent, forKey)
	}
	if tr.GtNow {
		em.emitViolationIf(fmt.Sprintf("!(%s > st.Now())", tVar),
			"timestamp.gt_now", "timestamp must be after now", parent, forKey)
	}
	if tr.Within != nil {
		cond := fmt.Sprintf("!%s.TimestampWithin(%s, st.Now(), %s)", rtFormats, tVar, durationLit(*tr.Within))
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

func (em *csEmitter) emitTimestampRange(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	lowVal, lowInc := timeBound(tr.Gt, tr.Gte)
	highVal, highInc := timeBound(tr.Lt, tr.Lte)
	lowOp, highOp := ">", "<"
	if lowInc {
		lowOp = ">="
	}
	if highInc {
		highOp = "<="
	}
	lowCheck := fmt.Sprintf("%s %s %s", tVar, lowOp, instantLit(lowVal))
	highCheck := fmt.Sprintf("%s %s %s", tVar, highOp, instantLit(highVal))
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

func (em *csEmitter) emitTimestampSingleBounds(tVar string, tr *valir.TimestampRules, parent *valir.FieldRules, forKey bool) {
	if tr.Lt != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s < %s)", tVar, instantLit(*tr.Lt)),
			"timestamp.lt", "timestamp must be before bound", parent, forKey)
	}
	if tr.Lte != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s <= %s)", tVar, instantLit(*tr.Lte)),
			"timestamp.lte", "timestamp must be at or before bound", parent, forKey)
	}
	if tr.Gt != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s > %s)", tVar, instantLit(*tr.Gt)),
			"timestamp.gt", "timestamp must be after bound", parent, forKey)
	}
	if tr.Gte != nil {
		em.emitViolationIf(fmt.Sprintf("!(%s >= %s)", tVar, instantLit(*tr.Gte)),
			"timestamp.gte", "timestamp must be at or after bound", parent, forKey)
	}
}

func (em *csEmitter) emitFieldMaskRules(valVar string, fmr *valir.FieldMaskRules, parent *valir.FieldRules, forKey bool) {
	em.tw.Linef("if (%s is not null)", valVar)
	em.tw.Line("{")
	em.tw.Indent()
	pVar := em.nextVar("_fmp")
	em.tw.Linef("var %s = %s.Paths;", pVar, valVar)
	if fmr.HasConst {
		arr := em.hoistStringArray("FM_CONST_", fmr.Const)
		cond := fmt.Sprintf("!%s.FieldMaskEqual(%s, %s)", rtFormats, pVar, arr)
		em.emitViolationIf(cond, "field_mask.const", "field mask paths do not match required paths", parent, forKey)
	}
	if len(fmr.In) > 0 {
		arr := em.hoistStringArray("FM_IN_", fmr.In)
		em.emitStringListLoop(pVar, func(elemVar string) {
			cond := fmt.Sprintf("!%s.FieldMaskMatchesAny(%s, %s)", rtFormats, elemVar, arr)
			em.emitViolationIf(cond, "field_mask.in", "field mask contains disallowed path", parent, forKey)
		})
	}
	if len(fmr.NotIn) > 0 {
		arr := em.hoistStringArray("FM_NOT_IN_", fmr.NotIn)
		em.emitStringListLoop(pVar, func(elemVar string) {
			cond := fmt.Sprintf("%s.FieldMaskMatchesAny(%s, %s)", rtFormats, elemVar, arr)
			em.emitViolationIf(cond, "field_mask.not_in", "field mask contains forbidden path", parent, forKey)
		})
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitStringListLoop(listVar string, body func(elemVar string)) {
	idxVar := em.nextVar("_pi")
	elemVar := em.nextVar("_p")
	em.tw.Linef("for (int %s = 0; %s < %s.Count; %s++)", idxVar, idxVar, listVar, idxVar)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("string %s = %s[%s];", elemVar, listVar, idxVar)
	body(elemVar)
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitRepeatedFieldValidation(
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
	em.tw.Linef("var %s = %s;", valVar, csharpFieldReadExpr(recv, fld.Descriptor))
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

func (em *csEmitter) emitRepeatedValidation(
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
	em.tw.Linef("for (int %s = 0; %s < %s.Count; %s++)", idxVar, idxVar, valVar, idxVar)
	em.tw.Line("{")
	em.tw.Indent()
	if fld.Kind == protoreflect.EnumKind {
		em.tw.Linef("int %s = (int)%s[%s];", itemVar, valVar, idxVar)
	} else {
		em.tw.Linef("var %s = %s[%s];", itemVar, valVar, idxVar)
	}
	em.tw.Linef("st.SetTopIndex((ulong)%s);", idxVar)
	em.emitRepeatedItemRules(itemVar, fld, itemsRules)
	if hasRepeatedMsg {
		em.emitSubMessageCall(itemVar, fld.Descriptor.Message())
	}
	em.tw.Line("if (st.Stop()) { break; }")
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Line("st.ClearTopSubscript();")
}

func (em *csEmitter) emitRepeatedBoundsAndUnique(
	valVar string,
	fld *valir.Field,
	rr *valir.RepeatedRules,
	parent *valir.FieldRules,
) {
	if rr == nil {
		return
	}
	if rr.MinItems != nil {
		em.emitViolationIf(
			fmt.Sprintf("(ulong)%s.Count < %s", valVar, formatUint64Lit(*rr.MinItems)),
			"repeated.min_items", fmt.Sprintf("value must contain at least %d item(s)", *rr.MinItems), parent, false,
		)
	}
	if rr.MaxItems != nil {
		em.emitViolationIf(
			fmt.Sprintf("(ulong)%s.Count > %s", valVar, formatUint64Lit(*rr.MaxItems)),
			"repeated.max_items", fmt.Sprintf("value must contain at most %d item(s)", *rr.MaxItems), parent, false,
		)
	}
	if !rr.Unique || isMsgOrGroup(fld.Kind) {
		return
	}
	fn := "UniqueList"
	switch fld.Kind {
	case protoreflect.FloatKind:
		fn = "UniqueFloats"
	case protoreflect.DoubleKind:
		fn = "UniqueDoubles"
	default:
	}
	em.emitViolationIf(
		fmt.Sprintf("!%s.%s(%s)", rtFormats, fn, valVar),
		"repeated.unique", "repeated value must contain unique items", parent, false,
	)
}

func (em *csEmitter) emitRepeatedItemRules(itemVar string, fld *valir.Field, itemsRules *valir.FieldRules) {
	if itemsRules == nil {
		return
	}
	em.withRulePrefix("repeated.items.", func() {
		if itemsRules.Required && isMsgOrGroup(fld.Kind) {
			em.emitElementRequiredGuard(itemVar, itemsRules)
		}
		if fld.IsWrapper {
			em.emitWrapperElemRules(itemVar, fld.Descriptor, fld.WrapperKind, itemsRules)

			return
		}
		if itemsRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(fld.Kind) {
			em.tw.Linef("if (%s)", csharpNonZeroExpr(itemVar, fld.Kind))
			em.tw.Line("{")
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

func (em *csEmitter) emitElementRequiredGuard(elemVar string, elemRules *valir.FieldRules) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, elemRules.Code, elemRules.RuleCodes, "required")
	msg := resolveMessage(elemRules, "required", "value is required")
	em.tw.Linef("if (%s is null)", elemVar)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef(
		`st.AddViolation("required", %s, %s, %s, false, %t);`,
		em.strLit(em.rulePathPrefix+"required"), em.strLit(code), em.strLit(msg), elemRules.Shadow,
	)
	em.tw.Line("if (st.Stop()) { break; }")
	em.tw.Line("continue;")
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitWrapperElemRules(
	elemVar string,
	fd protoreflect.FieldDescriptor,
	wKind protoreflect.Kind,
	elemRules *valir.FieldRules,
) {
	em.tw.Linef("if (%s is not null)", elemVar)
	em.tw.Line("{")
	em.tw.Indent()
	wVar := em.nextVar("_ew")
	if isValueTypeWrapper(wKind) {
		em.tw.Linef("%s %s = %s.Value;", csharpScalarTypeName(wKind), wVar, elemVar)
	} else {
		em.tw.Linef("%s %s = %s;", csharpScalarTypeName(wKind), wVar, elemVar)
	}
	if elemRules.Ignore == valir.IgnoreIfZeroValue {
		em.tw.Linef("if (%s)", csharpNonZeroExpr(wVar, wKind))
		em.tw.Line("{")
		em.tw.Indent()
		em.emitValueRules(wVar, fd, elemRules, false)
		em.emitFieldCELRules(wVar, fd, elemRules, false)
		em.tw.Dedent()
		em.tw.Line("}")
	} else {
		em.emitValueRules(wVar, fd, elemRules, false)
		em.emitFieldCELRules(wVar, fd, elemRules, false)
	}
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitMapFieldValidation(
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
	em.tw.Linef("var %s = %s;", valVar, csharpFieldReadExpr(recv, fld.Descriptor))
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

func (em *csEmitter) emitMapValidation(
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

	kvVar := em.nextVar("_kv")
	kVar := em.nextVar("_mk")
	vVar := em.nextVar("_mv")
	em.tw.Linef("foreach (var %s in %s)", kvVar, valVar)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("var %s = %s.Key;", kVar, kvVar)
	if plan.hasValChecks {
		if plan.valFD.Kind() == protoreflect.EnumKind {
			em.tw.Linef("int %s = (int)%s.Value;", vVar, kvVar)
		} else {
			em.tw.Linef("var %s = %s.Value;", vVar, kvVar)
		}
	}
	em.emitMapKeySubscript(kVar, plan.keyFD.Kind())
	if plan.hasKeyChecks {
		em.emitMapKeyChecks(kVar, plan.keyFD, plan.keyRules)
	}
	if plan.hasValChecks {
		em.emitMapValueChecks(vVar, plan.valFD, plan.valRules, rules, plan.noSparse, hasMapValMsg)
	}
	em.tw.Line("if (st.Stop()) { break; }")
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Line("st.ClearTopSubscript();")
}

func (em *csEmitter) emitMapPairBounds(valVar string, mr *valir.MapRules, parent *valir.FieldRules) {
	if mr == nil {
		return
	}
	if mr.MinPairs != nil {
		em.emitViolationIf(
			fmt.Sprintf("(ulong)%s.Count < %s", valVar, formatUint64Lit(*mr.MinPairs)),
			"map.min_pairs", fmt.Sprintf("map must contain at least %d pair(s)", *mr.MinPairs), parent, false,
		)
	}
	if mr.MaxPairs != nil {
		em.emitViolationIf(
			fmt.Sprintf("(ulong)%s.Count > %s", valVar, formatUint64Lit(*mr.MaxPairs)),
			"map.max_pairs", fmt.Sprintf("map must contain at most %d pair(s)", *mr.MaxPairs), parent, false,
		)
	}
}

func (em *csEmitter) emitMapKeySubscript(kVar string, keyKind protoreflect.Kind) {
	switch keyKind {
	case protoreflect.StringKind:
		em.tw.Linef("st.SetTopStringKey(%s);", kVar)
	case protoreflect.BoolKind:
		em.tw.Linef("st.SetTopBoolKey(%s);", kVar)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		em.tw.Linef("st.SetTopUintKey((ulong)%s);", kVar)
	default:
		em.tw.Linef("st.SetTopIntKey((long)%s);", kVar)
	}
}

func (em *csEmitter) emitMapKeyChecks(kVar string, keyFD protoreflect.FieldDescriptor, keyRules *valir.FieldRules) {
	em.withRulePrefix("map.keys.", func() {
		if keyRules.Ignore == valir.IgnoreIfZeroValue {
			em.tw.Linef("if (%s)", csharpNonZeroExpr(kVar, keyFD.Kind()))
			em.tw.Line("{")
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

func (em *csEmitter) emitMapValueChecks(
	vVar string,
	valFD protoreflect.FieldDescriptor,
	valRules, parent *valir.FieldRules,
	noSparse, hasMapValMsg bool,
) {
	if noSparse && isMsgOrGroup(valFD.Kind()) {
		em.emitViolationIf(vVar+" is null", "map.no_sparse", "map value must not be nil", parent, false)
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

func (em *csEmitter) emitMapValueRuleBody(vVar string, valFD protoreflect.FieldDescriptor, valRules *valir.FieldRules) {
	if valRules.Required && isMsgOrGroup(valFD.Kind()) {
		em.emitElementRequiredGuard(vVar, valRules)
	}
	if isWrapperMessage(valFD) {
		em.emitWrapperElemRules(vVar, valFD, wrapperInnerKind(valFD.Message()), valRules)

		return
	}
	if valRules.Ignore == valir.IgnoreIfZeroValue && !isMsgOrGroup(valFD.Kind()) {
		em.tw.Linef("if (%s)", csharpNonZeroExpr(vVar, valFD.Kind()))
		em.tw.Line("{")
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

func (em *csEmitter) emitViolationIf(cond, ruleID, defMsg string, rules *valir.FieldRules, forKey bool) {
	em.emitRuleViolationIf(cond, ruleID, ruleID, defMsg, rules, forKey)
}

func (em *csEmitter) emitRuleViolationIf(cond, ruleID, rulePathLeaf, defMsg string, rules *valir.FieldRules, forKey bool) {
	code, _ := valir.ResolveCode(em.irFile.CodePrefix, rules.Code, rules.RuleCodes, ruleID)
	msg := resolveMessage(rules, ruleID, defMsg)
	rp := em.rulePathPrefix + rulePathLeaf

	em.tw.Linef("if (%s)", cond)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		em.strLit(ruleID), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, rules.Shadow)
	em.tw.Dedent()
	em.tw.Line("}")
}

func durationLit(dur time.Duration) string {
	return fmt.Sprintf("%s.FromNanos(%s)", rtDuration, formatInt64Lit(int64(dur)))
}

func instantLit(ts time.Time) string {
	return fmt.Sprintf(
		"new %s(%s, %s)",
		rtInstant,
		formatInt64Lit(ts.Unix()),
		formatInt64Lit(int64(ts.Nanosecond())),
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

func formatNumericLits[T valir.NumericType](vals []T, flavor numFlavor) []string {
	lits := make([]string, len(vals))
	for idx, val := range vals {
		lits[idx] = formatNumericLit(val, flavor)
	}

	return lits
}

func formatNumericLit[T valir.NumericType](val T, flavor numFlavor) string {
	switch typed := any(val).(type) {
	case float32:
		return formatFloat32Lit(typed)
	case float64:
		return formatFloat64Lit(typed)
	case int32:
		return formatInt32Lit(typed)
	case int64:
		return formatInt64Lit(typed)
	case uint32:
		return formatUint32Lit(typed)
	case uint64:
		return formatUint64Lit(typed)
	default:
		_ = flavor

		return fmt.Sprint(val)
	}
}

func formatFloat32Lit(val float32) string {
	f64 := float64(val)
	switch {
	case math.IsNaN(f64):
		return "float.NaN"
	case math.IsInf(f64, 1):
		return "float.PositiveInfinity"
	case math.IsInf(f64, -1):
		return "float.NegativeInfinity"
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
		return "double.NaN"
	case math.IsInf(val, 1):
		return "double.PositiveInfinity"
	case math.IsInf(val, -1):
		return "double.NegativeInfinity"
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
