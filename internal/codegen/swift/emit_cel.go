package swift

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	celBinaryArgs  = 2
	celTernaryArgs = 3
)

type celCtx struct {
	thisVar    string
	thisMsg    protoreflect.MessageDescriptor
	thisFD     protoreflect.FieldDescriptor
	isElem     bool
	isMapKey   bool
	isUnwrap   bool
	unwrapKind protoreflect.Kind
	nowVar     string
}

type celRes struct {
	code   string
	throws bool
}

func (e *fileEmitter) emitCELCheck(ctx celCtx, cr *valir.CELRule, forKey bool) {
	code := cr.Code
	if code == "" {
		code, _ = valir.ResolveCode(e.irFile.CodePrefix, "", nil, cr.ID)
	}
	rp := cr.RulePathSpec
	if rp != "" {
		rp = e.rulePathPrefix + rp
	}

	if exprUsesNow(cr.Compiled) {
		ctx.nowVar = e.nextVar("_celNow")
		e.wr.Linef("let %s = state.now()", ctx.nowVar)
	}

	res := e.emitExpr(cr.Compiled, ctx)
	if res.throws {
		e.wr.Line("do {")
		e.wr.Indent()
		e.emitCELAssertion(res.code, cr, rp, code, forKey)
		e.wr.Dedent()
		errVar := e.nextVar("_celErr")
		e.wr.Linef("} catch let %s as %s {", errVar, e.rt("ValidationRuntimeError"))
		e.wr.Indent()
		e.wr.Linef("state.setRuntimeError(%s.message)", errVar)
		e.wr.Line("return")
		e.wr.Dedent()
		e.wr.Line("} catch {")
		e.wr.Indent()
		e.wr.Line("state.setRuntimeError(String(describing: error))")
		e.wr.Line("return")
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}

	e.emitCELAssertion(res.code, cr, rp, code, forKey)
}

func (e *fileEmitter) emitCELAssertion(exprCode string, cr *valir.CELRule, rp, code string, forKey bool) {
	if cr.Compiled.Type().Kind == valir.ExprKindString {
		msgVar := e.nextVar("_celMsg")
		e.wr.Linef("let %s = %s", msgVar, exprCode)
		e.wr.Linef("if !%s.isEmpty {", msgVar)
		e.wr.Indent()
		e.wr.Linef("if state.addViolation(ruleID: %s, rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
			swiftQuote(cr.ID), swiftQuote(rp), swiftQuote(code), msgVar, forKey, cr.Shadow)
		e.wr.Dedent()
		e.wr.Line("}")

		return
	}

	msg := cr.Message
	if msg == "" {
		msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
	}
	e.wr.Linef("if !(%s) {", exprCode)
	e.wr.Indent()
	e.wr.Linef("if state.addViolation(ruleID: %s, rulePath: %s, code: %s, message: %s, forKey: %t, shadow: %t) { return }",
		swiftQuote(cr.ID), swiftQuote(rp), swiftQuote(code), swiftQuote(msg), forKey, cr.Shadow)
	e.wr.Dedent()
	e.wr.Line("}")
}

func exprUsesNow(expr valir.Expr) bool {
	if expr == nil {
		return false
	}
	switch node := expr.(type) {
	case *valir.IdentExpr:
		return node.Name == "now"
	case *valir.SelectExpr:
		return exprUsesNow(node.Operand)
	case *valir.IndexExpr:
		return exprUsesNow(node.Operand) || exprUsesNow(node.Index)
	case *valir.UnaryExpr:
		return exprUsesNow(node.Operand)
	case *valir.BinaryExpr:
		return exprUsesNow(node.Left) || exprUsesNow(node.Right)
	default:
		return compositeExprUsesNow(expr)
	}
}

func compositeExprUsesNow(expr valir.Expr) bool {
	switch node := expr.(type) {
	case *valir.TernaryExpr:
		return slices.ContainsFunc([]valir.Expr{node.Cond, node.TrueBranch, node.FalseBranch}, exprUsesNow)
	case *valir.ListExpr:
		return slices.ContainsFunc(node.Elems, exprUsesNow)
	case *valir.MapExpr:
		return mapEntriesUseNow(node.Entries)
	case *valir.CallExpr:
		return exprUsesNow(node.Target) || slices.ContainsFunc(node.Args, exprUsesNow)
	case *valir.ComprehensionExpr:
		return slices.ContainsFunc([]valir.Expr{node.IterRange, node.Predicate, node.Transform}, exprUsesNow)
	}

	return false
}

func mapEntriesUseNow(entries []valir.MapEntry) bool {
	for _, ent := range entries {
		if exprUsesNow(ent.Key) || exprUsesNow(ent.Value) {
			return true
		}
	}

	return false
}

func (e *fileEmitter) emitExpr(expr valir.Expr, ctx celCtx) celRes {
	switch node := expr.(type) {
	case *valir.LiteralExpr:
		return celRes{code: e.emitLiteralExpr(node)}
	case *valir.IdentExpr:
		return celRes{code: e.emitIdentExpr(node, ctx)}
	case *valir.SelectExpr:
		return e.emitSelectExpr(node, ctx)
	case *valir.IndexExpr:
		return e.emitIndexExpr(node, ctx)
	case *valir.UnaryExpr:
		return e.emitUnaryExpr(node, ctx)
	case *valir.BinaryExpr:
		return e.emitBinaryExpr(node, ctx)
	default:
		return e.emitCompositeExpr(expr, ctx)
	}
}

