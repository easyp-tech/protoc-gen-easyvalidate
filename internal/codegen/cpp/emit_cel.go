package cpp

import (
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func (e *fileEmitter) emitCELCheck(
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
	cr *valir.CELRule,
	forKey bool,
) {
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
		msgVar := e.nextVar("_cel_msg")
		e.src.Line("{")
		e.src.Indent()
		e.src.Linef("const auto %s = %s;", msgVar, exprStr)
		e.src.Line("if (st.HasRuntimeError()) { return; }")
		e.src.Linef("if (!std::string_view(%s).empty()) {", msgVar)
		e.src.Indent()
		e.src.Linef("if (st.AddViolation(%s, %s, %s, std::string_view(%s), %t, %t)) { return; }",
			cppStringViewLit(cr.ID), cppStringViewLit(rp), cppStringViewLit(code), msgVar, forKey, cr.Shadow)
		e.src.Dedent()
		e.src.Line("}")
		e.src.Dedent()
		e.src.Line("}")

		return
	}

	msg := cr.Message
	if msg == "" {
		msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
	}
	okVar := e.nextVar("_cel_ok")
	e.src.Line("{")
	e.src.Indent()
	e.src.Linef("const bool %s = %s;", okVar, exprStr)
	e.src.Line("if (st.HasRuntimeError()) { return; }")
	e.src.Linef("if (!%s) {", okVar)
	e.src.Indent()
	e.src.Linef("if (st.AddViolation(%s, %s, %s, %s, %t, %t)) { return; }",
		cppStringViewLit(cr.ID), cppStringViewLit(rp), cppStringViewLit(code), cppStringViewLit(msg), forKey, cr.Shadow)
	e.src.Dedent()
	e.src.Line("}")
	e.src.Dedent()
	e.src.Line("}")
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
	default:
		return e.emitCompositeExpr(expr, thisVar, thisMsg, thisFD)
	}
}

func (e *fileEmitter) emitCompositeExpr(
	expr valir.Expr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	switch node := expr.(type) {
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
		return cppFalseLit
	}
}

func (e *fileEmitter) emitLiteralExpr(node *valir.LiteralExpr) string {
	switch node.ValType.Kind {
	case valir.ExprKindBool:
		return strconv.FormatBool(node.BoolVal)
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return formatCPPInt64Lit(node.IntVal)
	case valir.ExprKindUint64:
		return formatCPPUint64Lit(node.UintVal)
	case valir.ExprKindFloat64:
		return formatCPPFloat64Lit(node.FloatVal)
	case valir.ExprKindString:
		return cppStringViewLit(node.StringVal)
	case valir.ExprKindBytes:
		return cppBytesViewLit(node.BytesVal)
	case valir.ExprKindDuration:
		return durationNanoTimeExpr(node.DurationVal)
	case valir.ExprKindTimestamp:
		return timeNanoTimeExpr(node.TimestampVal)
	default:
		return cppNullLit
	}
}

func (e *fileEmitter) emitIdentExpr(node *valir.IdentExpr, thisVar string) string {
	switch node.Name {
	case cppThisIdent:
		return e.coerceThisToCEL(thisVar, node.ValType)
	case "now":
		return "st.Now()"
	default:
		return "_cel_" + node.Name
	}
}

func (e *fileEmitter) coerceThisToCEL(thisVar string, exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return fmt.Sprintf("static_cast<std::int64_t>(%s)", thisVar)
	case valir.ExprKindUint64:
		return fmt.Sprintf("static_cast<std::uint64_t>(%s)", thisVar)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("static_cast<double>(%s)", thisVar)
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s::TimestampToNanoTime(%s)", cppRuntimeNS, thisVar)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s::DurationToNanoTime(%s)", cppRuntimeNS, thisVar)
	case valir.ExprKindMessage:
		return "(&(" + thisVar + "))"
	default:
		return thisVar
	}
}

func (e *fileEmitter) emitSelectExpr(
	node *valir.SelectExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	parentMD := e.idx.msgDescByFullName[node.Operand.Type().MessageName]
	if parentMD == nil {
		return cppFalseLit
	}
	fd := parentMD.Fields().ByName(protoreflect.Name(node.FieldName))
	if fd == nil {
		return cppFalseLit
	}

	// Fast path when selecting directly on top-level `this` (const Msg& reference, 0 overhead).
	if ident, ok := node.Operand.(*valir.IdentExpr); ok && ident.Name == cppThisIdent && thisVar == cppMsgParam {
		if node.TestOnly {
			return cppHasFieldExpr(cppMsgParam, fd)
		}

		return e.emitDirectSelectRead(cppMsgParam, fd)
	}

	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	if node.TestOnly {
		return fmt.Sprintf("[&]() -> bool { const auto* _m = (%s); return _m != nullptr && %s; }()",
			opCode, cppHasFieldExpr("(*_m)", fd))
	}

	return e.emitPtrSelectRead(opCode, parentMD, fd)
}

func (e *fileEmitter) emitDirectSelectRead(recv string, fd protoreflect.FieldDescriptor) string {
	fName := FieldName(fd)
	access := fmt.Sprintf("%s.%s()", recv, fName)
	if fd.IsMap() || fd.IsList() {
		return access
	}
	if isMsgOrGroup(fd.Kind()) && fd.Message() != nil {
		return e.emitMsgSelectRead(recv, fd, access)
	}

	return coerceScalarExprToCEL(access, fd.Kind())
}

