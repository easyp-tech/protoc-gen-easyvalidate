package jvm

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	celArityOne   = 1
	celArityTwo   = 2
	celArityThree = 3
)

type celContext struct {
	thisVar string
	thisMsg protoreflect.MessageDescriptor
	thisFD  protoreflect.FieldDescriptor
}

func (em *jvmEmitter) emitCELCheck(
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
	cr *valir.CELRule,
	forKey bool,
) {
	code := cr.Code
	if code == "" {
		code, _ = valir.ResolveCode(em.irFile.CodePrefix, "", nil, cr.ID)
	}
	rp := cr.RulePathSpec
	if rp != "" {
		rp = em.rulePathPrefix + rp
	}
	cctx := celContext{thisVar: thisVar, thisMsg: thisMsg, thisFD: thisFD}
	exprStr := em.emitExpr(cr.Compiled, cctx)
	if cr.Compiled.Type().Kind == valir.ExprKindString {
		msgVar := em.nextVar("_celMsg")
		em.declVar("String", msgVar, exprStr)
		em.tw.Linef("if (!%s.isEmpty()) {", msgVar)
		em.tw.Indent()
		em.tw.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) {",
			em.strLit(cr.ID), em.strLit(rp), em.strLit(code), msgVar, forKey, cr.Shadow)
		em.tw.Indent()
		em.emitReturn()
		em.tw.Dedent()
		em.tw.Line("}")
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	msg := cr.Message
	if msg == "" {
		msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
	}
	em.tw.Linef("if (!(%s)) {", exprStr)
	em.tw.Indent()
	em.tw.Linef("if (st.addViolation(%s, %s, %s, %s, %t, %t)) {",
		em.strLit(cr.ID), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, cr.Shadow)
	em.tw.Indent()
	em.emitReturn()
	em.tw.Dedent()
	em.tw.Line("}")
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *jvmEmitter) emitExpr(expr valir.Expr, cctx celContext) string {
	switch node := expr.(type) {
	case *valir.LiteralExpr:
		return em.emitLiteralExpr(node)
	case *valir.IdentExpr:
		return em.emitIdentExpr(node, cctx)
	case *valir.SelectExpr:
		return em.emitSelectExpr(node, cctx)
	case *valir.IndexExpr:
		return em.emitIndexExpr(node, cctx)
	case *valir.ListExpr:
		return em.emitListExpr(node, cctx)
	case *valir.MapExpr:
		return em.emitMapExpr(node, cctx)
	default:
		return em.emitCompoundExpr(expr, cctx)
	}
}

func (em *jvmEmitter) emitCompoundExpr(expr valir.Expr, cctx celContext) string {
	switch node := expr.(type) {
	case *valir.UnaryExpr:
		return em.emitUnaryExpr(node, cctx)
	case *valir.BinaryExpr:
		return em.emitBinaryExpr(node, cctx)
	case *valir.TernaryExpr:
		return em.emitTernaryExpr(node, cctx)
	case *valir.CallExpr:
		return em.emitCallExpr(node, cctx)
	case *valir.ComprehensionExpr:
		return em.emitComprehensionExpr(node, cctx)
	default:
		return jvmFalseLit
	}
}

func (em *jvmEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		if node.BoolVal {
			return "true"
		}

		return jvmFalseLit
	case valir.ExprKindInt64:
		return formatLongLit(node.IntVal, em.isKotlin)
	case valir.ExprKindUint64:
		return formatLongLit(uint64ToInt64Bits(node.UintVal), em.isKotlin)
	case valir.ExprKindFloat64:
		return formatFloat64Lit(node.FloatVal)
	case valir.ExprKindString:
		return em.strLit(node.StringVal)
	default:
		return em.emitComplexLiteralExpr(node)
	}
}

func (em *jvmEmitter) emitComplexLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBytes:
		return em.bytesExpr(node.BytesVal)
	case valir.ExprKindDuration:
		return em.durationLit(node.DurationVal)
	case valir.ExprKindTimestamp:
		return em.instantLit(node.TimestampVal)
	default:
		return jvmNullLit
	}
}

func (em *jvmEmitter) emitIdentExpr(node *valir.IdentExpr, cctx celContext) string {
	switch node.Name {
	case "this":
		return em.coerceThisToCEL(cctx.thisVar, cctx.thisFD, node.ValType)
	case "now":
		return "st.now()"
	default:
		return em.coerceLoopVarToCEL("_cel_"+node.Name, node.ValType)
	}
}

