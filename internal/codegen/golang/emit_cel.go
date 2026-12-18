package golang

import (
	"fmt"
	"strconv"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

const (
	celBinaryArgs  = 2
	celTernaryArgs = 3
)

func (e *fileEmitter) emitCELCheck(
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
	cr *valir.CELRule,
	forKey bool,
) {
	gen := e.g
	code := cr.Code
	if code == "" {
		code, _ = valir.ResolveCode(e.irFile.CodePrefix, "", nil, cr.ID)
	}
	rp := cr.RulePathSpec
	if rp != "" {
		rp = e.rulePathPrefix + rp
	}
	exprStr := e.emitExpr(cr.Compiled, thisVar, thisMsg, thisFD)
	if cr.Compiled.Type().Kind == valir.ExprKindString {
		msgVar := e.nextVar("_celMsg")
		gen.P("\tif ", msgVar, " := ", exprStr, "; ", msgVar, " != \"\" {")
		gen.P("\t\tif st.AddViolation(", strconv.Quote(cr.ID), ", ", strconv.Quote(rp), ", ",
			strconv.Quote(code), ", ", msgVar, ", ", forKey, ", ", cr.Shadow, ") { return }")
		gen.P("\t}")

		return
	}
	msg := cr.Message
	if msg == "" {
		msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
	}
	gen.P("\tif !(", exprStr, ") {")
	gen.P("\t\tif st.AddViolation(", strconv.Quote(cr.ID), ", ", strconv.Quote(rp), ", ",
		strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", cr.Shadow, ") { return }")
	gen.P("\t}")
}

func (e *fileEmitter) emitExpr(
	expr valir.Expr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	switch node := expr.(type) {
	case *valir.LiteralExpr:
		return e.emitLiteralExpr(node)
	case *valir.IdentExpr:
		return e.emitIdentExpr(node, thisVar)
	case *valir.SelectExpr:
		return e.emitSelectExpr(node, thisVar, thisMsg, thisFD)
	case *valir.IndexExpr:
		return e.emitIndexExpr(node, thisVar, thisMsg, thisFD)
	case *valir.UnaryExpr:
		return e.emitUnaryExpr(node, thisVar, thisMsg, thisFD)
	case *valir.BinaryExpr:
		return e.emitBinaryExpr(node, thisVar, thisMsg, thisFD)
	case *valir.TernaryExpr:
		return e.emitTernaryExpr(node, thisVar, thisMsg, thisFD)
	case *valir.ListExpr:
		return e.emitListExpr(node, thisVar, thisMsg, thisFD)
	case *valir.MapExpr:
		return e.emitMapExpr(node, thisVar, thisMsg, thisFD)
	case *valir.CallExpr:
		return e.emitCallExpr(node, thisVar, thisMsg, thisFD)
	case *valir.ComprehensionExpr:
		return e.emitComprehensionExpr(node, thisVar, thisMsg, thisFD)
	default:
		return goFalseLiteral
	}
}

func (e *fileEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	gen := e.g
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		return strconv.FormatBool(node.BoolVal)
	case valir.ExprKindInt64:
		return fmt.Sprintf("int64(%d)", node.IntVal)
	case valir.ExprKindUint64:
		return fmt.Sprintf("uint64(%d)", node.UintVal)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("float64(%s)", strconv.FormatFloat(node.FloatVal, 'g', -1, 64))
	case valir.ExprKindString:
		return strconv.Quote(node.StringVal)
	case valir.ExprKindBytes:
		return bytesLit(node.BytesVal)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s(%d)", stdIdent(gen, timePkgPath, "Duration"), int64(node.DurationVal))
	case valir.ExprKindTimestamp:
		return timeLit(gen, node.TimestampVal)
	case valir.ExprKindNull:
		return goNilLiteral
	default:
		return goNilLiteral
	}
}