func (e *fileEmitter) emitCompositeExpr(expr valir.Expr, ctx celCtx) celRes {
	switch node := expr.(type) {
	case *valir.TernaryExpr:
		return e.emitTernaryExpr(node, ctx)
	case *valir.ListExpr:
		return e.emitListExpr(node, ctx)
	case *valir.MapExpr:
		return e.emitMapExpr(node, ctx)
	case *valir.CallExpr:
		return e.emitCallExpr(node, ctx)
	case *valir.ComprehensionExpr:
		return e.emitComprehensionExpr(node, ctx)
	default:
		return celRes{code: swiftFalseLit}
	}
}

func (e *fileEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		return strconv.FormatBool(node.BoolVal)
	case valir.ExprKindInt64:
		return formatSwiftInt64Lit(node.IntVal)
	case valir.ExprKindUint64:
		return fmt.Sprintf("UInt64(%d)", node.UintVal)
	case valir.ExprKindFloat64:
		return formatSwiftFloat64Lit(node.FloatVal)
	case valir.ExprKindString:
		return swiftQuote(node.StringVal)
	case valir.ExprKindBytes:
		return e.internBytes(node.BytesVal)
	case valir.ExprKindDuration:
		return e.formatDurationLit(node.DurationVal)
	case valir.ExprKindTimestamp:
		return e.formatTimestampLit(node.TimestampVal)
	default:
		return "nil"
	}
}

func (e *fileEmitter) emitIdentExpr(node *valir.IdentExpr, ctx celCtx) string {
	switch node.Name {
	case "this":
		return e.emitThisIdent(ctx)
	case "now":
		if ctx.nowVar != "" {
			return ctx.nowVar
		}

		return "state.now()"
	default:
		return "_cel_" + node.Name
	}
}

func (e *fileEmitter) emitThisIdent(ctx celCtx) string {
	if ctx.thisMsg != nil || ctx.thisFD == nil {
		return ctx.thisVar
	}
	if ctx.isUnwrap {
		return coerceScalarKindToCEL(ctx.thisVar, ctx.unwrapKind)
	}
	if !ctx.isElem && (ctx.thisFD.IsList() || ctx.thisFD.IsMap()) {
		return ctx.thisVar
	}
	if ctx.isMapKey {
		return coerceScalarKindToCEL(ctx.thisVar, ctx.thisFD.MapKey().Kind())
	}
	effFD := ctx.thisFD
	if ctx.thisFD.IsMap() && ctx.isElem {
		effFD = ctx.thisFD.MapValue()
	}

	return e.coerceSingleFieldValToCEL(ctx.thisVar, effFD)
}

type fieldDescRef struct {
	fd protoreflect.FieldDescriptor
}

func (e *fileEmitter) emitSelectExpr(node *valir.SelectExpr, ctx celCtx) celRes {
	op := e.emitExpr(node.Operand, ctx)
	fd := e.resolveSelectField(node).fd
	if fd == nil {
		prop := swiftToLowerCamel(node.FieldName)
		if node.TestOnly {
			return celRes{code: swiftFalseLit, throws: op.throws}
		}

		return celRes{code: fmt.Sprintf("(%s).%s", op.code, sanitizeSwiftFieldName(prop, prop)), throws: op.throws}
	}
	if node.TestOnly {
		return celRes{code: swiftHasFieldExpr(op.code, fd), throws: op.throws}
	}
	rawRead := fmt.Sprintf("(%s).%s", op.code, FieldPropertyName(fd))
	if fd.IsList() || fd.IsMap() {
		return celRes{code: rawRead, throws: op.throws}
	}

	return celRes{code: e.coerceSingleFieldValToCEL(rawRead, fd), throws: op.throws}
}

func (e *fileEmitter) resolveSelectField(node *valir.SelectExpr) fieldDescRef {
	md := e.idx.msgDescByFullName[node.Operand.Type().MessageName]
	if md == nil {
		return fieldDescRef{}
	}

	return fieldDescRef{fd: md.Fields().ByName(protoreflect.Name(node.FieldName))}
}

func (e *fileEmitter) resolveExprFieldDesc(expr valir.Expr, ctx celCtx) fieldDescRef {
	switch node := expr.(type) {
	case *valir.IdentExpr:
		if node.Name == "this" && !ctx.isElem {
			return fieldDescRef{fd: ctx.thisFD}
		}
	case *valir.SelectExpr:
		return e.resolveSelectField(node)
	}

	return fieldDescRef{}
}

func (e *fileEmitter) coerceSingleFieldValToCEL(val string, fd protoreflect.FieldDescriptor) string {
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		msgName := string(fd.Message().FullName())
		switch msgName {
		case wktTimestamp:
			return fmt.Sprintf("%s(proto: %s)", e.rt("EVTimestamp"), val)
		case wktDuration:
			return fmt.Sprintf("%s(proto: %s)", e.rt("EVDuration"), val)
		default:
			if wk, ok := wrapperInnerKind(msgName); ok {
				return coerceScalarKindToCEL(val+".value", wk)
			}

			return val
		}
	}

	return coerceScalarKindToCEL(val, fd.Kind())
}

func coerceScalarKindToCEL(val string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return fmt.Sprintf("Int64(%s)", val)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return fmt.Sprintf("UInt64(%s)", val)
	case protoreflect.FloatKind:
		return fmt.Sprintf("Double(%s)", val)
	case protoreflect.EnumKind:
		return fmt.Sprintf("Int64((%s).rawValue)", val)
	default:
		return val
	}
}