func (em *jvmEmitter) coerceThisToCEL(varName string, fd protoreflect.FieldDescriptor, targetType valir.ExprType) string {
	switch targetType.Kind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s.toInstant(%s)", rtFormats, varName)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s.toDuration(%s)", rtFormats, varName)
	default:
		return em.coerceNumericThisToCEL(varName, fd, targetType.Kind)
	}
}

func (em *jvmEmitter) coerceNumericThisToCEL(
	varName string,
	fd protoreflect.FieldDescriptor,
	kind valir.ExprKind,
) string {
	if fd == nil {
		return varName
	}
	switch kind {
	case valir.ExprKindInt64:
		if is32BitSignedOrEnum(fd) {
			return em.toLongExpr(varName)
		}
	case valir.ExprKindUint64:
		if is32BitUnsigned(fd) {
			return em.toUnsignedLongFromIntExpr(varName)
		}
	case valir.ExprKindFloat64:
		if isFloat32Field(fd) {
			return em.toDoubleExpr(varName)
		}
	default:
	}

	return varName
}

func (em *jvmEmitter) coerceLoopVarToCEL(varName string, targetType valir.ExprType) string {
	switch targetType.Kind {
	case valir.ExprKindBool:
		return fmt.Sprintf("%s.toBool(%s)", rtFormats, varName)
	case valir.ExprKindInt64:
		return fmt.Sprintf("%s.toInt64(%s)", rtFormats, varName)
	case valir.ExprKindUint64:
		return fmt.Sprintf("%s.toUint64(%s)", rtFormats, varName)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("%s.toDouble(%s)", rtFormats, varName)
	case valir.ExprKindString:
		return fmt.Sprintf("%s.toStringVal(%s)", rtFormats, varName)
	case valir.ExprKindBytes:
		return fmt.Sprintf("%s.toBytesVal(%s)", rtFormats, varName)
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s.toInstant(%s)", rtFormats, varName)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s.toDuration(%s)", rtFormats, varName)
	default:
		return varName
	}
}

func (em *jvmEmitter) emitSelectExpr(node *valir.SelectExpr, cctx celContext) string {
	opCode := em.emitExpr(node.Operand, cctx)
	md := em.descIndex[node.Operand.Type().MessageName]
	var fd protoreflect.FieldDescriptor
	if md != nil {
		fd = md.Fields().ByName(protoreflect.Name(node.FieldName))
	}
	if fd == nil {
		camel := protoCamelCase(node.FieldName)
		if node.TestOnly {
			return fmt.Sprintf("(%s != null && %s.has%s())", opCode, opCode, camel)
		}

		return fmt.Sprintf("%s.get%s()", opCode, camel)
	}
	if node.TestOnly {
		return fmt.Sprintf("(%s != null && %s)", opCode, javaHasFieldExpr(opCode, fd))
	}
	rawRead := javaFieldReadExpr(opCode, fd)
	if converted, ok := em.emitWellKnownSelectRead(rawRead, fd); ok {
		return converted
	}

	return em.coerceFieldReadToCEL(rawRead, fd)
}

func isSingularMessageField(fd protoreflect.FieldDescriptor) bool {
	return !fd.IsList() && !fd.IsMap() && isMsgOrGroup(fd.Kind()) && fd.Message() != nil
}

func (em *jvmEmitter) emitWellKnownSelectRead(rawRead string, fd protoreflect.FieldDescriptor) (string, bool) {
	if !isSingularMessageField(fd) {
		return "", false
	}
	fullName := string(fd.Message().FullName())
	directWrappers := map[string]bool{
		"google.protobuf.BoolValue":   true,
		"google.protobuf.StringValue": true,
		"google.protobuf.BytesValue":  true,
		"google.protobuf.Int64Value":  true,
		"google.protobuf.UInt64Value": true,
		"google.protobuf.DoubleValue": true,
	}
	if directWrappers[fullName] {
		return rawRead + ".getValue()", true
	}
	switch fullName {
	case "google.protobuf.Timestamp":
		return fmt.Sprintf("%s.toInstant(%s)", rtFormats, rawRead), true
	case "google.protobuf.Duration":
		return fmt.Sprintf("%s.toDuration(%s)", rtFormats, rawRead), true
	case wktInt32Value:
		return em.toLongExpr(rawRead + ".getValue()"), true
	case wktUInt32Value:
		return em.toUnsignedLongFromIntExpr(rawRead + ".getValue()"), true
	case wktFloatValue:
		return em.toDoubleExpr(rawRead + ".getValue()"), true
	default:
		return "", false
	}
}

