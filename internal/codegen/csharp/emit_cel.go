package csharp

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

func (em *csEmitter) emitCELCheck(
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
		em.tw.Linef("string %s = %s;", msgVar, exprStr)
		em.tw.Linef("if (%s.Length != 0)", msgVar)
		em.tw.Line("{")
		em.tw.Indent()
		em.tw.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
			em.strLit(cr.ID), em.strLit(rp), em.strLit(code), msgVar, forKey, cr.Shadow)
		em.tw.Dedent()
		em.tw.Line("}")

		return
	}
	msg := cr.Message
	if msg == "" {
		msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
	}
	em.tw.Linef("if (!(%s))", exprStr)
	em.tw.Line("{")
	em.tw.Indent()
	em.tw.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		em.strLit(cr.ID), em.strLit(rp), em.strLit(code), em.strLit(msg), forKey, cr.Shadow)
	em.tw.Dedent()
	em.tw.Line("}")
}

func (em *csEmitter) emitExpr(expr valir.Expr, cctx celContext) string {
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

func (em *csEmitter) emitCompoundExpr(expr valir.Expr, cctx celContext) string {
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
		return csFalseLit
	}
}

func (em *csEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		if node.BoolVal {
			return csTrueLit
		}

		return csFalseLit
	case valir.ExprKindInt64:
		return formatInt64Lit(node.IntVal)
	case valir.ExprKindUint64:
		return formatUint64Lit(node.UintVal)
	case valir.ExprKindFloat64:
		return formatFloat64Lit(node.FloatVal)
	case valir.ExprKindString:
		return em.strLit(node.StringVal)
	default:
		return em.emitComplexLiteralExpr(node)
	}
}

func (em *csEmitter) emitComplexLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBytes:
		return em.bytesExpr(node.BytesVal)
	case valir.ExprKindDuration:
		return durationLit(node.DurationVal)
	case valir.ExprKindTimestamp:
		return instantLit(node.TimestampVal)
	default:
		return csNullLit
	}
}

func (em *csEmitter) emitIdentExpr(node *valir.IdentExpr, cctx celContext) string {
	switch node.Name {
	case csThisRecv:
		return coerceThisToCEL(cctx.thisVar, cctx.thisFD, node.ValType)
	case "now":
		return "st.Now()"
	default:
		return coerceLoopVarToCEL("_cel_"+node.Name, node.ValType)
	}
}

func coerceThisToCEL(varName string, fd protoreflect.FieldDescriptor, targetType valir.ExprType) string {
	switch targetType.Kind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s.ToInstant(%s)", rtFormats, varName)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s.ToDuration(%s)", rtFormats, varName)
	default:
		return coerceNumericThisToCEL(varName, fd, targetType.Kind)
	}
}

func coerceNumericThisToCEL(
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
			return fmt.Sprintf("(long)(%s)", varName)
		}
	case valir.ExprKindUint64:
		if is32BitUnsigned(fd) {
			return fmt.Sprintf("(ulong)(%s)", varName)
		}
	case valir.ExprKindFloat64:
		if isFloat32Field(fd) {
			return fmt.Sprintf("(double)(%s)", varName)
		}
	default:
	}

	return varName
}

func coerceLoopVarToCEL(varName string, targetType valir.ExprType) string {
	switch targetType.Kind {
	case valir.ExprKindBool:
		return fmt.Sprintf("%s.ToBool(%s)", rtFormats, varName)
	case valir.ExprKindInt64:
		return fmt.Sprintf("%s.ToInt64(%s)", rtFormats, varName)
	case valir.ExprKindUint64:
		return fmt.Sprintf("%s.ToUint64(%s)", rtFormats, varName)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("%s.ToDouble(%s)", rtFormats, varName)
	case valir.ExprKindString:
		return fmt.Sprintf("%s.ToStringVal(%s)", rtFormats, varName)
	case valir.ExprKindBytes:
		return fmt.Sprintf("%s.ToBytesVal(%s)", rtFormats, varName)
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s.ToInstant(%s)", rtFormats, varName)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s.ToDuration(%s)", rtFormats, varName)
	default:
		return varName
	}
}