func (e *fileEmitter) emitMsgSelectRead(recv string, fd protoreflect.FieldDescriptor, access string) string {
	msgName := string(fd.Message().FullName())
	switch {
	case msgName == wktTimestamp:
		return fmt.Sprintf("%s::TimestampToNanoTime(%s)", cppRuntimeNS, access)
	case msgName == wktDuration:
		return fmt.Sprintf("%s::DurationToNanoTime(%s)", cppRuntimeNS, access)
	case isWrapperMsgName(msgName):
		return coerceScalarExprToCEL(access+".value()", wrapperScalarKind(msgName))
	default:
		return fmt.Sprintf("(%s.%s() ? &(%s) : nullptr)", recv, HasFieldMethod(fd), access)
	}
}

func (e *fileEmitter) emitPtrSelectRead(
	opCode string,
	parentMD protoreflect.MessageDescriptor,
	fd protoreflect.FieldDescriptor,
) string {
	parentType := MessageQualifiedCPPName(parentMD)
	fName := FieldName(fd)
	if fd.IsMap() || fd.IsList() {
		return fmt.Sprintf("[&]() -> const auto& { const auto* _m = (%s); return (_m != nullptr ? *_m : %s::default_instance()).%s(); }()",
			opCode, parentType, fName)
	}
	if isMsgOrGroup(fd.Kind()) && fd.Message() != nil {
		msgName := string(fd.Message().FullName())
		if !isWrapperMsgName(msgName) && msgName != wktTimestamp && msgName != wktDuration {
			childType := MessageQualifiedCPPName(fd.Message())

			return fmt.Sprintf("[&]() -> const %s* { const auto* _m = (%s); return (_m != nullptr && _m->%s()) ? &_m->%s() : nullptr; }()",
				childType, opCode, HasFieldMethod(fd), fName)
		}
	}

	readOnRef := e.emitDirectSelectRead("_ref", fd)

	return fmt.Sprintf("[&]() { const auto* _m = (%s); const auto& _ref = (_m != nullptr) ? *_m : %s::default_instance(); return %s; }()",
		opCode, parentType, readOnRef)
}

func coerceScalarExprToCEL(expr string, kind protoreflect.Kind) string {
	switch kind {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.EnumKind:
		return fmt.Sprintf("static_cast<std::int64_t>(%s)", expr)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return fmt.Sprintf("static_cast<std::uint64_t>(%s)", expr)
	case protoreflect.FloatKind:
		return fmt.Sprintf("static_cast<double>(%s)", expr)
	case protoreflect.StringKind, protoreflect.BytesKind:
		return fmt.Sprintf("std::string_view(%s)", expr)
	default:
		return expr
	}
}

type protoFieldMeta struct {
	found      bool
	isMap      bool
	mapKeyKind protoreflect.Kind
	elemKind   protoreflect.Kind
}

func (e *fileEmitter) resolveProtoFieldMeta(expr valir.Expr, thisFD protoreflect.FieldDescriptor) protoFieldMeta {
	switch node := expr.(type) {
	case *valir.IdentExpr:
		if node.Name == cppThisIdent {
			return metaFromFieldDesc(thisFD)
		}
	case *valir.SelectExpr:
		if md := e.idx.msgDescByFullName[node.Operand.Type().MessageName]; md != nil {
			return metaFromFieldDesc(md.Fields().ByName(protoreflect.Name(node.FieldName)))
		}
	}

	return protoFieldMeta{}
}

func metaFromFieldDesc(fd protoreflect.FieldDescriptor) protoFieldMeta {
	if fd == nil {
		return protoFieldMeta{}
	}
	meta := protoFieldMeta{
		found:    true,
		isMap:    fd.IsMap(),
		elemKind: effectiveProtoElemKind(fd),
	}
	if fd.IsMap() {
		meta.mapKeyKind = fd.MapKey().Kind()
	}

	return meta
}

func effectiveProtoElemKind(fd protoreflect.FieldDescriptor) protoreflect.Kind {
	if fd.IsMap() && fd.MapValue() != nil {
		return fd.MapValue().Kind()
	}
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil && isWrapperMsgName(string(fd.Message().FullName())) {
		return wrapperScalarKind(string(fd.Message().FullName()))
	}

	return fd.Kind()
}

func (e *fileEmitter) emitIndexExpr(
	node *valir.IndexExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	opCode := e.emitExpr(node.Operand, thisVar, thisMsg, thisFD)
	idxCode := e.emitExpr(node.Index, thisVar, thisMsg, thisFD)
	meta := e.resolveProtoFieldMeta(node.Operand, thisFD)
	if node.Operand.Type().Kind == valir.ExprKindMap {
		keyExpr := e.coerceMapKeyExpr(idxCode, node.Operand, node.Index.Type(), thisFD)
		if node.ValType.Kind == valir.ExprKindMessage {
			return fmt.Sprintf("%s::CelIndexMapPtr(st, %s, %s)", cppRuntimeNS, opCode, keyExpr)
		}
		rawElem := fmt.Sprintf("%s::CelIndexMap(st, %s, %s)", cppRuntimeNS, opCode, keyExpr)

		return e.coerceIndexedElemToCEL(rawElem, node.ValType, meta.found)
	}
	if node.ValType.Kind == valir.ExprKindMessage {
		return fmt.Sprintf("%s::CelIndexListPtr(st, %s, %s)", cppRuntimeNS, opCode, idxCode)
	}
	rawElem := fmt.Sprintf("%s::CelIndexList(st, %s, %s)", cppRuntimeNS, opCode, idxCode)

	return e.coerceIndexedElemToCEL(rawElem, node.ValType, meta.found)
}