func (em *jvmEmitter) coerceFieldReadToCEL(rawRead string, fd protoreflect.FieldDescriptor) string {
	if fd.IsList() || fd.IsMap() {
		return rawRead
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.EnumKind:
		return em.toLongExpr(rawRead)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return em.toUnsignedLongFromIntExpr(rawRead)
	case protoreflect.FloatKind:
		return em.toDoubleExpr(rawRead)
	default:
		return rawRead
	}
}

func (em *jvmEmitter) emitIndexExpr(node *valir.IndexExpr, cctx celContext) string {
	opCode := em.emitExpr(node.Operand, cctx)
	idxCode := em.emitExpr(node.Index, cctx)
	var raw string
	if node.Operand.Type().Kind == valir.ExprKindMap {
		if node.Index.Type().Kind == valir.ExprKindUint64 {
			raw = fmt.Sprintf("%s.celMapGetUint(%s, %s)", rtFormats, opCode, idxCode)
		} else {
			raw = fmt.Sprintf("%s.celMapGet(%s, %s)", rtFormats, opCode, idxCode)
		}
	} else {
		raw = fmt.Sprintf("%s.celListGet(%s, %s)", rtFormats, opCode, idxCode)
	}

	return em.coerceLoopVarToCEL(raw, node.ValType)
}

func (em *jvmEmitter) emitUnaryExpr(node *valir.UnaryExpr, cctx celContext) string {
	opCode := em.emitExpr(node.Operand, cctx)
	if node.Op == valir.UnaryNot {
		return fmt.Sprintf("!(%s)", opCode)
	}
	if node.Operand.Type().Kind == valir.ExprKindDuration {
		return fmt.Sprintf("(%s).negated()", opCode)
	}

	return fmt.Sprintf("-(%s)", opCode)
}

func (em *jvmEmitter) emitTernaryExpr(node *valir.TernaryExpr, cctx celContext) string {
	cond := em.emitExpr(node.Cond, cctx)
	tb := em.emitExpr(node.TrueBranch, cctx)
	fb := em.emitExpr(node.FalseBranch, cctx)
	if em.isKotlin {
		return fmt.Sprintf("(if (%s) (%s) else (%s))", cond, tb, fb)
	}

	return fmt.Sprintf("((%s) ? (%s) : (%s))", cond, tb, fb)
}

func (em *jvmEmitter) emitListExpr(node *valir.ListExpr, cctx celContext) string {
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		parts[idx] = em.emitExpr(el, cctx)
	}
	if em.isKotlin {
		if len(parts) == 0 {
			return "emptyList<Any>()"
		}

		return fmt.Sprintf("listOf(%s)", strings.Join(parts, ", "))
	}
	if len(parts) == 0 {
		return javaList + ".of()"
	}

	return fmt.Sprintf("%s.asList(%s)", javaArrays, strings.Join(parts, ", "))
}

func (em *jvmEmitter) emitMapExpr(node *valir.MapExpr, cctx celContext) string {
	if len(node.Entries) == 0 {
		if em.isKotlin {
			return "emptyMap<Any, Any>()"
		}

		return javaMap + ".of()"
	}
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		kExpr := em.emitExpr(ent.Key, cctx)
		vExpr := em.emitExpr(ent.Value, cctx)
		if em.isKotlin {
			parts[idx] = fmt.Sprintf("(%s) to (%s)", kExpr, vExpr)
		} else {
			parts[idx] = fmt.Sprintf("%s.entry(%s, %s)", javaMap, kExpr, vExpr)
		}
	}
	if em.isKotlin {
		return fmt.Sprintf("mapOf(%s)", strings.Join(parts, ", "))
	}

	return fmt.Sprintf("%s.ofEntries(%s)", javaMap, strings.Join(parts, ", "))
}