func (em *csEmitter) emitSelectExpr(node *valir.SelectExpr, cctx celContext) string {
	opCode := em.emitExpr(node.Operand, cctx)
	var fd protoreflect.FieldDescriptor
	if md := em.descIndex[node.Operand.Type().MessageName]; md != nil {
		fd = md.Fields().ByName(protoreflect.Name(node.FieldName))
	}
	if fd == nil {
		prop := escapeCSharpIdent(csharpPascalIdentifier(node.FieldName))
		if node.TestOnly {
			return fmt.Sprintf("(%s is not null && %s.%s is not null)", opCode, opCode, prop)
		}

		return fmt.Sprintf("(%s)?.%s", opCode, prop)
	}
	if node.TestOnly {
		return fmt.Sprintf("(%s is not null && %s)", opCode, csharpHasFieldExpr(opCode, fd))
	}
	nullableRecv := opCode != csThisRecv
	if converted, ok := emitWellKnownSelectRead(opCode, fd, nullableRecv); ok {
		return converted
	}
	if nullableRecv {
		return emitNullableFieldReadToCEL(opCode, fd)
	}

	return coerceFieldReadToCEL(csharpFieldReadExpr(opCode, fd), fd)
}

func isSingularMessageField(fd protoreflect.FieldDescriptor) bool {
	return !fd.IsList() && !fd.IsMap() && isMsgOrGroup(fd.Kind()) && fd.Message() != nil
}

func emitWellKnownSelectRead(opCode string, fd protoreflect.FieldDescriptor, nullableRecv bool) (string, bool) {
	if !isSingularMessageField(fd) {
		return "", false
	}
	rawRead := opCode + "." + PropertyName(fd)
	if nullableRecv {
		rawRead = fmt.Sprintf("(%s)?.%s", opCode, PropertyName(fd))
	}
	fullName := string(fd.Message().FullName())
	if fullName == wktTimestamp {
		return fmt.Sprintf("%s.ToInstant(%s)", rtFormats, rawRead), true
	}
	if fullName == wktDuration {
		return fmt.Sprintf("%s.ToDuration(%s)", rtFormats, rawRead), true
	}

	return emitWrapperSelectRead(rawRead, fullName)
}

func emitWrapperSelectRead(rawRead, fullName string) (string, bool) {
	tmplByWKT := map[string]string{
		wktBoolValue:   "(%s ?? false)",
		wktStringValue: `(%s ?? "")`,
		wktBytesValue:  "(%s ?? " + pbByteString + ".Empty)",
		wktInt32Value:  "(long)(%s ?? 0)",
		wktInt64Value:  "(%s ?? 0L)",
		wktUInt32Value: "(ulong)(%s ?? 0U)",
		wktUInt64Value: "(%s ?? 0UL)",
		wktFloatValue:  "(double)(%s ?? 0.0f)",
		wktDoubleValue: "(%s ?? 0.0)",
	}
	tmpl, ok := tmplByWKT[fullName]
	if !ok {
		return "", false
	}

	return fmt.Sprintf(tmpl, rawRead), true
}

func emitNullableFieldReadToCEL(opCode string, fd protoreflect.FieldDescriptor) string {
	const (
		int32NullTmpl = "(long)((%s)?.%s ?? 0)"
		int64NullTmpl = "((%s)?.%s ?? 0L)"
	)
	prop := PropertyName(fd)
	if fd.IsList() || fd.IsMap() || isMsgOrGroup(fd.Kind()) {
		return fmt.Sprintf("(%s)?.%s", opCode, prop)
	}
	if fd.Kind() == protoreflect.EnumKind {
		return fmt.Sprintf("((%s) is not null ? (long)(int)(%s).%s : 0L)", opCode, opCode, prop)
	}
	tmplByKind := map[protoreflect.Kind]string{
		protoreflect.BoolKind:     "((%s)?.%s ?? false)",
		protoreflect.StringKind:   `((%s)?.%s ?? "")`,
		protoreflect.BytesKind:    "((%s)?.%s ?? " + pbByteString + ".Empty)",
		protoreflect.Int32Kind:    int32NullTmpl,
		protoreflect.Sint32Kind:   int32NullTmpl,
		protoreflect.Sfixed32Kind: int32NullTmpl,
		protoreflect.Int64Kind:    int64NullTmpl,
		protoreflect.Sint64Kind:   int64NullTmpl,
		protoreflect.Sfixed64Kind: int64NullTmpl,
		protoreflect.Uint32Kind:   "(ulong)((%s)?.%s ?? 0U)",
		protoreflect.Fixed32Kind:  "(ulong)((%s)?.%s ?? 0U)",
		protoreflect.Uint64Kind:   "((%s)?.%s ?? 0UL)",
		protoreflect.Fixed64Kind:  "((%s)?.%s ?? 0UL)",
		protoreflect.FloatKind:    "(double)((%s)?.%s ?? 0.0f)",
		protoreflect.DoubleKind:   "((%s)?.%s ?? 0.0)",
	}
	if tmpl, ok := tmplByKind[fd.Kind()]; ok {
		return fmt.Sprintf(tmpl, opCode, prop)
	}

	return fmt.Sprintf("(%s)?.%s", opCode, prop)
}