func (e *fileEmitter) coerceMapKeyExpr(
	keyExpr string,
	mapExpr valir.Expr,
	keyType valir.ExprType,
	thisFD protoreflect.FieldDescriptor,
) string {
	if keyType.Kind == valir.ExprKindString {
		return fmt.Sprintf("std::string(%s)", keyExpr)
	}
	meta := e.resolveProtoFieldMeta(mapExpr, thisFD)
	if meta.found && meta.isMap {
		switch meta.mapKeyKind {
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			return fmt.Sprintf("static_cast<std::int32_t>(%s)", keyExpr)
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			return fmt.Sprintf("static_cast<std::uint32_t>(%s)", keyExpr)
		default:
		}
	}

	return keyExpr
}

func (e *fileEmitter) coerceIndexedElemToCEL(elemExpr string, elemType valir.ExprType, isProtoCollection bool) string {
	switch elemType.Kind {
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return fmt.Sprintf("static_cast<std::int64_t>(%s)", elemExpr)
	case valir.ExprKindUint64:
		return fmt.Sprintf("static_cast<std::uint64_t>(%s)", elemExpr)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("static_cast<double>(%s)", elemExpr)
	case valir.ExprKindTimestamp:
		if isProtoCollection {
			return fmt.Sprintf("%s::TimestampToNanoTime(%s)", cppRuntimeNS, elemExpr)
		}

		return elemExpr
	case valir.ExprKindDuration:
		if isProtoCollection {
			return fmt.Sprintf("%s::DurationToNanoTime(%s)", cppRuntimeNS, elemExpr)
		}

		return elemExpr
	default:
		return elemExpr
	}
}

func (e *fileEmitter) coerceRefElemToCEL(varName string, elemType valir.ExprType, isProtoCollection bool) string {
	if out, ok := coerceRefScalarElemToCEL(varName, elemType.Kind); ok {
		return out
	}
	if !isProtoCollection {
		return varName
	}
	switch elemType.Kind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s::TimestampToNanoTime(%s)", cppRuntimeNS, varName)
	case valir.ExprKindDuration:
		return fmt.Sprintf("%s::DurationToNanoTime(%s)", cppRuntimeNS, varName)
	case valir.ExprKindMessage:
		return "(&(" + varName + "))"
	default:
		return varName
	}
}