func (em *jvmEmitter) emitBinaryExpr(node *valir.BinaryExpr, cctx celContext) string {
	left := em.emitExpr(node.Left, cctx)
	right := em.emitExpr(node.Right, cctx)
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind

	if out, ok := emitTemporalBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out
	}
	if out, ok := em.emitSpecialKindBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out
	}
	if out, ok := em.emitInBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out
	}
	if out, ok := em.emitArithmeticBinaryExpr(node.Op, lk, left, right); ok {
		return out
	}

	return emitStandardBinaryExpr(node.Op, left, right)
}

func emitTemporalBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	if lk == valir.ExprKindTimestamp && rk == valir.ExprKindTimestamp {
		return emitTimestampBinaryOp(op, left, right)
	}
	if lk == valir.ExprKindTimestamp && rk == valir.ExprKindDuration {
		return emitTimestampDurationOp(op, left, right)
	}
	if lk == valir.ExprKindDuration && rk == valir.ExprKindTimestamp && op == valir.BinaryAdd {
		return fmt.Sprintf("(%s).plus(%s)", right, left), true
	}
	if lk == valir.ExprKindDuration && rk == valir.ExprKindDuration {
		return emitDurationBinaryOp(op, left, right)
	}

	return "", false
}

func emitTimestampBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("(%s).equals(%s)", left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!(%s).equals(%s)", left, right), true
	case valir.BinaryLt:
		return fmt.Sprintf("(%s).isBefore(%s)", left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("!(%s).isAfter(%s)", left, right), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s).isAfter(%s)", left, right), true
	case valir.BinaryGte:
		return fmt.Sprintf("!(%s).isBefore(%s)", left, right), true
	case valir.BinarySub:
		// Duration.between(start, end) computes end - start, so left - right is between(right, left).
		return fmt.Sprintf("%s.between(%s, %s)", javaDuration, right, left), true
	default:
		return "", false
	}
}

func emitTimestampDurationOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryAdd:
		return fmt.Sprintf("(%s).plus(%s)", left, right), true
	case valir.BinarySub:
		return fmt.Sprintf("(%s).minus(%s)", left, right), true
	default:
		return "", false
	}
}

func emitDurationBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("(%s).equals(%s)", left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!(%s).equals(%s)", left, right), true
	case valir.BinaryLt:
		return fmt.Sprintf("((%s).compareTo(%s) < 0)", left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("((%s).compareTo(%s) <= 0)", left, right), true
	case valir.BinaryGt:
		return fmt.Sprintf("((%s).compareTo(%s) > 0)", left, right), true
	case valir.BinaryGte:
		return fmt.Sprintf("((%s).compareTo(%s) >= 0)", left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("(%s).plus(%s)", left, right), true
	case valir.BinarySub:
		return fmt.Sprintf("(%s).minus(%s)", left, right), true
	default:
		return "", false
	}
}

func isMsgOrNullKind(kind valir.ExprKind) bool {
	return kind == valir.ExprKindMessage || kind == valir.ExprKindNull
}

func (em *jvmEmitter) emitSpecialKindBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	if isMsgOrNullKind(lk) || isMsgOrNullKind(rk) {
		return emitObjectEqOp(op, left, right)
	}
	if lk != rk {
		return "", false
	}
	switch lk {
	case valir.ExprKindString:
		return emitStringBinaryOp(op, left, right)
	case valir.ExprKindBytes:
		return emitBytesBinaryOp(op, left, right)
	case valir.ExprKindList:
		return emitListBinaryOp(op, left, right)
	case valir.ExprKindMap:
		return emitMapBinaryOp(op, left, right)
	case valir.ExprKindUint64:
		return em.emitUint64BinaryOp(op, left, right)
	default:
		return "", false
	}
}

func emitStringBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.equals(%s, %s)", javaObjects, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.equals(%s, %s)", javaObjects, left, right), true
	case valir.BinaryLt:
		return fmt.Sprintf("(%s.celStringCompare(%s, %s) < 0)", rtFormats, left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("(%s.celStringCompare(%s, %s) <= 0)", rtFormats, left, right), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s.celStringCompare(%s, %s) > 0)", rtFormats, left, right), true
	case valir.BinaryGte:
		return fmt.Sprintf("(%s.celStringCompare(%s, %s) >= 0)", rtFormats, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("((%s) + (%s))", left, right), true
	default:
		return "", false
	}
}

func emitBytesBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.equals(%s, %s)", javaObjects, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.equals(%s, %s)", javaObjects, left, right), true
	case valir.BinaryLt:
		return fmt.Sprintf("(%s.bytesCompare(%s, %s) < 0)", rtFormats, left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("(%s.bytesCompare(%s, %s) <= 0)", rtFormats, left, right), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s.bytesCompare(%s, %s) > 0)", rtFormats, left, right), true
	case valir.BinaryGte:
		return fmt.Sprintf("(%s.bytesCompare(%s, %s) >= 0)", rtFormats, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("(%s).concat(%s)", left, right), true
	default:
		return "", false
	}
}

func emitListBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.celEquals(%s, %s)", rtFormats, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.celEquals(%s, %s)", rtFormats, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("%s.celListConcat(%s, %s)", rtFormats, left, right), true
	default:
		return "", false
	}
}

func emitMapBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.celEquals(%s, %s)", rtFormats, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.celEquals(%s, %s)", rtFormats, left, right), true
	default:
		return "", false
	}
}

func emitObjectEqOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.equals(%s, %s)", javaObjects, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.equals(%s, %s)", javaObjects, left, right), true
	default:
		return "", false
	}
}

func (em *jvmEmitter) emitUint64BinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryLt:
		return fmt.Sprintf("(%s < 0)", em.compareUnsignedLongExpr(left, right)), true
	case valir.BinaryLte:
		return fmt.Sprintf("(%s <= 0)", em.compareUnsignedLongExpr(left, right)), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s > 0)", em.compareUnsignedLongExpr(left, right)), true
	case valir.BinaryGte:
		return fmt.Sprintf("(%s >= 0)", em.compareUnsignedLongExpr(left, right)), true
	case valir.BinaryDiv:
		return fmt.Sprintf("%s.celDivUnsigned(%s, %s)", rtFormats, left, right), true
	case valir.BinaryMod:
		return fmt.Sprintf("%s.celModUnsigned(%s, %s)", rtFormats, left, right), true
	default:
		return "", false
	}
}

func (em *jvmEmitter) emitInBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	if op != valir.BinaryIn {
		return "", false
	}
	if rk == valir.ExprKindMap {
		if lk == valir.ExprKindUint64 {
			return fmt.Sprintf("%s.celInMapUint(%s, %s)", rtFormats, left, right), true
		}

		return fmt.Sprintf("%s.celInMap(%s, %s)", rtFormats, left, right), true
	}
	if rk == valir.ExprKindList {
		if lk == valir.ExprKindUint64 {
			return fmt.Sprintf("%s.celInListUint(%s, %s)", rtFormats, left, right), true
		}

		return fmt.Sprintf("%s.celInList(%s, %s)", rtFormats, left, right), true
	}

	return "", false
}

func (em *jvmEmitter) emitArithmeticBinaryExpr(op valir.BinaryOp, lk valir.ExprKind, left, right string) (string, bool) {
	if lk != valir.ExprKindInt64 {
		return "", false
	}
	switch op {
	case valir.BinaryDiv:
		return fmt.Sprintf("%s.celDiv(%s, %s)", rtFormats, left, right), true
	case valir.BinaryMod:
		return fmt.Sprintf("%s.celMod(%s, %s)", rtFormats, left, right), true
	default:
		return "", false
	}
}

func emitStandardBinaryExpr(op valir.BinaryOp, left, right string) string {
	opMap := map[valir.BinaryOp]string{
		valir.BinaryAnd: "&&",
		valir.BinaryOr:  "||",
		valir.BinaryEq:  "==",
		valir.BinaryNeq: "!=",
		valir.BinaryLt:  "<",
		valir.BinaryLte: "<=",
		valir.BinaryGt:  ">",
		valir.BinaryGte: ">=",
		valir.BinaryAdd: "+",
		valir.BinarySub: "-",
		valir.BinaryMul: "*",
		valir.BinaryDiv: "/",
		valir.BinaryMod: "%",
	}

	return fmt.Sprintf("((%s) %s (%s))", left, opMap[op], right)
}

