package golang

import (
	"fmt"
	"strconv"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

func (e *fileEmitter) emitCELCheck(thisVar string, thisMsg protoreflect.MessageDescriptor, thisFD protoreflect.FieldDescriptor, cr *valir.CELRule, forKey bool) {
	g := e.g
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
		g.P("\tif ", msgVar, " := ", exprStr, "; ", msgVar, " != \"\" {")
		g.P("\t\tif st.AddViolation(", strconv.Quote(cr.ID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", msgVar, ", ", forKey, ", ", cr.Shadow, ") { return }")
		g.P("\t}")
		return
	}
	msg := cr.Message
	if msg == "" {
		msg = fmt.Sprintf("expression %q evaluated to false", cr.Expression)
	}
	g.P("\tif !(", exprStr, ") {")
	g.P("\t\tif st.AddViolation(", strconv.Quote(cr.ID), ", ", strconv.Quote(rp), ", ", strconv.Quote(code), ", ", strconv.Quote(msg), ", ", forKey, ", ", cr.Shadow, ") { return }")
	g.P("\t}")
}

func (e *fileEmitter) emitExpr(expr valir.Expr, thisVar string, thisMsg protoreflect.MessageDescriptor, thisFD protoreflect.FieldDescriptor) string {
	g := e.g
	switch x := expr.(type) {
	case *valir.LiteralExpr:
		switch x.ValType.Kind {
		case valir.ExprKindBool:
			return strconv.FormatBool(x.BoolVal)
		case valir.ExprKindInt64:
			return fmt.Sprintf("int64(%d)", x.IntVal)
		case valir.ExprKindUint64:
			return fmt.Sprintf("uint64(%d)", x.UintVal)
		case valir.ExprKindFloat64:
			return fmt.Sprintf("float64(%s)", strconv.FormatFloat(x.FloatVal, 'g', -1, 64))
		case valir.ExprKindString:
			return strconv.Quote(x.StringVal)
		case valir.ExprKindBytes:
			return bytesLit(x.BytesVal)
		case valir.ExprKindDuration:
			return fmt.Sprintf("%s(%d)", stdIdent(g, timePkgPath, "Duration"), int64(x.DurationVal))
		case valir.ExprKindTimestamp:
			return timeLit(g, x.TimestampVal)
		case valir.ExprKindNull:
			return "nil"
		default:
			return "nil"
		}

	case *valir.IdentExpr:
		switch x.Name {
		case "this":
			return e.coerceToCELGoType(thisVar, x.ValType)
		case "now":
			return "st.Now()"
		default:
			return e.coerceToCELGoType("_cel_"+x.Name, x.ValType)
		}

	case *valir.SelectExpr:
		opCode := e.emitExpr(x.Operand, thisVar, thisMsg, thisFD)
		pf := e.lookupProtogenField(x.Operand.Type().MessageName, x.FieldName)
		if pf == nil {
			// Fallback to standard proto Go getter name.
			goName := protoFieldToGoName(x.FieldName)
			if x.TestOnly {
				return fmt.Sprintf("(%s != nil && %s.Get%s() != nil)", opCode, opCode, goName)
			}
			return fmt.Sprintf("%s.Get%s()", opCode, goName)
		}
		if x.TestOnly {
			return fmt.Sprintf("(%s != nil && %s)", opCode, e.acc.HasField(g, opCode, pf))
		}
		rawRead := e.acc.ReadField(opCode, pf)
		// Convert Timestamp/Duration fields to time.Time / time.Duration for CEL operations.
		if pf.Desc.Kind() == protoreflect.MessageKind && pf.Desc.Message() != nil {
			switch string(pf.Desc.Message().FullName()) {
			case "google.protobuf.Timestamp":
				return fmt.Sprintf("func() %s { if _t := %s; _t != nil { return _t.AsTime() }; return %s{} }()", stdIdent(g, timePkgPath, "Time"), rawRead, stdIdent(g, timePkgPath, "Time"))
			case "google.protobuf.Duration":
				return fmt.Sprintf("func() %s { if _d := %s; _d != nil { return _d.AsDuration() }; return 0 }()", stdIdent(g, timePkgPath, "Duration"), rawRead)
			case "google.protobuf.BoolValue", "google.protobuf.StringValue", "google.protobuf.BytesValue":
				return fmt.Sprintf("%s.GetValue()", rawRead)
			case "google.protobuf.Int32Value", "google.protobuf.Int64Value":
				return fmt.Sprintf("int64(%s.GetValue())", rawRead)
			case "google.protobuf.UInt32Value", "google.protobuf.UInt64Value":
				return fmt.Sprintf("uint64(%s.GetValue())", rawRead)
			case "google.protobuf.FloatValue", "google.protobuf.DoubleValue":
				return fmt.Sprintf("float64(%s.GetValue())", rawRead)
			}
		}
		return e.coerceFieldRead(rawRead, pf.Desc)

	case *valir.IndexExpr:
		opCode := e.emitExpr(x.Operand, thisVar, thisMsg, thisFD)
		idxCode := e.emitExpr(x.Index, thisVar, thisMsg, thisFD)
		if x.Operand.Type().Kind == valir.ExprKindMap {
			idxCode = e.coerceMapKeyExpr(idxCode, x.Operand, thisFD)
			return e.coerceToCELGoType(fmt.Sprintf("%s[%s]", opCode, idxCode), x.ValType)
		}
		return e.coerceToCELGoType(fmt.Sprintf("%s[int(%s)]", opCode, idxCode), x.ValType)

	case *valir.UnaryExpr:
		opCode := e.emitExpr(x.Operand, thisVar, thisMsg, thisFD)
		if x.Op == valir.UnaryNot {
			return fmt.Sprintf("!(%s)", opCode)
		}
		return fmt.Sprintf("-(%s)", opCode)

	case *valir.BinaryExpr:
		return e.emitBinaryExpr(x, thisVar, thisMsg, thisFD)

	case *valir.TernaryExpr:
		c := e.emitExpr(x.Cond, thisVar, thisMsg, thisFD)
		tb := e.emitExpr(x.TrueBranch, thisVar, thisMsg, thisFD)
		fb := e.emitExpr(x.FalseBranch, thisVar, thisMsg, thisFD)
		retType := e.irTypeToGo(x.ValType)
		return fmt.Sprintf("func() %s { if %s { return %s }; return %s }()", retType, c, tb, fb)

	case *valir.ListExpr:
		elemType := "any"
		if x.ValType.ElemType != nil {
			elemType = e.irTypeToGo(*x.ValType.ElemType)
		}
		parts := make([]string, len(x.Elems))
		for i, el := range x.Elems {
			parts[i] = e.emitExpr(el, thisVar, thisMsg, thisFD)
		}
		return fmt.Sprintf("[]%s{%s}", elemType, joinComma(parts))

	case *valir.MapExpr:
		kt, vt := "any", "any"
		if x.ValType.KeyType != nil {
			kt = e.irTypeToGo(*x.ValType.KeyType)
		}
		if x.ValType.ElemType != nil {
			vt = e.irTypeToGo(*x.ValType.ElemType)
		}
		parts := make([]string, len(x.Entries))
		for i, ent := range x.Entries {
			parts[i] = fmt.Sprintf("%s: %s", e.emitExpr(ent.Key, thisVar, thisMsg, thisFD), e.emitExpr(ent.Value, thisVar, thisMsg, thisFD))
		}
		return fmt.Sprintf("map[%s]%s{%s}", kt, vt, joinComma(parts))

	case *valir.CallExpr:
		return e.emitCallExpr(x, thisVar, thisMsg, thisFD)

	case *valir.ComprehensionExpr:
		return e.emitComprehensionExpr(x, thisVar, thisMsg, thisFD)

	default:
		return "false"
	}
}

func (e *fileEmitter) coerceMapKeyExpr(idxCode string, mapExpr valir.Expr, thisFD protoreflect.FieldDescriptor) string {
	var fd protoreflect.FieldDescriptor
	switch m := mapExpr.(type) {
	case *valir.IdentExpr:
		if m.Name == "this" {
			fd = thisFD
		}
	case *valir.SelectExpr:
		if pf := e.lookupProtogenField(m.Operand.Type().MessageName, m.FieldName); pf != nil {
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

func (e *fileEmitter) emitBinaryExpr(x *valir.BinaryExpr, thisVar string, thisMsg protoreflect.MessageDescriptor, thisFD protoreflect.FieldDescriptor) string {
	g := e.g
	l := e.emitExpr(x.Left, thisVar, thisMsg, thisFD)
	r := e.emitExpr(x.Right, thisVar, thisMsg, thisFD)
	lk, rk := x.Left.Type().Kind, x.Right.Type().Kind

	// Timestamp comparisons & arithmetic.
	if lk == valir.ExprKindTimestamp && rk == valir.ExprKindTimestamp {
		switch x.Op {
		case valir.BinaryEq:
			return fmt.Sprintf("(%s).Equal(%s)", l, r)
		case valir.BinaryNeq:
			return fmt.Sprintf("!(%s).Equal(%s)", l, r)
		case valir.BinaryLt:
			return fmt.Sprintf("(%s).Before(%s)", l, r)
		case valir.BinaryLte:
			return fmt.Sprintf("!(%s).After(%s)", l, r)
		case valir.BinaryGt:
			return fmt.Sprintf("(%s).After(%s)", l, r)
		case valir.BinaryGte:
			return fmt.Sprintf("!(%s).Before(%s)", l, r)
		case valir.BinarySub:
			return fmt.Sprintf("(%s).Sub(%s)", l, r)
		}
	}
	if lk == valir.ExprKindTimestamp && rk == valir.ExprKindDuration {
		switch x.Op {
		case valir.BinaryAdd:
			return fmt.Sprintf("(%s).Add(%s)", l, r)
		case valir.BinarySub:
			return fmt.Sprintf("(%s).Add(-(%s))", l, r)
		}
	}
	if lk == valir.ExprKindDuration && rk == valir.ExprKindTimestamp && x.Op == valir.BinaryAdd {
		return fmt.Sprintf("(%s).Add(%s)", r, l)
	}

	// Bytes equality & concatenation.
	if lk == valir.ExprKindBytes && rk == valir.ExprKindBytes {
		switch x.Op {
		case valir.BinaryEq:
			return fmt.Sprintf("%s(%s, %s)", stdIdent(g, bytesPkgPath, "Equal"), l, r)
		case valir.BinaryNeq:
			return fmt.Sprintf("!%s(%s, %s)", stdIdent(g, bytesPkgPath, "Equal"), l, r)
		}
	}

	// `in` membership operator (list or map).
	if x.Op == valir.BinaryIn {
		if rk == valir.ExprKindMap {
			k := e.coerceMapKeyExpr(l, x.Right, thisFD)
			return fmt.Sprintf("func() bool { _, _ok := (%s)[%s]; return _ok }()", r, k)
		}
		if rk == valir.ExprKindList {
			if lk == valir.ExprKindBytes {
				return fmt.Sprintf("func() bool { for _, _el := range %s { if %s(_el, %s) { return true } }; return false }()", r, stdIdent(g, bytesPkgPath, "Equal"), l)
			}
			elExpr := e.coerceToCELGoType("_el", x.Left.Type())
			return fmt.Sprintf("func() bool { for _, _el := range %s { if (%s) == (%s) { return true } }; return false }()", r, elExpr, l)
		}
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
	}[x.Op]
	return fmt.Sprintf("((%s) %s (%s))", l, opStr, r)
}

func (e *fileEmitter) emitCallExpr(x *valir.CallExpr, thisVar string, thisMsg protoreflect.MessageDescriptor, thisFD protoreflect.FieldDescriptor) string {
	g := e.g
	var target string
	var targetKind valir.ExprKind
	if x.Target != nil {
		target = e.emitExpr(x.Target, thisVar, thisMsg, thisFD)
		targetKind = x.Target.Type().Kind
	}
	args := make([]string, len(x.Args))
	for i, a := range x.Args {
		args[i] = e.emitExpr(a, thisVar, thisMsg, thisFD)
	}

	switch x.Function {
	case "size":
		val := target
		vk := targetKind
		if val == "" && len(args) == 1 {
			val = args[0]
			vk = x.Args[0].Type().Kind
		}
		if vk == valir.ExprKindString {
			return fmt.Sprintf("int64(%s(%s))", rtIdent(g, "UTF8Len"), val)
		}
		return fmt.Sprintf("int64(len(%s))", val)

	case "contains":
		return fmt.Sprintf("%s(%s, %s)", stdIdent(g, stringsPkgPath, "Contains"), target, args[0])
	case "startsWith":
		return fmt.Sprintf("%s(%s, %s)", stdIdent(g, stringsPkgPath, "HasPrefix"), target, args[0])
	case "endsWith":
		return fmt.Sprintf("%s(%s, %s)", stdIdent(g, stringsPkgPath, "HasSuffix"), target, args[0])
	case "matches":
		subj := target
		if subj == "" && len(args) >= 1 {
			subj = args[0]
		}
		return fmt.Sprintf("%s.MatchString(%s)", e.reVar(x.RegexAssetID), subj)
	case "lowerAscii":
		return fmt.Sprintf("%s(%s)", stdIdent(g, stringsPkgPath, "ToLower"), target)
	case "upperAscii":
		return fmt.Sprintf("%s(%s)", stdIdent(g, stringsPkgPath, "ToUpper"), target)
	case "trim":
		return fmt.Sprintf("%s(%s)", stdIdent(g, stringsPkgPath, "TrimSpace"), target)
	case "split":
		if len(args) == 2 {
			return fmt.Sprintf("%s(%s, %s, int(%s))", stdIdent(g, stringsPkgPath, "SplitN"), target, args[0], args[1])
		}
		return fmt.Sprintf("%s(%s, %s)", stdIdent(g, stringsPkgPath, "Split"), target, args[0])
	case "replace":
		if len(args) == 3 {
			return fmt.Sprintf("%s(%s, %s, %s, int(%s))", stdIdent(g, stringsPkgPath, "Replace"), target, args[0], args[1], args[2])
		}
		return fmt.Sprintf("%s(%s, %s, %s)", stdIdent(g, stringsPkgPath, "ReplaceAll"), target, args[0], args[1])
	case "indexOf":
		return fmt.Sprintf("int64(%s(%s, %s))", stdIdent(g, stringsPkgPath, "Index"), target, args[0])
	case "lastIndexOf":
		return fmt.Sprintf("int64(%s(%s, %s))", stdIdent(g, stringsPkgPath, "LastIndex"), target, args[0])
	case "format":
		// target.format([a, b])
		if len(x.Args) == 1 {
			if le, ok := x.Args[0].(*valir.ListExpr); ok {
				fArgs := make([]string, 0, len(le.Elems)+1)
				fArgs = append(fArgs, target)
				for _, el := range le.Elems {
					fArgs = append(fArgs, e.emitExpr(el, thisVar, thisMsg, thisFD))
				}
				return fmt.Sprintf("%s(%s)", rtIdent(g, "CELFormat"), joinComma(fArgs))
			}
		}
		return fmt.Sprintf("%s(%s)", rtIdent(g, "CELFormat"), target)
	case "isEmail":
		return fmt.Sprintf("%s(%s)", rtIdent(g, "IsEmail"), target)
	case "isHostname":
		return fmt.Sprintf("%s(%s)", rtIdent(g, "IsHostname"), target)
	case "isIp":
		if len(args) == 1 {
			return fmt.Sprintf("%s(%s, %s)", rtIdent(g, "IsIPVersion"), target, args[0])
		}
		return fmt.Sprintf("%s(%s)", rtIdent(g, "IsIP"), target)
	case "isIpPrefix":
		ver, strict := "0", "false"
		if len(args) == 1 {
			if x.Args[0].Type().Kind == valir.ExprKindBool {
				strict = args[0]
			} else {
				ver = args[0]
			}
		} else if len(args) == 2 {
			ver, strict = args[0], args[1]
		}
		return fmt.Sprintf("%s(%s, %s, %s)", rtIdent(g, "IsIPPrefixCheck"), target, ver, strict)
	case "isUri":
		return fmt.Sprintf("%s(%s)", rtIdent(g, "IsURI"), target)
	case "isUriRef":
		return fmt.Sprintf("%s(%s)", rtIdent(g, "IsURIRef"), target)
	case "isHostAndPort":
		return fmt.Sprintf("%s(%s, %s)", rtIdent(g, "IsHostAndPort"), target, args[0])
	case "isNan":
		return fmt.Sprintf("%s(%s)", stdIdent(g, mathPkgPath, "IsNaN"), target)
	case "isInf":
		sign := "0"
		if len(args) == 1 {
			sign = args[0]
		}
		return fmt.Sprintf("%s(%s, %s)", rtIdent(g, "IsInfFloat64"), target, sign)
	case "unique":
		if x.Target != nil && x.Target.Type().ElemType != nil && x.Target.Type().ElemType.Kind == valir.ExprKindBytes {
			return fmt.Sprintf("%s(%s)", rtIdent(g, "UniqueBytes"), target)
		}
		return fmt.Sprintf("%s(%s)", rtIdent(g, "UniqueComparable"), target)
	case "int":
		if len(x.Args) == 1 && x.Args[0].Type().Kind == valir.ExprKindTimestamp {
			return fmt.Sprintf("(%s).Unix()", args[0])
		}
		return fmt.Sprintf("int64(%s)", args[0])
	case "uint":
		return fmt.Sprintf("uint64(%s)", args[0])
	case "double":
		return fmt.Sprintf("float64(%s)", args[0])
	case "string":
		if len(x.Args) == 1 && x.Args[0].Type().Kind == valir.ExprKindBytes {
			return fmt.Sprintf("string(%s)", args[0])
		}
		return fmt.Sprintf("%s(%s)", stdIdent(g, fmtPkgPath, "Sprint"), args[0])
	case "bytes":
		return fmt.Sprintf("[]byte(%s)", args[0])
	case "getSeconds":
		if targetKind == valir.ExprKindDuration {
			return fmt.Sprintf("int64((%s) / %s)", target, stdIdent(g, timePkgPath, "Second"))
		}
		return fmt.Sprintf("int64((%s).Second())", target)
	case "getMinutes":
		if targetKind == valir.ExprKindDuration {
			return fmt.Sprintf("int64((%s) / %s)", target, stdIdent(g, timePkgPath, "Minute"))
		}
		return fmt.Sprintf("int64((%s).Minute())", target)
	case "getHours":
		if targetKind == valir.ExprKindDuration {
			return fmt.Sprintf("int64((%s) / %s)", target, stdIdent(g, timePkgPath, "Hour"))
		}
		return fmt.Sprintf("int64((%s).Hour())", target)
	case "getFullYear":
		return fmt.Sprintf("int64((%s).Year())", target)
	case "getMonth":
		return fmt.Sprintf("int64((%s).Month() - 1)", target)
	case "getDate":
		return fmt.Sprintf("int64((%s).Day())", target)
	default:
		return "false"
	}
}

func (e *fileEmitter) emitComprehensionExpr(x *valir.ComprehensionExpr, thisVar string, thisMsg protoreflect.MessageDescriptor, thisFD protoreflect.FieldDescriptor) string {
	iterCode := e.emitExpr(x.IterRange, thisVar, thisMsg, thisFD)
	loopVar := "_cel_" + x.IterVar
	rangeHeader := fmt.Sprintf("for _, %s := range %s", loopVar, iterCode)
	if x.IterRange.Type().Kind == valir.ExprKindMap {
		rangeHeader = fmt.Sprintf("for %s := range %s", loopVar, iterCode)
	}

	switch x.Kind {
	case valir.ComprehensionAll:
		pred := e.emitExpr(x.Predicate, thisVar, thisMsg, thisFD)
		return fmt.Sprintf("func() bool { %s { if !(%s) { return false } }; return true }()", rangeHeader, pred)
	case valir.ComprehensionExists:
		pred := e.emitExpr(x.Predicate, thisVar, thisMsg, thisFD)
		return fmt.Sprintf("func() bool { %s { if %s { return true } }; return false }()", rangeHeader, pred)
	case valir.ComprehensionExistsOne:
		pred := e.emitExpr(x.Predicate, thisVar, thisMsg, thisFD)
		return fmt.Sprintf("func() bool { _c := 0; %s { if %s { _c++ } }; return _c == 1 }()", rangeHeader, pred)
	case valir.ComprehensionFilter:
		elemType := "any"
		if x.ValType.ElemType != nil {
			elemType = e.irTypeToGo(*x.ValType.ElemType)
		}
		pred := e.emitExpr(x.Predicate, thisVar, thisMsg, thisFD)
		itemVal := loopVar
		if x.ValType.ElemType != nil {
			itemVal = e.coerceToCELGoType(loopVar, *x.ValType.ElemType)
		}
		return fmt.Sprintf("func() []%s { var _out []%s; %s { if %s { _out = append(_out, %s) } }; return _out }()", elemType, elemType, rangeHeader, pred, itemVal)
	case valir.ComprehensionMap:
		elemType := "any"
		if x.ValType.ElemType != nil {
			elemType = e.irTypeToGo(*x.ValType.ElemType)
		}
		tr := e.emitExpr(x.Transform, thisVar, thisMsg, thisFD)
		if x.Predicate != nil {
			pred := e.emitExpr(x.Predicate, thisVar, thisMsg, thisFD)
			return fmt.Sprintf("func() []%s { var _out []%s; %s { if %s { _out = append(_out, %s) } }; return _out }()", elemType, elemType, rangeHeader, pred, tr)
		}
		return fmt.Sprintf("func() []%s { var _out []%s; %s { _out = append(_out, %s) }; return _out }()", elemType, elemType, rangeHeader, tr)
	default:
		return "false"
	}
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

func (e *fileEmitter) coerceToCELGoType(v string, t valir.ExprType) string {
	switch t.Kind {
	case valir.ExprKindInt64:
		return fmt.Sprintf("int64(%s)", v)
	case valir.ExprKindUint64:
		return fmt.Sprintf("uint64(%s)", v)
	case valir.ExprKindFloat64:
		return fmt.Sprintf("float64(%s)", v)
	case valir.ExprKindTimestamp:
		return fmt.Sprintf("func() %s { if %s != nil { return (%s).AsTime() }; return %s{} }()", stdIdent(e.g, timePkgPath, "Time"), v, v, stdIdent(e.g, timePkgPath, "Time"))
	case valir.ExprKindDuration:
		return fmt.Sprintf("func() %s { if %s != nil { return (%s).AsDuration() }; return 0 }()", stdIdent(e.g, timePkgPath, "Duration"), v, v)
	default:
		return v
	}
}

func (e *fileEmitter) irTypeToGo(t valir.ExprType) string {
	switch t.Kind {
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
		if t.ElemType != nil {
			return "[]" + e.irTypeToGo(*t.ElemType)
		}
		return "[]any"
	case valir.ExprKindMap:
		kt, vt := "any", "any"
		if t.KeyType != nil {
			kt = e.irTypeToGo(*t.KeyType)
		}
		if t.ElemType != nil {
			vt = e.irTypeToGo(*t.ElemType)
		}
		return "map[" + kt + "]" + vt
	default:
		return "any"
	}
}

func protoFieldToGoName(s string) string {
	var out []byte
	upper := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			upper = true
			continue
		}
		if upper && c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		upper = false
		out = append(out, c)
	}
	return string(out)
}