func (e *fileEmitter) emitIdentExpr(node *valir.IdentExpr, thisVar string) string {
	switch node.Name {
	case "this":
		return e.coerceToCELGoType(thisVar, node.ValType)
	case "now":
		return "st.Now()"
	default:
		return e.coerceToCELGoType("_cel_"+node.Name, node.ValType)
	}
}

func (e *fileEmitter) emitSelectExpr(
	node *valir.SelectExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	gen := e.g
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	pf := e.lookupProtogenField(node.Operand.Type().MessageName, node.FieldName)
	if pf == nil {
		goName := protoFieldToGoName(node.FieldName)
		if node.TestOnly {
			return fmt.Sprintf("(%s != nil && %s.Get%s() != nil)", opCode, opCode, goName)
		}

		return fmt.Sprintf("%s.Get%s()", opCode, goName)
	}
	if node.TestOnly {
		return fmt.Sprintf("(%s != nil && %s)", opCode, e.acc.HasField(gen, opCode, pf))
	}
	rawRead := e.acc.ReadField(opCode, pf)
	if converted, ok := e.emitWellKnownSelectRead(rawRead, pf.Desc); ok {
		return converted
	}

	return e.coerceFieldRead(rawRead, pf.Desc)
}

func (e *fileEmitter) emitWellKnownSelectRead(rawRead string, fd protoreflect.FieldDescriptor) (string, bool) {
	if fd.Kind() != protoreflect.MessageKind || fd.Message() == nil {
		return "", false
	}
	gen := e.g
	switch string(fd.Message().FullName()) {
	case "google.protobuf.Timestamp":
		tIdent := stdIdent(gen, timePkgPath, "Time")

		return fmt.Sprintf("func() %s { if _t := %s; _t != nil { return _t.AsTime() }; return %s{} }()", tIdent, rawRead, tIdent), true
	case "google.protobuf.Duration":
		dIdent := stdIdent(gen, timePkgPath, "Duration")

		return fmt.Sprintf("func() %s { if _d := %s; _d != nil { return _d.AsDuration() }; return 0 }()", dIdent, rawRead), true
	case "google.protobuf.BoolValue", "google.protobuf.StringValue", "google.protobuf.BytesValue":
		return rawRead + ".GetValue()", true
	case "google.protobuf.Int32Value", "google.protobuf.Int64Value":
		return fmt.Sprintf("int64(%s.GetValue())", rawRead), true
	case "google.protobuf.UInt32Value", "google.protobuf.UInt64Value":
		return fmt.Sprintf("uint64(%s.GetValue())", rawRead), true
	case "google.protobuf.FloatValue", "google.protobuf.DoubleValue":
		return fmt.Sprintf("float64(%s.GetValue())", rawRead), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitIndexExpr(
	node *valir.IndexExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	idxCode := e.emitExpr(node.Index, thisVar, thisMsg, thisFD)
	if node.Operand.Type().Kind == valir.ExprKindMap {
		idxCode = e.coerceMapKeyExpr(idxCode, node.Operand, thisFD)

		return e.coerceToCELGoType(fmt.Sprintf("%s[%s]", opCode, idxCode), node.ValType)
	}

	return e.coerceToCELGoType(fmt.Sprintf("%s[int(%s)]", opCode, idxCode), node.ValType)
}

func (e *fileEmitter) emitUnaryExpr(
	node *valir.UnaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	if node.Op == valir.UnaryNot {
		return fmt.Sprintf("!(%s)", opCode)
	}

	return fmt.Sprintf("-(%s)", opCode)
}

func (e *fileEmitter) emitTernaryExpr(
	node *valir.TernaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	cond := e.emitExpr(node.Cond, thisVar, thisMsg, thisFD)
	tb := e.emitExpr(node.TrueBranch, thisVar, thisMsg, thisFD)
	fb := e.emitExpr(node.FalseBranch, thisVar, thisMsg, thisFD)
	retType := e.irTypeToGo(node.ValType)

	return fmt.Sprintf("func() %s { if %s { return %s }; return %s }()", retType, cond, tb, fb)
}

func (e *fileEmitter) emitListExpr(
	node *valir.ListExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	elemType := goAnyType
	if node.ValType.ElemType != nil {
		elemType = e.irTypeToGo(*node.ValType.ElemType)
	}
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		parts[idx] = e.emitExpr(el, thisVar, thisMsg, thisFD)
	}

	return fmt.Sprintf("[]%s{%s}", elemType, joinComma(parts))
}

func (e *fileEmitter) emitMapExpr(
	node *valir.MapExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	kt, vt := goAnyType, goAnyType
	if node.ValType.KeyType != nil {
		kt = e.irTypeToGo(*node.ValType.KeyType)
	}
	if node.ValType.ElemType != nil {
		vt = e.irTypeToGo(*node.ValType.ElemType)
	}
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		keyExpr := e.emitExpr(ent.Key, thisVar, thisMsg, thisFD)
		valExpr := e.emitExpr(ent.Value, thisVar, thisMsg, thisFD)
		parts[idx] = fmt.Sprintf("%s: %s", keyExpr, valExpr)
	}

	return fmt.Sprintf("map[%s]%s{%s}", kt, vt, joinComma(parts))
}