func (em *jvmEmitter) emitCallExpr(node *valir.CallExpr, cctx celContext) string {
	var target string
	var targetKind valir.ExprKind
	if node.Target != nil {
		target = em.emitExpr(node.Target, cctx)
		targetKind = node.Target.Type().Kind
	}
	args := make([]string, len(node.Args))
	for idx, arg := range node.Args {
		args[idx] = em.emitExpr(arg, cctx)
	}

	if out, ok := em.emitStringCall(node, target, targetKind, args, cctx); ok {
		return out
	}
	if out, ok := em.emitValidatorCall(node, target, args); ok {
		return out
	}
	if out, ok := em.emitCastCall(node, args); ok {
		return out
	}
	if out, ok := em.emitTemporalCall(node, target, targetKind, args); ok {
		return out
	}

	return "false"
}

func (em *jvmEmitter) emitStringCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
	cctx celContext,
) (string, bool) {
	if out, ok := em.emitBasicStringCall(node.Function, target, args); ok {
		return out, true
	}
	if out, ok := em.emitExtendedStringCall(node, target, args); ok {
		return out, true
	}
	switch node.Function {
	case "size":
		return em.emitSizeCall(node, target, targetKind, args), true
	case "matches":
		subj := target
		if subj == "" && len(args) >= celArityOne {
			subj = args[0]
		}
		reField := em.useRegex(node.RegexAssetID)

		return fmt.Sprintf("%s.matcher(%s).find()", reField, subj), true
	case "format":
		return em.emitCELFormatCall(node, target, cctx), true
	default:
		return "", false
	}
}

func (em *jvmEmitter) emitSizeCall(_ *valir.CallExpr, target string, _ valir.ExprKind, args []string) string {
	val := target
	if val == "" && len(args) == celArityOne {
		val = args[0]
	}

	return fmt.Sprintf("%s.celSize(%s)", rtFormats, val)
}

func (em *jvmEmitter) emitBasicStringCall(fn, target string, args []string) (string, bool) {
	switch fn {
	case "contains":
		return fmt.Sprintf("(%s).contains(%s)", target, args[0]), true
	case "startsWith":
		return fmt.Sprintf("(%s).startsWith(%s)", target, args[0]), true
	case "endsWith":
		return fmt.Sprintf("(%s).endsWith(%s)", target, args[0]), true
	case "lowerAscii":
		return fmt.Sprintf("%s.celLowerAscii(%s)", rtFormats, target), true
	case "upperAscii":
		return fmt.Sprintf("%s.celUpperAscii(%s)", rtFormats, target), true
	case "trim":
		return fmt.Sprintf("%s.celTrim(%s)", rtFormats, target), true
	case "reverse":
		return fmt.Sprintf("%s.celReverse(%s)", rtFormats, target), true
	default:
		return "", false
	}
}

func (em *jvmEmitter) emitExtendedStringCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	oneOrTwoArgFns := map[string]string{
		"split":       "celSplit",
		"indexOf":     "celIndexOf",
		"lastIndexOf": "celLastIndexOf",
		"substring":   "celSubstring",
	}
	if helper, ok := oneOrTwoArgFns[node.Function]; ok {
		if len(args) == celArityTwo {
			return fmt.Sprintf("%s.%s(%s, %s, %s)", rtFormats, helper, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s.%s(%s, %s)", rtFormats, helper, target, args[0]), true
	}
	switch node.Function {
	case "replace":
		if len(args) == celArityThree {
			return fmt.Sprintf("%s.celReplace(%s, %s, %s, %s)", rtFormats, target, args[0], args[1], args[2]), true
		}

		return fmt.Sprintf("%s.celReplace(%s, %s, %s)", rtFormats, target, args[0], args[1]), true
	case "charAt":
		return fmt.Sprintf("%s.celCharAt(%s, %s)", rtFormats, target, args[0]), true
	case "join":
		sep := `""`
		if len(args) == celArityOne {
			sep = args[0]
		}

		return fmt.Sprintf("%s.celJoin(%s, %s)", rtFormats, target, sep), true
	default:
		return "", false
	}
}

func (em *jvmEmitter) emitCELFormatCall(node *valir.CallExpr, target string, cctx celContext) string {
	if len(node.Args) == celArityOne {
		if le, ok := node.Args[0].(*valir.ListExpr); ok {
			fArgs := make([]string, 0, len(le.Elems)+1)
			fArgs = append(fArgs, target)
			for _, el := range le.Elems {
				elExpr := em.emitExpr(el, cctx)
				if el.Type().Kind == valir.ExprKindUint64 {
					elExpr = fmt.Sprintf("%s.unsigned(%s)", rtFormats, elExpr)
				}
				fArgs = append(fArgs, elExpr)
			}

			return fmt.Sprintf("%s.celFormat(%s)", rtFormats, strings.Join(fArgs, ", "))
		}
	}

	return fmt.Sprintf("%s.celFormat(%s)", rtFormats, target)
}

func (em *jvmEmitter) emitValidatorCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	directUnary := map[string]bool{
		"isEmail":    true,
		"isHostname": true,
		"isUri":      true,
		"isUriRef":   true,
	}
	if directUnary[node.Function] {
		return fmt.Sprintf("%s.%s(%s)", rtFormats, node.Function, target), true
	}
	switch node.Function {
	case "unique":
		return fmt.Sprintf("%s.uniqueList(%s)", rtFormats, target), true
	case "isIp":
		if len(args) == celArityOne {
			return fmt.Sprintf("%s.isIpVersion(%s, %s)", rtFormats, target, args[0]), true
		}

		return fmt.Sprintf("%s.isIp(%s)", rtFormats, target), true
	case "isIpPrefix":
		return emitIsIPPrefixCall(node, target, args), true
	case "isHostAndPort":
		return fmt.Sprintf("%s.isHostAndPort(%s, %s)", rtFormats, target, args[0]), true
	case "isNan":
		return fmt.Sprintf("java.lang.Double.isNaN(%s)", target), true
	case "isInf":
		return emitIsInfCall(target, args), true
	default:
		return "", false
	}
}