func (e *fileEmitter) coerceListIfProto(expr valir.Expr, res celRes, ctx celCtx) celRes {
	fd := e.resolveExprFieldDesc(expr, ctx).fd
	if fd == nil || !fd.IsList() {
		return res
	}
	coerced := e.coerceSingleFieldValToCEL("$0", fd)
	if coerced == "$0" {
		return res
	}

	return celRes{
		code:   fmt.Sprintf("(%s).map { %s }", res.code, coerced),
		throws: res.throws,
	}
}

func (e *fileEmitter) emitIndexExpr(node *valir.IndexExpr, ctx celCtx) celRes {
	op := e.emitExpr(node.Operand, ctx)
	idx := e.emitExpr(node.Index, ctx)
	fmtNS := e.rt("EVFormats")
	fd := e.resolveExprFieldDesc(node.Operand, ctx).fd

	if node.Operand.Type().Kind == valir.ExprKindMap {
		lookupCode := emitMapLookupCall(fmtNS, op.code, idx.code, fd)
		if fd != nil && fd.IsMap() {
			lookupCode = e.coerceSingleFieldValToCEL("("+lookupCode+")", fd.MapValue())
		}

		return celRes{code: lookupCode, throws: true}
	}

	lookupCode := fmt.Sprintf("try %s.celListIndex(%s, %s)", fmtNS, op.code, idx.code)
	if fd != nil && fd.IsList() {
		lookupCode = e.coerceSingleFieldValToCEL("("+lookupCode+")", fd)
	}

	return celRes{code: lookupCode, throws: true}
}

func emitMapLookupCall(fmtNS, opCode, idxCode string, fd protoreflect.FieldDescriptor) string {
	if fd != nil && fd.IsMap() {
		switch fd.MapKey().Kind() {
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			return fmt.Sprintf("try %s.celMapLookupInt32(%s, %s)", fmtNS, opCode, idxCode)
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			return fmt.Sprintf("try %s.celMapLookupUInt32(%s, %s)", fmtNS, opCode, idxCode)
		default:
		}
	}

	return fmt.Sprintf("try %s.celMapLookup(%s, %s)", fmtNS, opCode, idxCode)
}

func (e *fileEmitter) emitUnaryExpr(node *valir.UnaryExpr, ctx celCtx) celRes {
	op := e.emitExpr(node.Operand, ctx)
	if node.Op == valir.UnaryNot {
		return celRes{code: fmt.Sprintf("!(%s)", op.code), throws: op.throws}
	}
	if node.ValType.Kind == valir.ExprKindInt64 {
		return celRes{
			code:   fmt.Sprintf("try %s.celNeg(%s)", e.rt("EVFormats"), op.code),
			throws: true,
		}
	}

	return celRes{code: fmt.Sprintf("-(%s)", op.code), throws: op.throws}
}

func (e *fileEmitter) emitTernaryExpr(node *valir.TernaryExpr, ctx celCtx) celRes {
	cond := e.emitExpr(node.Cond, ctx)
	tb := e.emitExpr(node.TrueBranch, ctx)
	fb := e.emitExpr(node.FalseBranch, ctx)
	if node.ValType.Kind == valir.ExprKindList {
		tb = e.coerceListIfProto(node.TrueBranch, tb, ctx)
		fb = e.coerceListIfProto(node.FalseBranch, fb, ctx)
	}

	return celRes{
		code:   fmt.Sprintf("((%s) ? (%s) : (%s))", cond.code, tb.code, fb.code),
		throws: cond.throws || tb.throws || fb.throws,
	}
}

func (e *fileEmitter) emitListExpr(node *valir.ListExpr, ctx celCtx) celRes {
	if len(node.Elems) == 0 {
		elemType := swiftTypeAny
		if node.ValType.ElemType != nil {
			elemType = e.irTypeToSwift(*node.ValType.ElemType)
		}

		return celRes{code: fmt.Sprintf("[%s]()", elemType)}
	}
	parts := make([]string, len(node.Elems))
	throws := false
	for idx, el := range node.Elems {
		res := e.emitExpr(el, ctx)
		parts[idx] = res.code
		throws = throws || res.throws
	}

	return celRes{code: fmt.Sprintf("[%s]", strings.Join(parts, ", ")), throws: throws}
}

func (e *fileEmitter) emitMapExpr(node *valir.MapExpr, ctx celCtx) celRes {
	if len(node.Entries) == 0 {
		kt, vt := swiftTypeString, swiftTypeAny
		if node.ValType.KeyType != nil {
			kt = e.irTypeToSwift(*node.ValType.KeyType)
		}
		if node.ValType.ElemType != nil {
			vt = e.irTypeToSwift(*node.ValType.ElemType)
		}

		return celRes{code: fmt.Sprintf("[%s: %s]()", kt, vt)}
	}
	parts := make([]string, len(node.Entries))
	throws := false
	for idx, ent := range node.Entries {
		kr := e.emitExpr(ent.Key, ctx)
		vr := e.emitExpr(ent.Value, ctx)
		parts[idx] = fmt.Sprintf("%s: %s", kr.code, vr.code)
		throws = throws || kr.throws || vr.throws
	}

	return celRes{code: fmt.Sprintf("[%s]", strings.Join(parts, ", ")), throws: throws}
}