func (e *fileEmitter) coerceMapKeyExpr(idxCode string, mapExpr valir.Expr, thisFD protoreflect.FieldDescriptor) string {
	var fd protoreflect.FieldDescriptor
	switch expr := mapExpr.(type) {
	case *valir.IdentExpr:
		if expr.Name == "this" {
			fd = thisFD
		}
	case *valir.SelectExpr:
		if pf := e.lookupProtogenField(expr.Operand.Type().MessageName, expr.FieldName); pf != nil {
			fd = pf.Desc
		}
	}
	if fd == nil || !fd.IsMap() {
		return idxCode
	}
	switch fd.MapKey().Kind() {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return fmt.Sprintf("int32(%s)", idxCode)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return fmt.Sprintf("uint32(%s)", idxCode)
	default:
		return idxCode
	}
}

func (e *fileEmitter) emitBinaryExpr(
	node *valir.BinaryExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	left := e.emitExpr(node.Left, thisVar, thisMsg, thisFD)
	right := e.emitExpr(node.Right, thisVar, thisMsg, thisFD)
	lk, rk := node.Left.Type().Kind, node.Right.Type().Kind

	if out, ok := emitTemporalBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out
	}
	if out, ok := e.emitBytesBinaryExpr(node.Op, lk, rk, left, right); ok {
		return out
	}
	if out, ok := e.emitInBinaryExpr(node, lk, rk, left, right, thisFD); ok {
		return out
	}

	opStr := map[valir.BinaryOp]string{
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
	}[node.Op]

	return fmt.Sprintf("((%s) %s (%s))", left, opStr, right)
}

func emitTemporalBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	if lk == valir.ExprKindTimestamp && rk == valir.ExprKindTimestamp {
		switch op {
		case valir.BinaryEq:
			return fmt.Sprintf("(%s).Equal(%s)", left, right), true
		case valir.BinaryNeq:
			return fmt.Sprintf("!(%s).Equal(%s)", left, right), true
		case valir.BinaryLt:
			return fmt.Sprintf("(%s).Before(%s)", left, right), true
		case valir.BinaryLte:
			return fmt.Sprintf("!(%s).After(%s)", left, right), true
		case valir.BinaryGt:
			return fmt.Sprintf("(%s).After(%s)", left, right), true
		case valir.BinaryGte:
			return fmt.Sprintf("!(%s).Before(%s)", left, right), true
		case valir.BinarySub:
			return fmt.Sprintf("(%s).Sub(%s)", left, right), true
		default:
			return "", false
		}
	}
	if lk == valir.ExprKindTimestamp && rk == valir.ExprKindDuration {
		switch op {
		case valir.BinaryAdd:
			return fmt.Sprintf("(%s).Add(%s)", left, right), true
		case valir.BinarySub:
			return fmt.Sprintf("(%s).Add(-(%s))", left, right), true
		default:
			return "", false
		}
	}
	if lk == valir.ExprKindDuration && rk == valir.ExprKindTimestamp && op == valir.BinaryAdd {
		return fmt.Sprintf("(%s).Add(%s)", right, left), true
	}

	return "", false
}