func coerceFieldReadToCEL(rawRead string, fd protoreflect.FieldDescriptor) string {
	if fd.IsList() || fd.IsMap() {
		return rawRead
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.EnumKind:
		return fmt.Sprintf("(long)(%s)", rawRead)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return fmt.Sprintf("(ulong)(%s)", rawRead)
	case protoreflect.FloatKind:
		return fmt.Sprintf("(double)(%s)", rawRead)
	default:
		return rawRead
	}
}

func (em *csEmitter) emitIndexExpr(node *valir.IndexExpr, cctx celContext) string {
	opCode := em.emitExpr(node.Operand, cctx)
	idxCode := em.emitExpr(node.Index, cctx)
	var raw string
	if node.Operand.Type().Kind == valir.ExprKindMap {
		raw = fmt.Sprintf("%s.CelMapGet(%s, %s)", rtFormats, opCode, idxCode)
	} else {
		raw = fmt.Sprintf("%s.CelListGet(%s, %s)", rtFormats, opCode, idxCode)
	}

	return coerceLoopVarToCEL(raw, node.ValType)
}

func (em *csEmitter) emitUnaryExpr(node *valir.UnaryExpr, cctx celContext) string {
	opCode := em.emitExpr(node.Operand, cctx)
	if node.Op == valir.UnaryNot {
		return fmt.Sprintf("!(%s)", opCode)
	}

	return fmt.Sprintf("-(%s)", opCode)
}

func (em *csEmitter) emitTernaryExpr(node *valir.TernaryExpr, cctx celContext) string {
	cond := em.emitExpr(node.Cond, cctx)
	tb := em.emitExpr(node.TrueBranch, cctx)
	fb := em.emitExpr(node.FalseBranch, cctx)

	return fmt.Sprintf("((%s) ? (%s) : (%s))", cond, tb, fb)
}

func (em *csEmitter) emitListExpr(node *valir.ListExpr, cctx celContext) string {
	elemType := csNullableObj
	if node.ValType.ElemType != nil {
		elemType = em.irTypeToCSharp(*node.ValType.ElemType)
	}
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		parts[idx] = em.emitExpr(el, cctx)
	}
	if len(parts) == 0 {
		return fmt.Sprintf("new global::System.Collections.Generic.List<%s>(0)", elemType)
	}

	return fmt.Sprintf("new global::System.Collections.Generic.List<%s> { %s }", elemType, strings.Join(parts, ", "))
}

func (em *csEmitter) emitMapExpr(node *valir.MapExpr, cctx celContext) string {
	kt, vt := csObjectType, csNullableObj
	if node.ValType.KeyType != nil {
		kt = em.irTypeToCSharp(*node.ValType.KeyType)
	}
	if node.ValType.ElemType != nil {
		vt = em.irTypeToCSharp(*node.ValType.ElemType)
	}
	if len(node.Entries) == 0 {
		return fmt.Sprintf("new global::System.Collections.Generic.Dictionary<%s, %s>(0)", kt, vt)
	}
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		kExpr := em.emitExpr(ent.Key, cctx)
		vExpr := em.emitExpr(ent.Value, cctx)
		parts[idx] = fmt.Sprintf("{ %s, %s }", kExpr, vExpr)
	}

	return fmt.Sprintf("new global::System.Collections.Generic.Dictionary<%s, %s> { %s }", kt, vt, strings.Join(parts, ", "))
}