func (e *fileEmitter) emitBinaryExpr(node *valir.BinaryExpr, ctx celCtx) celRes {
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind
	if lk == valir.ExprKindNull || rk == valir.ExprKindNull {
		return e.emitNullBinaryExpr(node, ctx)
	}

	left := e.emitExpr(node.Left, ctx)
	right := e.emitExpr(node.Right, ctx)
	throws := left.throws || right.throws

	if out, ok := e.emitSpecialBinaryExpr(node, lk, rk, left, right, ctx); ok {
		return out
	}
	if out, ok := e.emitCheckedIntBinaryExpr(node.Op, lk, left.code, right.code); ok {
		return celRes{code: out, throws: true}
	}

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

	opExpr := fmt.Sprintf("((%s) %s (%s))", left.code, opMap[node.Op], right.code)
	if (node.Op == valir.BinaryAnd || node.Op == valir.BinaryOr) && right.throws {
		opExpr = "(try " + opExpr + ")"
	}

	return celRes{
		code:   opExpr,
		throws: throws,
	}
}

func (e *fileEmitter) emitNullBinaryExpr(node *valir.BinaryExpr, ctx celCtx) celRes {
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind
	isEq := node.Op == valir.BinaryEq
	if lk == valir.ExprKindNull && rk == valir.ExprKindNull {
		return celRes{code: strconv.FormatBool(isEq)}
	}
	other := node.Left
	if lk == valir.ExprKindNull {
		other = node.Right
	}
	if sel, ok := other.(*valir.SelectExpr); ok {
		if fd := e.resolveSelectField(sel).fd; fd != nil && fd.HasPresence() {
			op := e.emitExpr(sel.Operand, ctx)
			hasExpr := swiftHasFieldExpr(op.code, fd)
			if isEq {
				return celRes{code: fmt.Sprintf("!(%s)", hasExpr), throws: op.throws}
			}

			return celRes{code: hasExpr, throws: op.throws}
		}
	}

	return celRes{code: strconv.FormatBool(!isEq)}
}

func (e *fileEmitter) emitSpecialBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right celRes,
	ctx celCtx,
) (celRes, bool) {
	if node.Op == valir.BinaryIn {
		return e.emitInBinaryExpr(node, lk, rk, left, right, ctx)
	}
	if lk != rk {
		return celRes{}, false
	}

	return e.emitSameKindSpecialBinary(node, lk, left, right, ctx)
}

func (e *fileEmitter) emitSameKindSpecialBinary(
	node *valir.BinaryExpr,
	kind valir.ExprKind,
	left, right celRes,
	ctx celCtx,
) (celRes, bool) {
	throws := left.throws || right.throws
	switch kind {
	case valir.ExprKindString:
		if code, ok := e.emitStringBinaryExpr(node.Op, left.code, right.code); ok {
			return celRes{code: code, throws: throws}, true
		}
	case valir.ExprKindBytes:
		if code, ok := emitBytesBinaryExpr(node.Op, left.code, right.code); ok {
			return celRes{code: code, throws: throws}, true
		}
	case valir.ExprKindList:
		return e.emitListBinaryExpr(node, left, right, ctx)
	default:
	}

	return celRes{}, false
}

func (e *fileEmitter) emitStringBinaryExpr(op valir.BinaryOp, left, right string) (string, bool) {
	fmtNS := e.rt("EVFormats")
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s.stringEqual(%s, %s)", fmtNS, left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s.stringEqual(%s, %s)", fmtNS, left, right), true
	case valir.BinaryLt:
		return fmt.Sprintf("(%s.stringCompare(%s, %s) < 0)", fmtNS, left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("(%s.stringCompare(%s, %s) <= 0)", fmtNS, left, right), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s.stringCompare(%s, %s) > 0)", fmtNS, left, right), true
	case valir.BinaryGte:
		return fmt.Sprintf("(%s.stringCompare(%s, %s) >= 0)", fmtNS, left, right), true
	default:
		return "", false
	}
}