func coerceRefScalarElemToCEL(varName string, kind valir.ExprKind) (string, bool) {
	switch kind {
	case valir.ExprKindInt64, valir.ExprKindEnum:
		return fmt.Sprintf("static_cast<std::int64_t>(%s)", varName), true
	case valir.ExprKindUint64:
		return fmt.Sprintf("static_cast<std::uint64_t>(%s)", varName), true
	case valir.ExprKindFloat64:
		return fmt.Sprintf("static_cast<double>(%s)", varName), true
	case valir.ExprKindString, valir.ExprKindBytes:
		return fmt.Sprintf("std::string_view(%s)", varName), true
	default:
		return "", false
	}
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
	if node.ValType.Kind == valir.ExprKindInt64 {
		return fmt.Sprintf("%s::CelNegI64(st, %s)", cppRuntimeNS, opCode)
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
	if node.ValType.Kind == valir.ExprKindString || node.ValType.Kind == valir.ExprKindBytes {
		return fmt.Sprintf("((%s) ? std::string(%s) : std::string(%s))", cond, tb, fb)
	}

	return fmt.Sprintf("((%s) ? (%s) : (%s))", cond, tb, fb)
}

func (e *fileEmitter) emitListExpr(
	node *valir.ListExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	elemTy := cppTypeInt64
	isStrOrBytes := false
	if node.ValType.ElemType != nil {
		elemTy = e.irTypeToCPP(*node.ValType.ElemType)
		isStrOrBytes = node.ValType.ElemType.Kind == valir.ExprKindString || node.ValType.ElemType.Kind == valir.ExprKindBytes
	}
	if len(node.Elems) == 0 {
		return fmt.Sprintf("std::vector<%s>{}", elemTy)
	}
	parts := make([]string, len(node.Elems))
	for idx, el := range node.Elems {
		item := e.emitExpr(el, thisVar, thisMsg, thisFD)
		if isStrOrBytes {
			item = fmt.Sprintf("std::string(%s)", item)
		}
		parts[idx] = item
	}

	return fmt.Sprintf("std::vector<%s>{%s}", elemTy, strings.Join(parts, ", "))
}

func (e *fileEmitter) emitMapExpr(
	node *valir.MapExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	kt, vt := cppTypeInt64, cppTypeInt64
	kStr, vStr := false, false
	if node.ValType.KeyType != nil {
		kt = e.irTypeToCPP(*node.ValType.KeyType)
		kStr = node.ValType.KeyType.Kind == valir.ExprKindString || node.ValType.KeyType.Kind == valir.ExprKindBytes
	}
	if node.ValType.ElemType != nil {
		vt = e.irTypeToCPP(*node.ValType.ElemType)
		vStr = node.ValType.ElemType.Kind == valir.ExprKindString || node.ValType.ElemType.Kind == valir.ExprKindBytes
	}
	if len(node.Entries) == 0 {
		return fmt.Sprintf("std::unordered_map<%s, %s>{}", kt, vt)
	}
	parts := make([]string, len(node.Entries))
	for idx, ent := range node.Entries {
		kExpr := e.emitExpr(ent.Key, thisVar, thisMsg, thisFD)
		if kStr {
			kExpr = fmt.Sprintf("std::string(%s)", kExpr)
		}
		vExpr := e.emitExpr(ent.Value, thisVar, thisMsg, thisFD)
		if vStr {
			vExpr = fmt.Sprintf("std::string(%s)", vExpr)
		}
		parts[idx] = fmt.Sprintf("{%s, %s}", kExpr, vExpr)
	}

	return fmt.Sprintf("std::unordered_map<%s, %s>{%s}", kt, vt, strings.Join(parts, ", "))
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

	if out, ok := e.emitSpecialBinaryExpr(node, lk, rk, left, right, thisFD); ok {
		return out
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

	return fmt.Sprintf("((%s) %s (%s))", left, opMap[node.Op], right)
}

func (e *fileEmitter) emitSpecialBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if node.Op == valir.BinaryIn {
		return e.emitInBinaryExpr(node, rk, left, right, thisFD)
	}
	if out, ok := e.emitCheckedDivMod(node.Op, lk, left, right); ok {
		return out, true
	}
	if out, ok := emitStringOrBytesCmp(node.Op, lk, rk, left, right); ok {
		return out, true
	}

	return e.emitConcatBinaryExpr(node, lk, rk, left, right, thisFD)
}

func emitStringOrBytesCmp(op valir.BinaryOp, lk, rk valir.ExprKind, left, right string) (string, bool) {
	isText := func(k valir.ExprKind) bool {
		return k == valir.ExprKindString || k == valir.ExprKindBytes
	}
	if !isText(lk) || !isText(rk) {
		return "", false
	}
	cmpMap := map[valir.BinaryOp]string{
		valir.BinaryEq:  "==",
		valir.BinaryNeq: "!=",
		valir.BinaryLt:  "<",
		valir.BinaryLte: "<=",
		valir.BinaryGt:  ">",
		valir.BinaryGte: ">=",
	}
	if opStr, ok := cmpMap[op]; ok {
		return fmt.Sprintf("(std::string_view(%s) %s std::string_view(%s))", left, opStr, right), true
	}

	return "", false
}

func (e *fileEmitter) emitCheckedDivMod(op valir.BinaryOp, lk valir.ExprKind, left, right string) (string, bool) {
	switch {
	case op == valir.BinaryDiv && lk == valir.ExprKindInt64:
		return fmt.Sprintf("%s::CelDivI64(st, %s, %s)", cppRuntimeNS, left, right), true
	case op == valir.BinaryMod && lk == valir.ExprKindInt64:
		return fmt.Sprintf("%s::CelRemI64(st, %s, %s)", cppRuntimeNS, left, right), true
	case op == valir.BinaryDiv && lk == valir.ExprKindUint64:
		return fmt.Sprintf("%s::CelDivU64(st, %s, %s)", cppRuntimeNS, left, right), true
	case op == valir.BinaryMod && lk == valir.ExprKindUint64:
		return fmt.Sprintf("%s::CelRemU64(st, %s, %s)", cppRuntimeNS, left, right), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitConcatBinaryExpr(
	node *valir.BinaryExpr,
	lk, rk valir.ExprKind,
	left, right string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if node.Op != valir.BinaryAdd {
		return "", false
	}
	if (lk == valir.ExprKindString && rk == valir.ExprKindString) ||
		(lk == valir.ExprKindBytes && rk == valir.ExprKindBytes) {
		return fmt.Sprintf("(std::string(%s) + std::string(%s))", left, right), true
	}
	if lk == valir.ExprKindList && rk == valir.ExprKindList && node.ValType.ElemType != nil {
		elemT := *node.ValType.ElemType
		elemTy := e.irTypeToCPP(elemT)
		lProto := e.resolveProtoFieldMeta(node.Left, thisFD).found
		rProto := e.resolveProtoFieldMeta(node.Right, thisFD).found
		lVal := e.coerceElemForVector("_el", elemT, lProto)
		rVal := e.coerceElemForVector("_el", elemT, rProto)

		return fmt.Sprintf(
			"[&]() { std::vector<%s> _out; for (const auto& _el : (%s)) { _out.push_back(%s); } "+
				"for (const auto& _el : (%s)) { _out.push_back(%s); } return _out; }()",
			elemTy, left, lVal, right, rVal,
		), true
	}

	return "", false
}

func (e *fileEmitter) coerceElemForVector(varName string, elemT valir.ExprType, isProto bool) string {
	coerced := e.coerceRefElemToCEL(varName, elemT, isProto)
	if elemT.Kind == valir.ExprKindString || elemT.Kind == valir.ExprKindBytes {
		return fmt.Sprintf("std::string(%s)", coerced)
	}

	return coerced
}

func (e *fileEmitter) emitInBinaryExpr(
	node *valir.BinaryExpr,
	rk valir.ExprKind,
	left, right string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	if rk == valir.ExprKindMap {
		keyExpr := e.coerceMapKeyExpr(left, node.Right, node.Left.Type(), thisFD)

		return fmt.Sprintf("%s::CelMapContains(%s, %s)", cppRuntimeNS, right, keyExpr), true
	}
	if rk == valir.ExprKindList {
		isProtoList := e.resolveProtoFieldMeta(node.Right, thisFD).found
		elExpr := e.coerceRefElemToCEL("_el", node.Left.Type(), isProtoList)
		if node.Left.Type().Kind == valir.ExprKindString || node.Left.Type().Kind == valir.ExprKindBytes {
			return fmt.Sprintf(
				"[&]() -> bool { const auto _needle = (%s); const std::string_view _nv(_needle); "+
					"for (const auto& _el : (%s)) { if (std::string_view(%s) == _nv) return true; } return false; }()",
				left, right, elExpr,
			), true
		}

		return fmt.Sprintf(
			"[&]() -> bool { const auto _needle = (%s); for (const auto& _el : (%s)) { if ((%s) == _needle) return true; } return false; }()",
			left, right, elExpr,
		), true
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
	if out, ok := e.emitValidatorCall(node, target, args, thisFD); ok {
		return out
	}
	if out, ok := e.emitCastOrTimeCall(node, target, targetKind, args); ok {
		return out
	}

	return cppFalseLit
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
	switch node.Function {
	case "size":
		return e.emitSizeCall(node, target, targetKind, args), true
	case "matches":
		return e.emitMatchesCall(node, target, args), true
	case "split":
		return emitSplitCall(target, args), true
	case "replace":
		return emitReplaceCall(target, args), true
	case "format":
		return e.emitCELFormatCall(node, target, thisVar, thisMsg, thisFD), true
	default:
		return "", false
	}
}

func (e *fileEmitter) emitMatchesCall(node *valir.CallExpr, target string, args []string) string {
	subj := target
	if subj == "" && len(args) >= 1 {
		subj = args[0]
	}

	return fmt.Sprintf("%s().Match(std::string_view(%s))", e.reFn(node.RegexAssetID), subj)
}

func emitSplitCall(target string, args []string) string {
	svTarget := fmt.Sprintf("std::string_view(%s)", target)
	svSep := fmt.Sprintf("std::string_view(%s)", args[0])
	if len(args) >= celBinaryArgs {
		return fmt.Sprintf("%s::CelSplit(%s, %s, %s)", cppRuntimeNS, svTarget, svSep, args[1])
	}

	return fmt.Sprintf("%s::CelSplit(%s, %s)", cppRuntimeNS, svTarget, svSep)
}

func emitReplaceCall(target string, args []string) string {
	svTarget := fmt.Sprintf("std::string_view(%s)", target)
	svOld := fmt.Sprintf("std::string_view(%s)", args[0])
	svNew := fmt.Sprintf("std::string_view(%s)", args[1])
	if len(args) >= celTernaryArgs {
		return fmt.Sprintf("%s::CelReplace(%s, %s, %s, %s)", cppRuntimeNS, svTarget, svOld, svNew, args[2])
	}

	return fmt.Sprintf("%s::CelReplace(%s, %s, %s)", cppRuntimeNS, svTarget, svOld, svNew)
}

func (e *fileEmitter) emitSizeCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) string {
	val, vk := target, targetKind
	if val == "" && len(args) == 1 {
		val, vk = args[0], node.Args[0].Type().Kind
	}
	if vk == valir.ExprKindString {
		return fmt.Sprintf("static_cast<std::int64_t>(%s::UTF8Len(std::string_view(%s)))", cppRuntimeNS, val)
	}

	return fmt.Sprintf("static_cast<std::int64_t>((%s).size())", val)
}

func (e *fileEmitter) emitSimpleStringMethodCall(fn, target string, args []string) (string, bool) {
	if out, ok := emitBasicStringMethod(fn, target, args); ok {
		return out, true
	}

	return emitExtendedStringMethod(fn, target, args)
}

func emitBasicStringMethod(fn, target string, args []string) (string, bool) {
	unaryHelper := map[string]string{
		"lowerAscii": "CelLowerAscii",
		"upperAscii": "CelUpperAscii",
		"trim":       "CelTrim",
		"reverse":    "CelReverse",
	}
	if helper, ok := unaryHelper[fn]; ok {
		return fmt.Sprintf("%s::%s(std::string_view(%s))", cppRuntimeNS, helper, target), true
	}
	switch fn {
	case "contains":
		return fmt.Sprintf("(std::string_view(%s).find(std::string_view(%s)) != std::string_view::npos)", target, args[0]), true
	case "startsWith":
		return fmt.Sprintf("std::string_view(%s).starts_with(std::string_view(%s))", target, args[0]), true
	case "endsWith":
		return fmt.Sprintf("std::string_view(%s).ends_with(std::string_view(%s))", target, args[0]), true
	case "join":
		if len(args) == 1 {
			return fmt.Sprintf("%s::CelJoin(%s, std::string_view(%s))", cppRuntimeNS, target, args[0]), true
		}

		return fmt.Sprintf("%s::CelJoin(%s)", cppRuntimeNS, target), true
	default:
		return "", false
	}
}

func emitExtendedStringMethod(fn, target string, args []string) (string, bool) {
	switch fn {
	case "indexOf":
		if len(args) >= celBinaryArgs {
			return fmt.Sprintf("%s::CelIndexOf(std::string_view(%s), std::string_view(%s), %s)",
				cppRuntimeNS, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s::CelIndexOf(std::string_view(%s), std::string_view(%s))",
			cppRuntimeNS, target, args[0]), true
	case "lastIndexOf":
		if len(args) >= celBinaryArgs {
			return fmt.Sprintf("%s::CelLastIndexOf(std::string_view(%s), std::string_view(%s), %s)",
				cppRuntimeNS, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s::CelLastIndexOf(std::string_view(%s), std::string_view(%s))",
			cppRuntimeNS, target, args[0]), true
	case "substring":
		if len(args) >= celBinaryArgs {
			return fmt.Sprintf("%s::CelSubstring(std::string_view(%s), %s, %s)",
				cppRuntimeNS, target, args[0], args[1]), true
		}

		return fmt.Sprintf("%s::CelSubstring(std::string_view(%s), %s)", cppRuntimeNS, target, args[0]), true
	case "charAt":
		return fmt.Sprintf("%s::CelCharAt(std::string_view(%s), %s)", cppRuntimeNS, target, args[0]), true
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
	if len(node.Args) != 1 {
		return fmt.Sprintf("%s::CelFormat(std::string_view(%s), std::span<const %s::CelFormatArg>{})",
			cppRuntimeNS, target, cppRuntimeNS)
	}
	le, ok := node.Args[0].(*valir.ListExpr)
	if !ok || len(le.Elems) == 0 {
		return fmt.Sprintf("%s::CelFormat(std::string_view(%s), std::span<const %s::CelFormatArg>{})",
			cppRuntimeNS, target, cppRuntimeNS)
	}

	var buf strings.Builder
	buf.WriteString("[&]() { const auto _fmt = ")
	buf.WriteString(target)
	buf.WriteString("; ")
	argItems := make([]string, len(le.Elems))
	for idx, el := range le.Elems {
		varName := fmt.Sprintf("_fa%d", idx)
		fmt.Fprintf(&buf, "const auto %s = %s; ", varName, e.emitExpr(el, thisVar, thisMsg, thisFD))
		argItems[idx] = wrapFormatArg(varName, el.Type().Kind)
	}
	fmt.Fprintf(&buf, "const std::array<%s::CelFormatArg, %d> _fargs = {%s}; return %s::CelFormat(std::string_view(_fmt), _fargs); }()",
		cppRuntimeNS, len(argItems), strings.Join(argItems, ", "), cppRuntimeNS)

	return buf.String()
}

func wrapFormatArg(varName string, kind valir.ExprKind) string {
	switch kind {
	case valir.ExprKindString:
		return fmt.Sprintf("%s::CelFormatArg::Str(std::string_view(%s))", cppRuntimeNS, varName)
	case valir.ExprKindBytes:
		return fmt.Sprintf("%s::CelFormatArg::Bytes(std::string_view(%s))", cppRuntimeNS, varName)
	case valir.ExprKindUint64:
		return fmt.Sprintf("%s::CelFormatArg::Uint(%s)", cppRuntimeNS, varName)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("%s::CelFormatArg::Float(%s)", cppRuntimeNS, varName)
	case valir.ExprKindBool:
		return fmt.Sprintf("%s::CelFormatArg::Bool(%s)", cppRuntimeNS, varName)
	default:
		return fmt.Sprintf("%s::CelFormatArg::Int(%s)", cppRuntimeNS, varName)
	}
}

func (e *fileEmitter) emitValidatorCall(
	node *valir.CallExpr,
	target string,
	args []string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	simpleMap := map[string]string{
		"isEmail":    "IsEmail",
		"isHostname": "IsHostname",
		"isUri":      "IsURI",
		"isUriRef":   "IsURIRef",
	}
	if rtFn, ok := simpleMap[node.Function]; ok {
		return fmt.Sprintf("%s::%s(std::string_view(%s))", cppRuntimeNS, rtFn, target), true
	}

	return e.emitParamValidatorCall(node, target, args, thisFD)
}

func (e *fileEmitter) emitParamValidatorCall(
	node *valir.CallExpr,
	target string,
	args []string,
	thisFD protoreflect.FieldDescriptor,
) (string, bool) {
	switch node.Function {
	case "isIp":
		if len(args) == 1 {
			return fmt.Sprintf("%s::IsIPVersion(std::string_view(%s), %s)", cppRuntimeNS, target, args[0]), true
		}

		return fmt.Sprintf("%s::IsIP(std::string_view(%s))", cppRuntimeNS, target), true
	case "isIpPrefix":
		return emitIsIPPrefixCall(node, target, args), true
	case "isHostAndPort":
		return fmt.Sprintf("%s::IsHostAndPort(std::string_view(%s), %s)", cppRuntimeNS, target, args[0]), true
	case "isNan":
		return fmt.Sprintf("std::isnan(%s)", target), true
	case "isInf":
		sign := cppZeroI64
		if len(args) == 1 {
			sign = args[0]
		}

		return fmt.Sprintf("%s::IsInfFloat64(%s, %s)", cppRuntimeNS, target, sign), true
	case "unique":
		return e.emitUniqueCall(node, target, thisFD), true
	default:
		return "", false
	}
}

func emitIsIPPrefixCall(node *valir.CallExpr, target string, args []string) string {
	ver, strict := cppZeroI64, cppFalseLit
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

	return fmt.Sprintf("%s::IsIPPrefixCheck(std::string_view(%s), %s, %s)", cppRuntimeNS, target, ver, strict)
}

func (e *fileEmitter) emitUniqueCall(
	node *valir.CallExpr,
	target string,
	thisFD protoreflect.FieldDescriptor,
) string {
	if node.Target != nil {
		if meta := e.resolveProtoFieldMeta(node.Target, thisFD); meta.found {
			return fmt.Sprintf("%s::%s(%s)", cppRuntimeNS, cppUniqueHelper(meta.elemKind), target)
		}
		if elem := node.Target.Type().ElemType; elem != nil && elem.Kind == valir.ExprKindFloat64 {
			return fmt.Sprintf("%s::UniqueFloat64(%s)", cppRuntimeNS, target)
		}
	}

	return fmt.Sprintf("%s::UniqueComparable(%s)", cppRuntimeNS, target)
}

func (e *fileEmitter) emitCastOrTimeCall(
	node *valir.CallExpr,
	target string,
	targetKind valir.ExprKind,
	args []string,
) (string, bool) {
	if out, ok := emitCastCall(node, args); ok {
		return out, true
	}

	return emitTimeAccessorCall(node.Function, target, targetKind)
}

func emitCastCall(node *valir.CallExpr, args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	argKind := node.Args[0].Type().Kind
	switch node.Function {
	case "int":
		return emitIntCast(argKind, args[0]), true
	case "uint":
		return emitStrOrStaticCast(argKind, args[0], "CelStrToU64", cppTypeUint64), true
	case "double":
		return emitStrOrStaticCast(argKind, args[0], "CelStrToF64", cppTypeDouble), true
	case "string":
		return emitStringCast(argKind, args[0]), true
	case "bytes":
		return fmt.Sprintf("std::string(%s)", args[0]), true
	case cppTypeBool:
		return emitBoolCast(argKind, args[0]), true
	default:
		return "", false
	}
}

func emitStrOrStaticCast(argKind valir.ExprKind, arg, parseFn, targetTy string) string {
	if argKind == valir.ExprKindString {
		return fmt.Sprintf("%s::%s(st, std::string_view(%s))", cppRuntimeNS, parseFn, arg)
	}

	return fmt.Sprintf("static_cast<%s>(%s)", targetTy, arg)
}

func emitBoolCast(argKind valir.ExprKind, arg string) string {
	if argKind == valir.ExprKindString {
		return fmt.Sprintf("%s::CelStrToBool(st, std::string_view(%s))", cppRuntimeNS, arg)
	}

	return arg
}

func emitIntCast(argKind valir.ExprKind, arg string) string {
	switch argKind {
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("%s::TsUnixSeconds(%s)", cppRuntimeNS, arg)
	case valir.ExprKindString:
		return fmt.Sprintf("%s::CelStrToI64(st, std::string_view(%s))", cppRuntimeNS, arg)
	default:
		return fmt.Sprintf("static_cast<std::int64_t>(%s)", arg)
	}
}

func emitStringCast(argKind valir.ExprKind, arg string) string {
	switch argKind {
	case valir.ExprKindString:
		return arg
	case valir.ExprKindBytes:
		return fmt.Sprintf("%s::CelBytesToString(st, std::string_view(%s))", cppRuntimeNS, arg)
	default:
		return fmt.Sprintf("%s::CelToString(%s)", cppRuntimeNS, arg)
	}
}

func emitTimeAccessorCall(fn, target string, targetKind valir.ExprKind) (string, bool) {
	if targetKind == valir.ExprKindDuration {
		durFnByName := map[string]string{
			"getHours":        "DurHours",
			"getMinutes":      "DurMinutes",
			"getSeconds":      "DurSeconds",
			"getMilliseconds": "DurMilliseconds",
		}
		if rtFn, ok := durFnByName[fn]; ok {
			return fmt.Sprintf("%s::%s(%s)", cppRuntimeNS, rtFn, target), true
		}

		return "", false
	}
	tsFnByName := map[string]string{
		"getFullYear":     "TsFullYear",
		"getMonth":        "TsMonth",
		"getDate":         "TsDate",
		"getDayOfWeek":    "TsDayOfWeek",
		"getHours":        "TsHours",
		"getMinutes":      "TsMinutes",
		"getSeconds":      "TsSeconds",
		"getMilliseconds": "TsMilliseconds",
	}
	if rtFn, ok := tsFnByName[fn]; ok {
		return fmt.Sprintf("%s::%s(%s)", cppRuntimeNS, rtFn, target), true
	}

	return "", false
}

func (e *fileEmitter) emitComprehensionExpr(
	node *valir.ComprehensionExpr,
	thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	iterCode := e.emitExpr(node.IterRange, thisVar, thisMsg, thisFD)
	rawVar := e.nextVar("_raw")
	loopVar := "_cel_" + node.IterVar
	iterHead, bindStmt := e.buildComprehensionIter(node.IterRange, iterCode, rawVar, loopVar, thisFD)

	switch node.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("[&]() -> bool { %s { %s if (!(%s)) return false; } return true; }()",
			iterHead, bindStmt, pred)
	case valir.ComprehensionExists:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("[&]() -> bool { %s { %s if (%s) return true; } return false; }()",
			iterHead, bindStmt, pred)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("[&]() -> bool { std::size_t _cnt = 0; %s { %s if (%s) ++_cnt; } return _cnt == 1; }()",
			iterHead, bindStmt, pred)
	case valir.ComprehensionFilter, valir.ComprehensionMap:
		return e.emitListComprehension(node, iterHead, bindStmt, loopVar, thisVar, thisMsg, thisFD)
	default:
		return cppFalseLit
	}
}

func (e *fileEmitter) buildComprehensionIter(
	iterRange valir.Expr,
	iterCode, rawVar, loopVar string,
	thisFD protoreflect.FieldDescriptor,
) (string, string) {
	iterType := iterRange.Type()
	isProto := e.resolveProtoFieldMeta(iterRange, thisFD).found
	if iterType.Kind == valir.ExprKindMap {
		var keyType valir.ExprType
		if iterType.KeyType != nil {
			keyType = *iterType.KeyType
		}
		coerced := e.coerceRefElemToCEL(rawVar+".first", keyType, isProto)

		return fmt.Sprintf("for (const auto& %s : (%s))", rawVar, iterCode),
			fmt.Sprintf("const auto %s = %s;", loopVar, coerced)
	}

	var elemType valir.ExprType
	if iterType.ElemType != nil {
		elemType = *iterType.ElemType
	}
	coerced := e.coerceRefElemToCEL(rawVar, elemType, isProto)

	return fmt.Sprintf("for (const auto& %s : (%s))", rawVar, iterCode),
		fmt.Sprintf("const auto %s = %s;", loopVar, coerced)
}

func (e *fileEmitter) emitListComprehension(
	node *valir.ComprehensionExpr,
	iterHead, bindStmt, loopVar, thisVar string,
	thisMsg protoreflect.MessageDescriptor,
	thisFD protoreflect.FieldDescriptor,
) string {
	elemTy := cppTypeInt64
	isStrOrBytes := false
	if node.ValType.ElemType != nil {
		elemTy = e.irTypeToCPP(*node.ValType.ElemType)
		isStrOrBytes = node.ValType.ElemType.Kind == valir.ExprKindString || node.ValType.ElemType.Kind == valir.ExprKindBytes
	}
	if node.Kind == valir.ComprehensionFilter {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)
		pushExpr := loopVar
		if isStrOrBytes {
			pushExpr = fmt.Sprintf("std::string(%s)", loopVar)
		}

		return fmt.Sprintf("[&]() { std::vector<%s> _out; %s { %s if (%s) _out.push_back(%s); } return _out; }()",
			elemTy, iterHead, bindStmt, pred, pushExpr)
	}
	tr := e.emitExpr(node.Transform, thisVar, thisMsg, thisFD)
	if isStrOrBytes {
		tr = fmt.Sprintf("std::string(%s)", tr)
	}
	if node.Predicate != nil {
		pred := e.emitExpr(node.Predicate, thisVar, thisMsg, thisFD)

		return fmt.Sprintf("[&]() { std::vector<%s> _out; %s { %s if (%s) _out.push_back(%s); } return _out; }()",
			elemTy, iterHead, bindStmt, pred, tr)
	}

	return fmt.Sprintf("[&]() { std::vector<%s> _out; %s { %s _out.push_back(%s); } return _out; }()",
		elemTy, iterHead, bindStmt, tr)
}

func (e *fileEmitter) irTypeToCPP(exprType valir.ExprType) string {
	scalarTypes := map[valir.ExprKind]string{
		valir.ExprKindBool:      cppTypeBool,
		valir.ExprKindInt64:     cppTypeInt64,
		valir.ExprKindEnum:      cppTypeInt64,
		valir.ExprKindUint64:    cppTypeUint64,
		valir.ExprKindFloat64:   cppTypeDouble,
		valir.ExprKindString:    cppTypeString,
		valir.ExprKindBytes:     cppTypeString,
		valir.ExprKindDuration:  cppTypeNanoTime,
		valir.ExprKindTimestamp: cppTypeNanoTime,
	}
	if ty, ok := scalarTypes[exprType.Kind]; ok {
		return ty
	}

	return e.compositeIRTypeToCPP(exprType)
}

func (e *fileEmitter) compositeIRTypeToCPP(exprType valir.ExprType) string {
	switch exprType.Kind {
	case valir.ExprKindMessage:
		if md := e.idx.msgDescByFullName[exprType.MessageName]; md != nil {
			return "const " + MessageQualifiedCPPName(md) + "*"
		}

		return "const void*"
	case valir.ExprKindList:
		if exprType.ElemType != nil {
			return fmt.Sprintf("std::vector<%s>", e.irTypeToCPP(*exprType.ElemType))
		}

		return "std::vector<std::int64_t>"
	case valir.ExprKindMap:
		kt, vt := cppTypeInt64, cppTypeInt64
		if exprType.KeyType != nil {
			kt = e.irTypeToCPP(*exprType.KeyType)
		}
		if exprType.ElemType != nil {
			vt = e.irTypeToCPP(*exprType.ElemType)
		}

		return fmt.Sprintf("std::unordered_map<%s, %s>", kt, vt)
	default:
		return cppTypeInt64
	}
}