func emitIsInfCall(target string, args []string) string {
	sign := "0L"
	if len(args) == celArityOne {
		sign = args[0]
	}

	return fmt.Sprintf("%s.isInf(%s, %s)", rtFormats, target, sign)
}

func emitIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := "0L", jvmFalseLit
	switch len(args) {
	case celArityOne:
		if node.Args[0].Type().Kind == valir.ExprKindBool {
			strict = args[0]
		} else {
			ver = args[0]
		}
	case celArityTwo:
		ver, strict = args[0], args[1]
	}

	return fmt.Sprintf("%s.isIpPrefixCheck(%s, %s, %s)", rtFormats, target, ver, strict)
}

func (em *jvmEmitter) emitCastCall(node *valir.CallExpr, args []string) (string, bool) {
	if len(args) != celArityOne {
		return "", false
	}
	argKind := node.Args[0].Type().Kind
	simpleCasts := map[string]string{
		"int":       "toInt64",
		"uint":      "toUint64",
		"bool":      "toBool",
		"bytes":     "stringToBytes",
		"duration":  "parseCelDuration",
		"timestamp": "parseCelTimestamp",
	}
	if helper, ok := simpleCasts[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s)", rtFormats, helper, args[0]), true
	}
	switch node.Function {
	case "double":
		if argKind == valir.ExprKindUint64 {
			return fmt.Sprintf("%s.uint64ToDouble(%s)", rtFormats, args[0]), true
		}

		return fmt.Sprintf("%s.toDouble(%s)", rtFormats, args[0]), true
	case "string":
		return emitStringCastCall(argKind, args[0]), true
	default:
		return "", false
	}
}

func emitStringCastCall(argKind valir.ExprKind, argExpr string) string {
	switch argKind {
	case valir.ExprKindBytes:
		return fmt.Sprintf("%s.bytesToString(%s)", rtFormats, argExpr)
	case valir.ExprKindUint64:
		return fmt.Sprintf("java.lang.Long.toUnsignedString(%s)", argExpr)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s.formatCelDuration(%s)", rtFormats, argExpr)
	default:
		return fmt.Sprintf("String.valueOf(%s)", argExpr)
	}
}

func (em *jvmEmitter) emitTemporalCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) (string, bool) {
	tz := jvmNullLit
	if len(args) == celArityOne {
		tz = args[0]
	}
	if targetKind == valir.ExprKindDuration {
		return emitDurationAccessorCall(node.Function, target)
	}
	tsMethods := map[string]string{
		"getSeconds":      "timestampGetSeconds",
		"getMilliseconds": "timestampGetMilliseconds",
		"getMinutes":      "timestampGetMinutes",
		"getHours":        "timestampGetHours",
		"getFullYear":     "timestampGetFullYear",
		"getMonth":        "timestampGetMonth",
		"getDate":         "timestampGetDate",
		"getDayOfWeek":    "timestampGetDayOfWeek",
	}
	if helper, ok := tsMethods[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s, %s)", rtFormats, helper, target, tz), true
	}

	return "", false
}