func emitBytesBinaryExpr(op valir.BinaryOp, left, right string) (string, bool) {
	switch op {
	case valir.BinaryLt:
		return fmt.Sprintf("(%s).lexicographicallyPrecedes(%s)", left, right), true
	case valir.BinaryLte:
		return fmt.Sprintf("!(%s).lexicographicallyPrecedes(%s)", right, left), true
	case valir.BinaryGt:
		return fmt.Sprintf("(%s).lexicographicallyPrecedes(%s)", right, left), true
	case valir.BinaryGte:
		return fmt.Sprintf("!(%s).lexicographicallyPrecedes(%s)", left, right), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitListBinaryExpr(node *valir.BinaryExpr, left, right celRes, ctx celCtx) (celRes, bool) {
	cl := e.coerceListIfProto(node.Left, left, ctx)
	cr := e.coerceListIfProto(node.Right, right, ctx)
	throws := cl.throws || cr.throws
	switch node.Op {
	case valir.BinaryAdd:
		return celRes{code: fmt.Sprintf("((%s) + (%s))", cl.code, cr.code), throws: throws}, true
	case valir.BinaryEq:
		return celRes{code: fmt.Sprintf("((%s) == (%s))", cl.code, cr.code), throws: throws}, true
	case valir.BinaryNeq:
		return celRes{code: fmt.Sprintf("((%s) != (%s))", cl.code, cr.code), throws: throws}, true
	default:
		return celRes{}, false
	}
}

func (e *fileEmitter) emitInBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right celRes,
	ctx celCtx,
) (celRes, bool) {
	throws := left.throws || right.throws
	fmtNS := e.rt("EVFormats")
	if rk == valir.ExprKindMap {
		return e.emitMapInBinaryExpr(node, left, right, ctx, fmtNS, throws), true
	}
	if rk == valir.ExprKindList {
		cr := e.coerceListIfProto(node.Right, right, ctx)
		if lk == valir.ExprKindString {
			prefix := ""
			if left.throws {
				prefix = "try "
			}

			return celRes{
				code:   fmt.Sprintf("(%s(%s).contains { %s.stringEqual($0, %s) })", prefix, cr.code, fmtNS, left.code),
				throws: throws,
			}, true
		}

		return celRes{code: fmt.Sprintf("(%s).contains(%s)", cr.code, left.code), throws: throws}, true
	}

	return celRes{}, false
}

func (e *fileEmitter) emitMapInBinaryExpr(
	node *valir.BinaryExpr,
	left, right celRes,
	ctx celCtx,
	fmtNS string,
	throws bool,
) celRes {
	fd := e.resolveExprFieldDesc(node.Right, ctx).fd
	if fd != nil && fd.IsMap() {
		switch fd.MapKey().Kind() {
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			return celRes{code: fmt.Sprintf("%s.celMapContainsInt32(%s, %s)", fmtNS, right.code, left.code), throws: throws}
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			return celRes{code: fmt.Sprintf("%s.celMapContainsUInt32(%s, %s)", fmtNS, right.code, left.code), throws: throws}
		default:
		}
	}

	return celRes{code: fmt.Sprintf("((%s)[%s] != nil)", right.code, left.code), throws: throws}
}

func (e *fileEmitter) emitCheckedIntBinaryExpr(op valir.BinaryOp, kind valir.ExprKind, left, right string) (string, bool) {
	fmtNS := e.rt("EVFormats")
	if kind == valir.ExprKindInt64 {
		helperByOp := map[valir.BinaryOp]string{
			valir.BinaryAdd: "celAdd",
			valir.BinarySub: "celSub",
			valir.BinaryMul: "celMul",
			valir.BinaryDiv: "celDiv",
			valir.BinaryMod: "celMod",
		}
		if fn, ok := helperByOp[op]; ok {
			return fmt.Sprintf("try %s.%s(%s, %s)", fmtNS, fn, left, right), true
		}
	}
	if kind == valir.ExprKindUint64 {
		helperByOp := map[valir.BinaryOp]string{
			valir.BinaryAdd: "celAddU",
			valir.BinarySub: "celSubU",
			valir.BinaryMul: "celMulU",
			valir.BinaryDiv: "celDivU",
			valir.BinaryMod: "celModU",
		}
		if fn, ok := helperByOp[op]; ok {
			return fmt.Sprintf("try %s.%s(%s, %s)", fmtNS, fn, left, right), true
		}
	}

	return "", false
}

func (e *fileEmitter) emitCallExpr(node *valir.CallExpr, ctx celCtx) celRes {
	var target celRes
	var targetKind valir.ExprKind
	if node.Target != nil {
		target = e.emitExpr(node.Target, ctx)
		targetKind = node.Target.Type().Kind
	}
	args := make([]celRes, len(node.Args))
	throws := target.throws
	for idx, arg := range node.Args {
		args[idx] = e.emitExpr(arg, ctx)
		throws = throws || args[idx].throws
	}

	if out, ok := e.emitStringCall(node, target.code, targetKind, args, throws, ctx); ok {
		return out
	}
	if out, ok := e.emitValidatorCall(node, target.code, args, throws, ctx); ok {
		return out
	}
	if out, ok := e.emitCastOrTimeCall(node, target.code, targetKind, args, throws); ok {
		return out
	}

	return celRes{code: swiftFalseLit, throws: throws}
}

func (e *fileEmitter) emitStringCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []celRes,
	baseThrows bool,
	ctx celCtx,
) (celRes, bool) {
	if out, ok := e.emitBasicStringCall(node.Function, target, args, baseThrows); ok {
		return out, true
	}
	if out, ok := e.emitExtendedStringCall(node.Function, target, args, baseThrows); ok {
		return out, true
	}
	switch node.Function {
	case "size":
		return celRes{code: e.emitSizeCall(node, target, targetKind, args), throws: baseThrows}, true
	case "matches":
		subj := target
		if subj == "" && len(args) >= 1 {
			subj = args[0].code
		}

		return celRes{code: fmt.Sprintf("%s.matches(%s)", e.reExpr(node.RegexAssetID), subj), throws: baseThrows}, true
	case "format":
		return e.emitCELFormatCall(node, target, ctx), true
	default:
		return celRes{}, false
	}
}

func (e *fileEmitter) emitBasicStringCall(fn, target string, args []celRes, baseThrows bool) (celRes, bool) {
	fmtNS := e.rt("EVFormats")
	unaryHelper := map[string]string{
		"lowerAscii": "celLowerAscii",
		"upperAscii": "celUpperAscii",
		"trim":       "celTrim",
		"reverse":    "celReverse",
	}
	if helper, ok := unaryHelper[fn]; ok {
		return celRes{code: fmt.Sprintf("%s.%s(%s)", fmtNS, helper, target), throws: baseThrows}, true
	}
	switch fn {
	case "contains":
		return celRes{code: fmt.Sprintf("%s.stringContains(%s, %s)", fmtNS, target, args[0].code), throws: baseThrows}, true
	case "startsWith":
		return celRes{code: fmt.Sprintf("%s.stringHasPrefix(%s, %s)", fmtNS, target, args[0].code), throws: baseThrows}, true
	case "endsWith":
		return celRes{code: fmt.Sprintf("%s.stringHasSuffix(%s, %s)", fmtNS, target, args[0].code), throws: baseThrows}, true
	case "join":
		if len(args) == 1 {
			return celRes{code: fmt.Sprintf("%s.celJoin(%s, %s)", fmtNS, target, args[0].code), throws: baseThrows}, true
		}

		return celRes{code: fmt.Sprintf("%s.celJoin(%s)", fmtNS, target), throws: baseThrows}, true
	default:
		return celRes{}, false
	}
}