func (em *csEmitter) irTypeToCSharp(et valir.ExprType) string {
	scalarTypes := map[valir.ExprKind]string{
		valir.ExprKindBool:      csBoolType,
		valir.ExprKindInt64:     csLongType,
		valir.ExprKindUint64:    csUlongType,
		valir.ExprKindFloat64:   csDoubleType,
		valir.ExprKindString:    csStringType,
		valir.ExprKindBytes:     pbByteString,
		valir.ExprKindDuration:  rtDuration,
		valir.ExprKindTimestamp: rtInstant,
	}
	if csType, ok := scalarTypes[et.Kind]; ok {
		return csType
	}

	return em.irCompositeTypeToCSharp(et)
}

func (em *csEmitter) irCompositeTypeToCSharp(et valir.ExprType) string {
	switch et.Kind {
	case valir.ExprKindMessage:
		if md := em.descIndex[et.MessageName]; md != nil {
			return MessageTypeFQN(md)
		}

		return csNullableObj
	case valir.ExprKindList:
		elem := csNullableObj
		if et.ElemType != nil {
			elem = em.irTypeToCSharp(*et.ElemType)
		}

		return fmt.Sprintf("global::System.Collections.Generic.IReadOnlyList<%s>", elem)
	case valir.ExprKindMap:
		kt, vt := csObjectType, csNullableObj
		if et.KeyType != nil {
			kt = em.irTypeToCSharp(*et.KeyType)
		}
		if et.ElemType != nil {
			vt = em.irTypeToCSharp(*et.ElemType)
		}

		return fmt.Sprintf("global::System.Collections.Generic.IDictionary<%s, %s>", kt, vt)
	default:
		return csNullableObj
	}
}

func (em *csEmitter) emitBinaryExpr(node *valir.BinaryExpr, cctx celContext) string {
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind

	if out, ok := em.emitNullCompareBinaryExpr(node, lk, rk, cctx); ok {
		return out
	}

	left := em.emitExpr(node.Left, cctx)
	right := em.emitExpr(node.Right, cctx)

	if out, ok := emitSpecialKindBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out
	}
	if out, ok := emitInBinaryExpr(node.Op, rk, left, right); ok {
		return out
	}
	if out, ok := emitArithmeticBinaryExpr(node.Op, lk, left, right); ok {
		return out
	}

	return emitStandardBinaryExpr(node.Op, left, right)
}

func (em *csEmitter) emitNullCompareBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	cctx celContext,
) (string, bool) {
	if (lk != valir.ExprKindNull && rk != valir.ExprKindNull) ||
		(node.Op != valir.BinaryEq && node.Op != valir.BinaryNeq) {
		return "", false
	}
	if lk == valir.ExprKindNull && rk == valir.ExprKindNull {
		if node.Op == valir.BinaryEq {
			return csTrueLit, true
		}

		return csFalseLit, true
	}
	other := node.Left
	if lk == valir.ExprKindNull {
		other = node.Right
	}
	targetExpr := em.emitNullableExpr(other, cctx)
	if node.Op == valir.BinaryEq {
		return fmt.Sprintf("((object?)%s is null)", targetExpr), true
	}

	return fmt.Sprintf("((object?)%s is not null)", targetExpr), true
}

func (em *csEmitter) emitNullableExpr(expr valir.Expr, cctx celContext) string {
	sel, ok := expr.(*valir.SelectExpr)
	if !ok || sel.TestOnly {
		return em.emitExpr(expr, cctx)
	}
	md := em.descIndex[sel.Operand.Type().MessageName]
	if md == nil {
		return em.emitExpr(expr, cctx)
	}
	fd := md.Fields().ByName(protoreflect.Name(sel.FieldName))
	if fd == nil || !isWrapperMessage(fd) {
		return em.emitExpr(expr, cctx)
	}
	opCode := em.emitExpr(sel.Operand, cctx)
	if opCode != csThisRecv {
		return fmt.Sprintf("(%s)?.%s", opCode, PropertyName(fd))
	}

	return csharpFieldReadExpr(opCode, fd)
}

func emitSpecialKindBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	if lk == valir.ExprKindMessage || rk == valir.ExprKindMessage {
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
	default:
		return "", false
	}
}

func emitStringBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("global::System.String.Equals(%s, %s, global::System.StringComparison.Ordinal)", left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!global::System.String.Equals(%s, %s, global::System.StringComparison.Ordinal)", left, right), true
	case valir.BinaryLt:
		return fmt.Sprintf("(%s.CelStringCompare(%s, %s) < 0)", rtFormats, left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("(%s.CelStringCompare(%s, %s) <= 0)", rtFormats, left, right), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s.CelStringCompare(%s, %s) > 0)", rtFormats, left, right), true
	case valir.BinaryGte:
		return fmt.Sprintf("(%s.CelStringCompare(%s, %s) >= 0)", rtFormats, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("((%s) + (%s))", left, right), true
	default:
		return "", false
	}
}

func emitBytesBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("global::System.Object.Equals(%s, %s)", left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!global::System.Object.Equals(%s, %s)", left, right), true
	case valir.BinaryLt:
		return fmt.Sprintf("(%s.BytesCompare(%s, %s) < 0)", rtFormats, left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("(%s.BytesCompare(%s, %s) <= 0)", rtFormats, left, right), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s.BytesCompare(%s, %s) > 0)", rtFormats, left, right), true
	case valir.BinaryGte:
		return fmt.Sprintf("(%s.BytesCompare(%s, %s) >= 0)", rtFormats, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("%s.BytesConcat(%s, %s)", rtFormats, left, right), true
	default:
		return "", false
	}
}

func emitListBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.CelEquals(%s, %s)", rtFormats, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.CelEquals(%s, %s)", rtFormats, left, right), true
	case valir.BinaryAdd:
		return fmt.Sprintf("%s.CelListConcat(%s, %s)", rtFormats, left, right), true
	default:
		return "", false
	}
}

func emitMapBinaryOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.CelEquals(%s, %s)", rtFormats, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.CelEquals(%s, %s)", rtFormats, left, right), true
	default:
		return "", false
	}
}

func emitObjectEqOp(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("global::System.Object.Equals(%s, %s)", left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!global::System.Object.Equals(%s, %s)", left, right), true
	default:
		return "", false
	}
}

func emitInBinaryExpr(op valir.BinaryOp, rk valir.ExprKind, left, right string) (string, bool) {
	if op != valir.BinaryIn {
		return "", false
	}
	if rk == valir.ExprKindMap {
		return fmt.Sprintf("%s.CelInMap(%s, %s)", rtFormats, left, right), true
	}
	if rk == valir.ExprKindList {
		return fmt.Sprintf("%s.CelInList(%s, %s)", rtFormats, left, right), true
	}

	return "", false
}