func emitDurationAccessorCall(fn, target string) (string, bool) {
	durMethods := map[string]string{
		"getSeconds":      "durationGetSeconds",
		"getMilliseconds": "durationGetMilliseconds",
		"getMinutes":      "durationGetMinutes",
		"getHours":        "durationGetHours",
	}
	if helper, ok := durMethods[fn]; ok {
		return fmt.Sprintf("%s.%s(%s)", rtFormats, helper, target), true
	}

	return "", false
}

func (em *jvmEmitter) emitComprehensionExpr(node *valir.ComprehensionExpr, cctx celContext) string {
	iterCode := em.emitExpr(node.IterRange, cctx)
	loopVar := "_cel_" + node.IterVar
	isMap := node.IterRange.Type().Kind == valir.ExprKindMap
	suffix := ""
	if isMap {
		suffix = "Keys"
	}

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := em.emitExpr(node.Predicate, cctx)

		return em.emitLambdaCall("celAll"+suffix, iterCode, loopVar, pred)
	case valir.ComprehensionExists:
		pred := em.emitExpr(node.Predicate, cctx)

		return em.emitLambdaCall("celExists"+suffix, iterCode, loopVar, pred)
	case valir.ComprehensionExistsOne:
		pred := em.emitExpr(node.Predicate, cctx)

		return em.emitLambdaCall("celExistsOne"+suffix, iterCode, loopVar, pred)
	case valir.ComprehensionFilter:
		pred := em.emitExpr(node.Predicate, cctx)

		return em.emitLambdaCall("celFilter"+suffix, iterCode, loopVar, pred)
	case valir.ComprehensionMap:
		tr := em.emitExpr(node.Transform, cctx)
		if node.Predicate != nil {
			pred := em.emitExpr(node.Predicate, cctx)

			return em.emitDualLambdaCall("celFilterMap"+suffix, iterCode, loopVar, pred, tr)
		}

		return em.emitLambdaCall("celMap"+suffix, iterCode, loopVar, tr)
	default:
		return jvmFalseLit
	}
}

func (em *jvmEmitter) emitLambdaCall(helper, iterCode, loopVar, bodyExpr string) string {
	if em.isKotlin {
		return fmt.Sprintf("%s.%s(%s) { %s -> %s }", rtFormats, helper, iterCode, loopVar, bodyExpr)
	}

	return fmt.Sprintf("%s.%s(%s, %s -> %s)", rtFormats, helper, iterCode, loopVar, bodyExpr)
}

func (em *jvmEmitter) emitDualLambdaCall(helper, iterCode, loopVar, predExpr, trExpr string) string {
	if em.isKotlin {
		return fmt.Sprintf("%s.%s(%s, { %s -> %s }, { %s -> %s })", rtFormats, helper, iterCode, loopVar, predExpr, loopVar, trExpr)
	}

	return fmt.Sprintf("%s.%s(%s, %s -> %s, %s -> %s)", rtFormats, helper, iterCode, loopVar, predExpr, loopVar, trExpr)
}

func (em *jvmEmitter) toDoubleExpr(expr string) string {
	if em.isKotlin {
		return "(" + expr + ").toDouble()"
	}

	return "(double) (" + expr + ")"
}

func is32BitSignedOrEnum(fd protoreflect.FieldDescriptor) bool {
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		return string(fd.Message().FullName()) == wktInt32Value
	}

	return fd.Kind() == protoreflect.Int32Kind || fd.Kind() == protoreflect.Sint32Kind ||
		fd.Kind() == protoreflect.Sfixed32Kind || fd.Kind() == protoreflect.EnumKind
}

func is32BitUnsigned(fd protoreflect.FieldDescriptor) bool {
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		return string(fd.Message().FullName()) == wktUInt32Value
	}

	return fd.Kind() == protoreflect.Uint32Kind || fd.Kind() == protoreflect.Fixed32Kind
}

func isFloat32Field(fd protoreflect.FieldDescriptor) bool {
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		return string(fd.Message().FullName()) == wktFloatValue
	}

	return fd.Kind() == protoreflect.FloatKind
}