func (e *fileEmitter) emitExtendedStringCall(fn, target string, args []celRes, baseThrows bool) (celRes, bool) {
	fmtNS := e.rt("EVFormats")
	switch fn {
	case "split":
		return celRes{code: formatVarArgCall(fmtNS, "celSplit", target, args, celBinaryArgs), throws: baseThrows}, true
	case "replace":
		return celRes{code: formatVarArgCall(fmtNS, "celReplace", target, args, celTernaryArgs), throws: baseThrows}, true
	case "indexOf":
		return celRes{code: formatVarArgCall(fmtNS, "celIndexOf", target, args, celBinaryArgs), throws: baseThrows}, true
	case "lastIndexOf":
		return celRes{code: formatVarArgCall(fmtNS, "celLastIndexOf", target, args, celBinaryArgs), throws: baseThrows}, true
	case "substring":
		return celRes{code: "try " + formatVarArgCall(fmtNS, "celSubstring", target, args, celBinaryArgs), throws: true}, true
	case "charAt":
		return celRes{code: fmt.Sprintf("try %s.celCharAt(%s, %s)", fmtNS, target, args[0].code), throws: true}, true
	default:
		return celRes{}, false
	}
}

func formatVarArgCall(fmtNS, helper, target string, args []celRes, maxArgs int) string {
	used := args
	if len(used) > maxArgs {
		used = used[:maxArgs]
	}
	parts := make([]string, 0, len(used)+1)
	parts = append(parts, target)
	for _, arg := range used {
		parts = append(parts, arg.code)
	}

	return fmt.Sprintf("%s.%s(%s)", fmtNS, helper, strings.Join(parts, ", "))
}

func (e *fileEmitter) emitSizeCall(node *valir.CallExpr, target string, targetKind valir.ExprKind, args []celRes) string {
	val, vk := target, targetKind
	if val == "" && len(args) == 1 {
		val, vk = args[0].code, node.Args[0].Type().Kind
	}
	if vk == valir.ExprKindString {
		return fmt.Sprintf("Int64(%s.utf8Len(%s))", e.rt("EVFormats"), val)
	}

	return fmt.Sprintf("Int64((%s).count)", val)
}

func (e *fileEmitter) emitCELFormatCall(node *valir.CallExpr, target string, ctx celCtx) celRes {
	fmtNS := e.rt("EVFormats")
	if len(node.Args) == 1 {
		if le, ok := node.Args[0].(*valir.ListExpr); ok {
			fArgs := make([]string, 0, len(le.Elems)+1)
			fArgs = append(fArgs, target)
			for _, el := range le.Elems {
				fArgs = append(fArgs, e.emitExpr(el, ctx).code)
			}

			return celRes{code: fmt.Sprintf("try %s.celFormat(%s)", fmtNS, strings.Join(fArgs, ", ")), throws: true}
		}
	}

	return celRes{code: fmt.Sprintf("try %s.celFormat(%s)", fmtNS, target), throws: true}
}

func (e *fileEmitter) emitValidatorCall(
	node *valir.CallExpr,
	target string,
	args []celRes,
	baseThrows bool,
	ctx celCtx,
) (celRes, bool) {
	fmtNS := e.rt("EVFormats")
	simpleMap := map[string]string{
		fnIsEmail:    fnIsEmail,
		fnIsHostname: fnIsHostname,
		"isUri":      "isURI",
		"isUriRef":   "isURIRef",
	}
	if rtFn, ok := simpleMap[node.Function]; ok {
		return celRes{code: fmt.Sprintf("%s.%s(%s)", fmtNS, rtFn, target), throws: baseThrows}, true
	}

	return e.emitParamValidatorCall(node, target, args, baseThrows, ctx)
}

func (e *fileEmitter) emitParamValidatorCall(
	node *valir.CallExpr,
	target string,
	args []celRes,
	baseThrows bool,
	ctx celCtx,
) (celRes, bool) {
	fmtNS := e.rt("EVFormats")
	switch node.Function {
	case "isIp":
		if len(args) == 1 {
			return celRes{code: fmt.Sprintf("%s.isIPVersion(%s, %s)", fmtNS, target, args[0].code), throws: baseThrows}, true
		}

		return celRes{code: fmt.Sprintf("%s.isIP(%s)", fmtNS, target), throws: baseThrows}, true
	case "isIpPrefix":
		return celRes{code: emitIsIPPrefixCall(fmtNS, node, target, args), throws: baseThrows}, true
	case "isHostAndPort":
		return celRes{code: fmt.Sprintf("%s.isHostAndPort(%s, %s)", fmtNS, target, args[0].code), throws: baseThrows}, true
	case "isNan":
		return celRes{code: fmt.Sprintf("(%s).isNaN", target), throws: baseThrows}, true
	case "isInf":
		sign := "Int64(0)"
		if len(args) == 1 {
			sign = args[0].code
		}

		return celRes{code: fmt.Sprintf("%s.isInfFloat64(%s, %s)", fmtNS, target, sign), throws: baseThrows}, true
	case "unique":
		return celRes{code: e.emitUniqueCall(fmtNS, node, target, ctx), throws: baseThrows}, true
	default:
		return celRes{}, false
	}
}