func emitArithmeticBinaryExpr(op valir.BinaryOp, lk valir.ExprKind, left, right string) (string, bool) {
	if lk == valir.ExprKindInt64 {
		switch op {
		case valir.BinaryDiv:
			return fmt.Sprintf("%s.CelDiv(%s, %s)", rtFormats, left, right), true
		case valir.BinaryMod:
			return fmt.Sprintf("%s.CelMod(%s, %s)", rtFormats, left, right), true
		default:
			return "", false
		}
	}
	if lk == valir.ExprKindUint64 {
		switch op {
		case valir.BinaryDiv:
			return fmt.Sprintf("%s.CelDivUnsigned(%s, %s)", rtFormats, left, right), true
		case valir.BinaryMod:
			return fmt.Sprintf("%s.CelModUnsigned(%s, %s)", rtFormats, left, right), true
		default:
			return "", false
		}
	}

	return "", false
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

func (em *csEmitter) emitCallExpr(node *valir.CallExpr, cctx celContext) string {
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

	if out, ok := em.emitStringCall(node, target, args, cctx); ok {
		return out
	}
	if out, ok := emitValidatorCall(node, target, args); ok {
		return out
	}
	if out, ok := emitCastCall(node, args); ok {
		return out
	}
	if out, ok := emitTemporalCall(node, target, targetKind, args); ok {
		return out
	}

	return csFalseLit
}

func (em *csEmitter) emitStringCall(
	node *valir.CallExpr,
	target string,
	args []string,
	cctx celContext,
) (string, bool) {
	if out, ok := emitBasicStringCall(node.Function, target, args); ok {
		return out, true
	}
	if out, ok := emitExtendedStringCall(node, target, args); ok {
		return out, true
	}

	return em.emitSpecialStringCall(node, target, args, cctx)
}

func (em *csEmitter) emitSpecialStringCall(
	node *valir.CallExpr,
	target string,
	args []string,
	cctx celContext,
) (string, bool) {
	switch node.Function {
	case "size":
		val := firstNonEmpty(target, args)

		return fmt.Sprintf("%s.CelSize(%s)", rtFormats, val), true
	case "matches":
		subj := firstNonEmpty(target, args)
		reField := em.useRegex(node.RegexAssetID)

		return fmt.Sprintf("%s.IsMatch(%s)", reField, subj), true
	case "format":
		return em.emitCELFormatCall(node, target, cctx), true
	default:
		return "", false
	}
}

func firstNonEmpty(target string, args []string) string {
	if target != "" {
		return target
	}
	if len(args) >= celArityOne {
		return args[0]
	}

	return ""
}

func emitBasicStringCall(fn, target string, args []string) (string, bool) {
	switch fn {
	case "contains":
		return fmt.Sprintf("(%s).Contains(%s, global::System.StringComparison.Ordinal)", target, args[0]), true
	case "startsWith":
		return fmt.Sprintf("(%s).StartsWith(%s, global::System.StringComparison.Ordinal)", target, args[0]), true
	case "endsWith":
		return fmt.Sprintf("(%s).EndsWith(%s, global::System.StringComparison.Ordinal)", target, args[0]), true
	case "lowerAscii":
		return fmt.Sprintf("%s.CelLowerAscii(%s)", rtFormats, target), true
	case "upperAscii":
		return fmt.Sprintf("%s.CelUpperAscii(%s)", rtFormats, target), true
	case "trim":
		return fmt.Sprintf("%s.CelTrim(%s)", rtFormats, target), true
	case "reverse":
		return fmt.Sprintf("%s.CelReverse(%s)", rtFormats, target), true
	default:
		return "", false
	}
}

func emitExtendedStringCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	oneOrTwoArgFns := map[string]string{
		"split":       "CelSplit",
		"indexOf":     "CelIndexOf",
		"lastIndexOf": "CelLastIndexOf",
		"substring":   "CelSubstring",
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
			return fmt.Sprintf("%s.CelReplace(%s, %s, %s, %s)", rtFormats, target, args[0], args[1], args[2]), true
		}

		return fmt.Sprintf("%s.CelReplace(%s, %s, %s)", rtFormats, target, args[0], args[1]), true
	case "charAt":
		return fmt.Sprintf("%s.CelCharAt(%s, %s)", rtFormats, target, args[0]), true
	case "join":
		sep := `""`
		if len(args) == celArityOne {
			sep = args[0]
		}

		return fmt.Sprintf("%s.CelJoin(%s, %s)", rtFormats, target, sep), true
	default:
		return "", false
	}
}

func (em *csEmitter) emitCELFormatCall(node *valir.CallExpr, target string, cctx celContext) string {
	if len(node.Args) == celArityOne {
		if le, ok := node.Args[0].(*valir.ListExpr); ok {
			fArgs := make([]string, 0, len(le.Elems)+1)
			fArgs = append(fArgs, target)
			for _, el := range le.Elems {
				fArgs = append(fArgs, em.emitExpr(el, cctx))
			}

			return fmt.Sprintf("%s.CelFormat(%s)", rtFormats, strings.Join(fArgs, ", "))
		}
	}

	return fmt.Sprintf("%s.CelFormat(%s)", rtFormats, target)
}

func emitValidatorCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	directUnary := map[string]string{
		"isEmail":    "IsEmail",
		"isHostname": "IsHostname",
		"isUri":      "IsUri",
		"isUriRef":   "IsUriRef",
	}
	if helper, ok := directUnary[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s)", rtFormats, helper, target), true
	}
	switch node.Function {
	case "unique":
		return fmt.Sprintf("%s.UniqueList(%s)", rtFormats, target), true
	case "isIp":
		if len(args) == celArityOne {
			return fmt.Sprintf("%s.IsIpVersion(%s, %s)", rtFormats, target, args[0]), true
		}

		return fmt.Sprintf("%s.IsIp(%s)", rtFormats, target), true
	case "isIpPrefix":
		return emitIsIPPrefixCall(node, target, args), true
	case "isHostAndPort":
		return fmt.Sprintf("%s.IsHostAndPort(%s, %s)", rtFormats, target, args[0]), true
	case "isNan":
		return fmt.Sprintf("double.IsNaN(%s)", target), true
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

	return fmt.Sprintf("%s.IsInf(%s, %s)", rtFormats, target, sign)
}

func emitIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := "0L", csFalseLit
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

	return fmt.Sprintf("%s.IsIpPrefixCheck(%s, %s, %s)", rtFormats, target, ver, strict)
}

func emitCastCall(node *valir.CallExpr, args []string) (string, bool) {
	if len(args) != celArityOne {
		return "", false
	}
	simpleCasts := map[string]string{
		csIntType:    "ToInt64",
		csUintType:   "ToUint64",
		csDoubleType: "ToDouble",
		csBoolType:   "ToBool",
		csStringType: "ToStringVal",
		"bytes":      "StringToBytes",
		"duration":   "ParseCelDuration",
		"timestamp":  "ParseCelTimestamp",
	}
	if helper, ok := simpleCasts[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s)", rtFormats, helper, args[0]), true
	}

	return "", false
}

func emitTemporalCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) (string, bool) {
	if targetKind == valir.ExprKindDuration {
		return emitDurationAccessorCall(node.Function, target)
	}
	tz := csNullLit
	if len(args) == celArityOne {
		tz = args[0]
	}
	tsMethods := map[string]string{
		"getSeconds":      "TimestampGetSeconds",
		"getMilliseconds": "TimestampGetMilliseconds",
		"getMinutes":      "TimestampGetMinutes",
		"getHours":        "TimestampGetHours",
		"getFullYear":     "TimestampGetFullYear",
		"getMonth":        "TimestampGetMonth",
		"getDate":         "TimestampGetDate",
		"getDayOfWeek":    "TimestampGetDayOfWeek",
	}
	if helper, ok := tsMethods[node.Function]; ok {
		return fmt.Sprintf("%s.%s(%s, %s)", rtFormats, helper, target, tz), true
	}

	return "", false
}

func emitDurationAccessorCall(fn, target string) (string, bool) {
	durMethods := map[string]string{
		"getSeconds":      "DurationGetSeconds",
		"getMilliseconds": "DurationGetMilliseconds",
		"getMinutes":      "DurationGetMinutes",
		"getHours":        "DurationGetHours",
	}
	if helper, ok := durMethods[fn]; ok {
		return fmt.Sprintf("%s.%s(%s)", rtFormats, helper, target), true
	}

	return "", false
}

func (em *csEmitter) emitComprehensionExpr(node *valir.ComprehensionExpr, cctx celContext) string {
	iterCode := em.emitExpr(node.IterRange, cctx)
	loopVar := "_cel_" + node.IterVar
	suffix := ""
	if node.IterRange.Type().Kind == valir.ExprKindMap {
		suffix = "Keys"
	}

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := em.emitExpr(node.Predicate, cctx)

		return fmt.Sprintf("%s.CelAll%s(%s, %s => %s)", rtFormats, suffix, iterCode, loopVar, pred)
	case valir.ComprehensionExists:
		pred := em.emitExpr(node.Predicate, cctx)

		return fmt.Sprintf("%s.CelExists%s(%s, %s => %s)", rtFormats, suffix, iterCode, loopVar, pred)
	case valir.ComprehensionExistsOne:
		pred := em.emitExpr(node.Predicate, cctx)

		return fmt.Sprintf("%s.CelExistsOne%s(%s, %s => %s)", rtFormats, suffix, iterCode, loopVar, pred)
	case valir.ComprehensionFilter:
		pred := em.emitExpr(node.Predicate, cctx)

		return fmt.Sprintf("%s.CelFilter%s(%s, %s => %s)", rtFormats, suffix, iterCode, loopVar, pred)
	case valir.ComprehensionMap:
		tr := em.emitExpr(node.Transform, cctx)
		if node.Predicate != nil {
			pred := em.emitExpr(node.Predicate, cctx)

			return fmt.Sprintf("%s.CelFilterMap%s(%s, %s => %s, %s => %s)", rtFormats, suffix, iterCode, loopVar, pred, loopVar, tr)
		}

		return fmt.Sprintf("%s.CelMap%s(%s, %s => %s)", rtFormats, suffix, iterCode, loopVar, tr)
	default:
		return csFalseLit
	}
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