func (e *fileEmitter) emitBytesBinaryExpr(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	if lk != valir.ExprKindBytes || rk != valir.ExprKindBytes {
		return "", false
	}
	switch op {
	case valir.BinaryEq:
		return fmt.Sprintf("%s(%s, %s)", stdIdent(e.g, bytesPkgPath, "Equal"), left, right), true
	case valir.BinaryNeq:
		return fmt.Sprintf("!%s(%s, %s)", stdIdent(e.g, bytesPkgPath, "Equal"), left, right), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitInBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if node.Op != valir.BinaryIn {
		return "", false
	}
	if rk == valir.ExprKindMap {
		keyExpr := e.coerceMapKeyExpr(left, node.Right, thisFD)

		return fmt.Sprintf("func() bool { _, _ok := (%s)[%s]; return _ok }()", right, keyExpr), true
	}
	if rk == valir.ExprKindList {
		if lk == valir.ExprKindBytes {
			eqIdent := stdIdent(e.g, bytesPkgPath, "Equal")

			return fmt.Sprintf("func() bool { for _, _el := range %s { if %s(_el, %s) { return true } }; return false }()",
				right, eqIdent, left), true
		}
		elExpr := e.coerceToCELGoType("_el", node.Left.Type())

		return fmt.Sprintf("func() bool { for _, _el := range %s { if (%s) == (%s) { return true } }; return false }()",
			right, elExpr, left), true
	}

	return "", false
}

func (e *fileEmitter) emitCallExpr(
	node *valir.CallExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	var target string
	var targetKind valir.ExprKind
	if node.Target != nil {
		target = e.emitExpr(node.Target, thisVar, thisMsg, thisFD)
		targetKind = node.Target.Type().Kind
	}
	args := make([]string, len(node.Args))
	for idx, arg := range node.Args {
		args[idx] = e.emitExpr(arg, thisVar, thisMsg, thisFD)
	}

	if out, ok := e.emitStringCall(node, target, targetKind, args, thisVar, thisMsg, thisFD); ok {
		return out
	}
	if out, ok := e.emitValidatorCall(node, target, args); ok {
		return out
	}
	if out, ok := e.emitCastOrTimeCall(node, target, targetKind, args); ok {
		return out
	}

	return goFalseLiteral
}

func (e *fileEmitter) emitStringCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if out, ok := e.emitSimpleStringMethodCall(node.Function, target, args); ok {
		return out, true
	}
	gen := e.g
	switch node.Function {
	case "size":
		val, vk := target, targetKind
		if val == "" && len(args) == 1 {
			val, vk = args[0], node.Args[0].Type().Kind
		}
		if vk == valir.ExprKindString {
			return fmt.Sprintf("int64(%s(%s))", rtIdent(gen, "UTF8Len"), val), true
		}

		return fmt.Sprintf("int64(len(%s))", val), true
	case "matches":
		subj := target
		if subj == "" && len(args) >= 1 {
			subj = args[0]
		}

		return fmt.Sprintf("%s.MatchString(%s)", e.reVar(node.RegexAssetID), subj), true
	case "split":
		if len(args) == celBinaryArgs {
			return fmt.Sprintf("%s(%s, %s, int(%s))", stdIdent(gen, stringsPkgPath, "SplitN"), target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s(%s, %s)", stdIdent(gen, stringsPkgPath, "Split"), target, args[0]), true
	case "replace":
		if len(args) == celTernaryArgs {
			return fmt.Sprintf("%s(%s, %s, %s, int(%s))",
				stdIdent(gen, stringsPkgPath, "Replace"), target, args[0], args[1], args[2]), true
		}

		return fmt.Sprintf("%s(%s, %s, %s)", stdIdent(gen, stringsPkgPath, "ReplaceAll"), target, args[0], args[1]), true
	case "format":
		return e.emitCELFormatCall(node, target, thisVar, thisMsg, thisFD), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitSimpleStringMethodCall(fn, target string, args []string) (string, bool) {
	gen := e.g
	switch fn {
	case "contains":
		return fmt.Sprintf("%s(%s, %s)", stdIdent(gen, stringsPkgPath, "Contains"), target, args[0]), true
	case "startsWith":
		return fmt.Sprintf("%s(%s, %s)", stdIdent(gen, stringsPkgPath, "HasPrefix"), target, args[0]), true
	case "endsWith":
		return fmt.Sprintf("%s(%s, %s)", stdIdent(gen, stringsPkgPath, "HasSuffix"), target, args[0]), true
	case "lowerAscii":
		return fmt.Sprintf("%s(%s)", stdIdent(gen, stringsPkgPath, "ToLower"), target), true
	case "upperAscii":
		return fmt.Sprintf("%s(%s)", stdIdent(gen, stringsPkgPath, "ToUpper"), target), true
	case "trim":
		return fmt.Sprintf("%s(%s)", stdIdent(gen, stringsPkgPath, "TrimSpace"), target), true
	case "indexOf":
		return fmt.Sprintf("int64(%s(%s, %s))", stdIdent(gen, stringsPkgPath, "Index"), target, args[0]), true
	case "lastIndexOf":
		return fmt.Sprintf("int64(%s(%s, %s))", stdIdent(gen, stringsPkgPath, "LastIndex"), target, args[0]), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitCELFormatCall(
	node *valir.CallExpr,
	target string,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	gen := e.g
	if len(node.Args) == 1 {
		if le, ok := node.Args[0].(*valir.ListExpr); ok {
			fArgs := make([]string, 0, len(le.Elems)+1)
			fArgs = append(fArgs, target)
			for _, el := range le.Elems {
				fArgs = append(fArgs, e.emitExpr(el, thisVar, thisMsg, thisFD))
			}

			return fmt.Sprintf("%s(%s)", rtIdent(gen, "CELFormat"), joinComma(fArgs))
		}
	}

	return fmt.Sprintf("%s(%s)", rtIdent(gen, "CELFormat"), target)
}

func (e *fileEmitter) emitValidatorCall(node *valir.CallExpr, target string, args []string) (string, bool) {
	gen := e.g
	switch node.Function {
	case "isEmail":
		return fmt.Sprintf("%s(%s)", rtIdent(gen, "IsEmail"), target), true
	case "isHostname":
		return fmt.Sprintf("%s(%s)", rtIdent(gen, "IsHostname"), target), true
	case "isIp":
		if len(args) == 1 {
			return fmt.Sprintf("%s(%s, %s)", rtIdent(gen, "IsIPVersion"), target, args[0]), true
		}

		return fmt.Sprintf("%s(%s)", rtIdent(gen, "IsIP"), target), true
	case "isIpPrefix":
		return e.emitIsIPPrefixCall(node, target, args), true
	case "isUri":
		return fmt.Sprintf("%s(%s)", rtIdent(gen, "IsURI"), target), true
	case "isUriRef":
		return fmt.Sprintf("%s(%s)", rtIdent(gen, "IsURIRef"), target), true
	case "isHostAndPort":
		return fmt.Sprintf("%s(%s, %s)", rtIdent(gen, "IsHostAndPort"), target, args[0]), true
	case "isNan":
		return fmt.Sprintf("%s(%s)", stdIdent(gen, mathPkgPath, "IsNaN"), target), true
	case "isInf":
		sign := "0"
		if len(args) == 1 {
			sign = args[0]
		}

		return fmt.Sprintf("%s(%s, %s)", rtIdent(gen, "IsInfFloat64"), target, sign), true
	case "unique":
		if node.Target != nil && node.Target.Type().ElemType != nil && node.Target.Type().ElemType.Kind == valir.ExprKindBytes {
			return fmt.Sprintf("%s(%s)", rtIdent(gen, "UniqueBytes"), target), true
		}

		return fmt.Sprintf("%s(%s)", rtIdent(gen, "UniqueComparable"), target), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := "0", goFalseLiteral
	switch len(args) {
	case 1:
		if node.Args[0].Type().Kind == valir.ExprKindBool {
			strict = args[0]
		} else {
			ver = args[0]
		}
	case celBinaryArgs:
		ver, strict = args[0], args[1]
	}

	return fmt.Sprintf("%s(%s, %s, %s)", rtIdent(e.g, "IsIPPrefixCheck"), target, ver, strict)
}

func (e *fileEmitter) emitCastOrTimeCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) (string, bool) {
	gen := e.g
	switch node.Function {
	case "int":
		if len(node.Args) == 1 && node.Args[0].Type().Kind == valir.ExprKindTimestamp {
			return fmt.Sprintf("(%s).Unix()", args[0]), true
		}

		return fmt.Sprintf("int64(%s)", args[0]), true
	case "uint":
		return fmt.Sprintf("uint64(%s)", args[0]), true
	case "double":
		return fmt.Sprintf("float64(%s)", args[0]), true
	case "string":
		if len(node.Args) == 1 && node.Args[0].Type().Kind == valir.ExprKindBytes {
			return fmt.Sprintf("string(%s)", args[0]), true
		}

		return fmt.Sprintf("%s(%s)", stdIdent(gen, fmtPkgPath, "Sprint"), args[0]), true
	case "bytes":
		return fmt.Sprintf("[]byte(%s)", args[0]), true
	case "getSeconds":
		if targetKind == valir.ExprKindDuration {
			return fmt.Sprintf("int64((%s) / %s)", target, stdIdent(gen, timePkgPath, "Second")), true
		}

		return fmt.Sprintf("int64((%s).Second())", target), true
	case "getMinutes":
		if targetKind == valir.ExprKindDuration {
			return fmt.Sprintf("int64((%s) / %s)", target, stdIdent(gen, timePkgPath, "Minute")), true
		}

		return fmt.Sprintf("int64((%s).Minute())", target), true
	case "getHours":
		if targetKind == valir.ExprKindDuration {
			return fmt.Sprintf("int64((%s) / %s)", target, stdIdent(gen, timePkgPath, "Hour")), true
		}

		return fmt.Sprintf("int64((%s).Hour())", target), true
	case "getFullYear":
		return fmt.Sprintf("int64((%s).Year())", target), true
	case "getMonth":
		return fmt.Sprintf("int64((%s).Month() - 1)", target), true
	case "getDate":
		return fmt.Sprintf("int64((%s).Day())", target), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitComprehensionExpr(
	node *valir.ComprehensionExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	iterCode := e.emitExpr(node.IterRange, thisVar, thisMsg, thisFD)
	loopVar := "_cel_" + node.IterVar
	rangeHeader := fmt.Sprintf("for _, %s := range %s", loopVar, iterCode)
	if node.IterRange.Type().Kind == valir.ExprKindMap {
		rangeHeader = fmt.Sprintf("for %s := range %s", loopVar, iterCode)
	}

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("func() bool { %s { if !(%s) { return false } }; return true }()", rangeHeader, pred)
	case valir.ComprehensionExists:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("func() bool { %s { if %s { return true } }; return false }()", rangeHeader, pred)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("func() bool { _c := 0; %s { if %s { _c++ } }; return _c == 1 }()", rangeHeader, pred)
	case valir.ComprehensionFilter, valir.ComprehensionMap:
		return e.emitListComprehension(node, loopVar, rangeHeader, thisVar, thisMsg, thisFD)
	default:
		return goFalseLiteral
	}
}

func (e *fileEmitter) emitListComprehension(
	node *valir.ComprehensionExpr,
	loopVar, rangeHeader, thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	elemType := goAnyType
	if node.ValType.ElemType != nil {
		elemType = e.irTypeToGo(*node.ValType.ElemType)
	}
	if node.Kind == valir.ComprehensionFilter {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)
		itemVal := loopVar
		if node.ValType.ElemType != nil {
			itemVal = e.coerceToCELGoType(loopVar, *node.ValType.ElemType)
		}

		return fmt.Sprintf("func() []%s { var _out []%s; %s { if %s { _out = append(_out, %s) } }; return _out }()",
			elemType, elemType, rangeHeader, pred, itemVal)
	}
	tr := e.emitExpr(node.Transform, thisVar, thisMsg, thisFD)
	if node.Predicate != nil {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("func() []%s { var _out []%s; %s { if %s { _out = append(_out, %s) } }; return _out }()",
			elemType, elemType, rangeHeader, pred, tr)
	}

	return fmt.Sprintf("func() []%s { var _out []%s; %s { _out = append(_out, %s) }; return _out }()",
		elemType, elemType, rangeHeader, tr)
}

func (e *fileEmitter) lookupProtogenField(msgFullName, fieldName string) *protogen.Field {
	pm := e.msgByFullName[msgFullName]
	if pm == nil {
		return nil
	}
	for _, pf := range pm.Fields {
		if string(pf.Desc.Name()) == fieldName {
			return pf
		}
	}

	return nil
}

func (e *fileEmitter) coerceFieldRead(rawRead string, fd protoreflect.FieldDescriptor) string {
	if fd.IsList() || fd.IsMap() {
		return rawRead
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.EnumKind:
		return fmt.Sprintf("int64(%s)", rawRead)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return fmt.Sprintf("uint64(%s)", rawRead)
	case protoreflect.FloatKind:
		return fmt.Sprintf("float64(%s)", rawRead)
	default:
		return rawRead
	}
}

func (e *fileEmitter) coerceToCELGoType(val string, exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindInt64:
		return fmt.Sprintf("int64(%s)", val)
	case valir.ExprKindUint64:
		return fmt.Sprintf("uint64(%s)", val)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("float64(%s)", val)
	case valir.ExprKindTimestamp:
		tIdent := stdIdent(e.g, timePkgPath, "Time")

		return fmt.Sprintf("func() %s { if %s != nil { return (%s).AsTime() }; return %s{} }()", tIdent, val, val, tIdent)
	case valir.ExprKindDuration:
		dIdent := stdIdent(e.g, timePkgPath, "Duration")

		return fmt.Sprintf("func() %s { if %s != nil { return (%s).AsDuration() }; return 0 }()", dIdent, val, val)
	default:
		return val
	}
}

func (e *fileEmitter) irTypeToGo(exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindBool:
		return "bool"
	case valir.ExprKindInt64:
		return "int64"
	case valir.ExprKindUint64:
		return "uint64"
	case valir.ExprKindFloat64:
		return "float64"
	case valir.ExprKindString:
		return "string"
	case valir.ExprKindBytes:
		return "[]byte"
	case valir.ExprKindDuration:
		return stdIdent(e.g, timePkgPath, "Duration")
	case valir.ExprKindTimestamp:
		return stdIdent(e.g, timePkgPath, "Time")
	case valir.ExprKindList:
		if exprType.ElemType != nil {
			return "[]" + e.irTypeToGo(*exprType.ElemType)
		}

		return "[]any"
	case valir.ExprKindMap:
		kt, vt := goAnyType, goAnyType
		if exprType.KeyType != nil {
			kt = e.irTypeToGo(*exprType.KeyType)
		}
		if exprType.ElemType != nil {
			vt = e.irTypeToGo(*exprType.ElemType)
		}

		return "map[" + kt + "]" + vt
	default:
		return goAnyType
	}
}

func protoFieldToGoName(str string) string {
	var out []byte
	upper := true
	for idx := range len(str) {
		ch := str[idx]
		if ch == '_' {
			upper = true

			continue
		}
		if upper && ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		upper = false
		out = append(out, ch)
	}

	return string(out)
}