func emitIsIPPrefixCall(fmtNS string, node *valir.CallExpr, target string, args []celRes) string {
	ver, strict := "Int64(0)", swiftFalseLit
	switch len(args) {
	case 1:
		if node.Args[0].Type().Kind == valir.ExprKindBool {
			strict = args[0].code
		} else {
			ver = args[0].code
		}
	case celBinaryArgs:
		ver, strict = args[0].code, args[1].code
	}

	return fmt.Sprintf("%s.isIPPrefixCheck(%s, %s, %s)", fmtNS, target, ver, strict)
}

func (e *fileEmitter) emitUniqueCall(fmtNS string, node *valir.CallExpr, target string, ctx celCtx) string {
	if fd := e.resolveExprFieldDesc(node.Target, ctx).fd; fd != nil && fd.IsList() {
		return fmt.Sprintf("%s.%s(%s)", fmtNS, swiftUniqueFuncForKind(fd.Kind()), target)
	}
	if node.Target != nil && node.Target.Type().ElemType != nil {
		switch node.Target.Type().ElemType.Kind {
		case valir.ExprKindString:
			return fmt.Sprintf("%s.uniqueStrings(%s)", fmtNS, target)
		case valir.ExprKindBytes:
			return fmt.Sprintf("%s.uniqueBytes(%s)", fmtNS, target)
		case valir.ExprKindFloat64:
			return fmt.Sprintf("%s.uniqueDoubles(%s)", fmtNS, target)
		default:
		}
	}

	return fmt.Sprintf("%s.uniqueValues(%s)", fmtNS, target)
}

func (e *fileEmitter) emitCastOrTimeCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []celRes,
	baseThrows bool,
) (celRes, bool) {
	if out, ok := e.emitCastCall(node, args, baseThrows); ok {
		return out, true
	}

	return emitTimeAccessorCall(node.Function, target, targetKind, baseThrows)
}

func (e *fileEmitter) emitCastCall(node *valir.CallExpr, args []celRes, baseThrows bool) (celRes, bool) {
	if len(args) == 0 {
		return celRes{}, false
	}
	fmtNS := e.rt("EVFormats")
	argKind := node.Args[0].Type().Kind
	argCode := args[0].code

	switch node.Function {
	case "int":
		canThrow := argKind != valir.ExprKindInt64 && argKind != valir.ExprKindTimestamp

		return formatCastRes(fmtNS, "celToInt64", argCode, canThrow, baseThrows), true
	case "uint":
		canThrow := argKind != valir.ExprKindUint64

		return formatCastRes(fmtNS, "celToUInt64", argCode, canThrow, baseThrows), true
	case "double":
		canThrow := argKind == valir.ExprKindString

		return formatCastRes(fmtNS, "celToDouble", argCode, canThrow, baseThrows), true
	case "bool":
		canThrow := argKind == valir.ExprKindString

		return formatCastRes(fmtNS, "celToBool", argCode, canThrow, baseThrows), true
	case "string":
		return formatCastRes(fmtNS, "celToString", argCode, true, baseThrows), true
	case "bytes":
		return celRes{code: fmt.Sprintf("%s.celToBytes(%s)", fmtNS, argCode), throws: baseThrows}, true
	default:
		return celRes{}, false
	}
}

func formatCastRes(fmtNS, helper, argCode string, canThrow, baseThrows bool) celRes {
	call := fmt.Sprintf("%s.%s(%s)", fmtNS, helper, argCode)
	if canThrow {
		return celRes{code: "try " + call, throws: true}
	}

	return celRes{code: call, throws: baseThrows}
}

func emitTimeAccessorCall(fn, target string, targetKind valir.ExprKind, baseThrows bool) (celRes, bool) {
	if targetKind == valir.ExprKindDuration {
		durPropByName := map[string]string{
			"getHours":        "celHours",
			"getMinutes":      "celMinutes",
			"getSeconds":      "celSeconds",
			"getMilliseconds": "celMilliseconds",
		}
		if prop, ok := durPropByName[fn]; ok {
			return celRes{code: fmt.Sprintf("(%s).%s", target, prop), throws: baseThrows}, true
		}

		return celRes{}, false
	}
	tsPropByName := map[string]string{
		"getFullYear":     "fullYear",
		"getMonth":        "month",
		"getDate":         "date",
		"getDayOfWeek":    "dayOfWeek",
		"getHours":        "hours",
		"getMinutes":      "minutes",
		"getSeconds":      "secondsOfMinute",
		"getMilliseconds": "milliseconds",
	}
	if prop, ok := tsPropByName[fn]; ok {
		return celRes{code: fmt.Sprintf("(%s).%s", target, prop), throws: baseThrows}, true
	}

	return celRes{}, false
}

func (e *fileEmitter) emitComprehensionExpr(node *valir.ComprehensionExpr, ctx celCtx) celRes {
	iter := e.emitExpr(node.IterRange, ctx)
	rawVar := e.nextVar("_raw")
	loopVar := "_cel_" + node.IterVar
	iterHeader, bindStmt := e.buildComprehensionIter(node.IterRange, iter.code, rawVar, loopVar, ctx)

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(node.Predicate, ctx)
		body := fmt.Sprintf("%s { %s; if !(%s) { return false } }; return true", iterHeader, bindStmt, pred.code)

		return wrapIIFE("Bool", body, iter.throws || pred.throws)
	case valir.ComprehensionExists:
		pred := e.emitExpr(node.Predicate, ctx)
		body := fmt.Sprintf("%s { %s; if %s { return true } }; return false", iterHeader, bindStmt, pred.code)

		return wrapIIFE("Bool", body, iter.throws || pred.throws)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(node.Predicate, ctx)
		cntVar := e.nextVar("_c")
		body := fmt.Sprintf("var %s = 0; %s { %s; if %s { %s += 1 } }; return %s == 1",
			cntVar, iterHeader, bindStmt, pred.code, cntVar, cntVar)

		return wrapIIFE("Bool", body, iter.throws || pred.throws)
	case valir.ComprehensionFilter, valir.ComprehensionMap:
		return e.emitListComprehension(node, loopVar, iterHeader, bindStmt, iter.throws, ctx)
	default:
		return celRes{code: swiftFalseLit}
	}
}

func wrapIIFE(retType, body string, throws bool) celRes {
	if throws {
		return celRes{
			code:   fmt.Sprintf("try ({ () throws -> %s in %s }())", retType, body),
			throws: true,
		}
	}

	return celRes{
		code:   fmt.Sprintf("({ () -> %s in %s }())", retType, body),
		throws: false,
	}
}

func (e *fileEmitter) buildComprehensionIter(
	iterRange valir.Expr,
	iterCode, rawVar, loopVar string,
	ctx celCtx,
) (string, string) {
	fd := e.resolveExprFieldDesc(iterRange, ctx).fd
	if iterRange.Type().Kind == valir.ExprKindMap {
		header := fmt.Sprintf("for %s in (%s).keys", rawVar, iterCode)
		conv := rawVar
		if fd != nil && fd.IsMap() {
			conv = coerceScalarKindToCEL(rawVar, fd.MapKey().Kind())
		}

		return header, fmt.Sprintf("let %s = %s; _ = %s", loopVar, conv, loopVar)
	}
	header := fmt.Sprintf("for %s in %s", rawVar, iterCode)
	conv := rawVar
	if fd != nil && fd.IsList() {
		conv = e.coerceSingleFieldValToCEL(rawVar, fd)
	}

	return header, fmt.Sprintf("let %s = %s; _ = %s", loopVar, conv, loopVar)
}

func (e *fileEmitter) emitListComprehension(
	node *valir.ComprehensionExpr,
	loopVar, iterHeader, bindStmt string,
	iterThrows bool,
	ctx celCtx,
) celRes {
	elemSwift := swiftTypeAny
	if node.ValType.ElemType != nil {
		elemSwift = e.irTypeToSwift(*node.ValType.ElemType)
	}
	retType := "[" + elemSwift + "]"
	outVar := e.nextVar("_out")

	if node.Kind == valir.ComprehensionFilter {
		pred := e.emitExpr(node.Predicate, ctx)
		body := fmt.Sprintf("var %s: %s = []; %s { %s; if %s { %s.append(%s) } }; return %s",
			outVar, retType, iterHeader, bindStmt, pred.code, outVar, loopVar, outVar)

		return wrapIIFE(retType, body, iterThrows || pred.throws)
	}
	tr := e.emitExpr(node.Transform, ctx)
	if node.Predicate != nil {
		pred := e.emitExpr(node.Predicate, ctx)
		body := fmt.Sprintf("var %s: %s = []; %s { %s; if %s { %s.append(%s) } }; return %s",
			outVar, retType, iterHeader, bindStmt, pred.code, outVar, tr.code, outVar)

		return wrapIIFE(retType, body, iterThrows || tr.throws || pred.throws)
	}
	body := fmt.Sprintf("var %s: %s = []; %s { %s; %s.append(%s) }; return %s",
		outVar, retType, iterHeader, bindStmt, outVar, tr.code, outVar)

	return wrapIIFE(retType, body, iterThrows || tr.throws)
}

func (e *fileEmitter) irTypeToSwift(exprType valir.ExprType) string {
	primitiveByKind := map[valir.ExprKind]string{
		valir.ExprKindBool:      "Bool",
		valir.ExprKindInt64:     "Int64",
		valir.ExprKindEnum:      "Int64",
		valir.ExprKindUint64:    "UInt64",
		valir.ExprKindFloat64:   "Double",
		valir.ExprKindString:    swiftTypeString,
		valir.ExprKindBytes:     "Data",
		valir.ExprKindDuration:  e.rt("EVDuration"),
		valir.ExprKindTimestamp: e.rt("EVTimestamp"),
	}
	if prim, ok := primitiveByKind[exprType.Kind]; ok {
		return prim
	}

	return e.irCompositeTypeToSwift(exprType)
}

func (e *fileEmitter) irCompositeTypeToSwift(exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindMessage:
		if md := e.idx.msgDescByFullName[exprType.MessageName]; md != nil {
			return MessageTypeName(md)
		}

		return swiftTypeAny
	case valir.ExprKindList:
		if exprType.ElemType != nil {
			return "[" + e.irTypeToSwift(*exprType.ElemType) + "]"
		}

		return "[" + swiftTypeAny + "]"
	case valir.ExprKindMap:
		kt, vt := swiftTypeString, swiftTypeAny
		if exprType.KeyType != nil {
			kt = e.irTypeToSwift(*exprType.KeyType)
		}
		if exprType.ElemType != nil {
			vt = e.irTypeToSwift(*exprType.ElemType)
		}

		return fmt.Sprintf("[%s: %s]", kt, vt)
	default:
		return swiftTypeAny
	}
}
