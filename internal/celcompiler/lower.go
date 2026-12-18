package celcompiler

import (
	"errors"
	"fmt"
	"time"

	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// ErrUnsupportedCELConstruct indicates a CEL feature outside strict AOT compilation.
var ErrUnsupportedCELConstruct = errors.New("unsupported CEL construct in strict AOT mode")

func lowerCheckedAST(
	checked *ast.AST,
	files *protoregistry.Files,
	predef *predefinedBinding,
	regexMap map[string]string,
) (valir.Expr, error) {
	l := &lowerer{
		ast:      checked,
		files:    files,
		predef:   predef,
		regexMap: regexMap,
	}
	return l.lowerExpr(checked.Expr())
}

type lowerer struct {
	ast      *ast.AST
	files    *protoregistry.Files
	predef   *predefinedBinding
	regexMap map[string]string
}

func (l *lowerer) typeOf(id int64) valir.ExprType {
	t := l.ast.GetType(id)
	return celTypeToIR(t)
}

func celTypeToIR(t *types.Type) valir.ExprType {
	if t == nil {
		return valir.ExprType{Kind: valir.ExprKindUnknown}
	}
	switch t.Kind() {
	case types.BoolKind:
		return valir.ExprType{Kind: valir.ExprKindBool}
	case types.IntKind:
		return valir.ExprType{Kind: valir.ExprKindInt64}
	case types.UintKind:
		return valir.ExprType{Kind: valir.ExprKindUint64}
	case types.DoubleKind:
		return valir.ExprType{Kind: valir.ExprKindFloat64}
	case types.StringKind:
		return valir.ExprType{Kind: valir.ExprKindString}
	case types.BytesKind:
		return valir.ExprType{Kind: valir.ExprKindBytes}
	case types.DurationKind:
		return valir.ExprType{Kind: valir.ExprKindDuration}
	case types.TimestampKind:
		return valir.ExprType{Kind: valir.ExprKindTimestamp}
	case types.NullTypeKind:
		return valir.ExprType{Kind: valir.ExprKindNull}
	case types.ListKind:
		var elem valir.ExprType
		if params := t.Parameters(); len(params) == 1 {
			elem = celTypeToIR(params[0])
		}
		return valir.ExprType{Kind: valir.ExprKindList, ElemType: &elem}
	case types.MapKind:
		var kt, vt valir.ExprType
		if params := t.Parameters(); len(params) == 2 {
			kt = celTypeToIR(params[0])
			vt = celTypeToIR(params[1])
		}
		return valir.ExprType{Kind: valir.ExprKindMap, KeyType: &kt, ElemType: &vt}
	case types.StructKind:
		name := t.TypeName()
		if name == "google.protobuf.Timestamp" {
			return valir.ExprType{Kind: valir.ExprKindTimestamp, MessageName: name}
		}
		if name == "google.protobuf.Duration" {
			return valir.ExprType{Kind: valir.ExprKindDuration, MessageName: name}
		}
		return valir.ExprType{Kind: valir.ExprKindMessage, MessageName: name}
	default:
		return valir.ExprType{Kind: valir.ExprKindUnknown}
	}
}

func (l *lowerer) lowerExpr(e ast.Expr) (valir.Expr, error) {
	if e == nil {
		return nil, fmt.Errorf("%w: nil expression", ErrUnsupportedCELConstruct)
	}
	et := l.typeOf(e.ID())

	// Check for constant enum/identifier reference folded by cel-go type checker.
	if ref := l.ast.ReferenceMap()[e.ID()]; ref != nil && ref.Value != nil {
		return literalFromRefVal(ref.Value, et)
	}

	switch e.Kind() {
	case ast.LiteralKind:
		return literalFromRefVal(e.AsLiteral(), et)

	case ast.IdentKind:
		name := e.AsIdent()
		if name == "rule" && l.predef != nil {
			return literalFromProtoValue(l.predef.extDesc, l.predef.ruleVal)
		}
		if name == "rules" {
			return nil, fmt.Errorf("%w: bare 'rules' reference outside getField()", ErrUnsupportedCELConstruct)
		}
		return &valir.IdentExpr{ValType: et, Name: name}, nil

	case ast.SelectKind:
		sel := e.AsSelect()
		op, err := l.lowerExpr(sel.Operand())
		if err != nil {
			return nil, err
		}
		fieldNum := int32(0)
		if op.Type().Kind == valir.ExprKindMessage && l.files != nil {
			if desc, err := l.files.FindDescriptorByName(protoreflect.FullName(op.Type().MessageName)); err == nil {
				if md, ok := desc.(protoreflect.MessageDescriptor); ok {
					if fd := md.Fields().ByName(protoreflect.Name(sel.FieldName())); fd != nil {
						fieldNum = int32(fd.Number())
					}
				}
			}
		}
		if sel.IsTestOnly() {
			et = valir.ExprType{Kind: valir.ExprKindBool}
		}
		return &valir.SelectExpr{
			ValType:     et,
			Operand:     op,
			FieldName:   sel.FieldName(),
			FieldNumber: fieldNum,
			TestOnly:    sel.IsTestOnly(),
		}, nil

	case ast.ListKind:
		le := e.AsList()
		elems := make([]valir.Expr, 0, len(le.Elements()))
		for _, item := range le.Elements() {
			li, err := l.lowerExpr(item)
			if err != nil {
				return nil, err
			}
			elems = append(elems, li)
		}
		return &valir.ListExpr{ValType: et, Elems: elems}, nil

	case ast.MapKind:
		me := e.AsMap()
		entries := make([]valir.MapEntry, 0, len(me.Entries()))
		for _, raw := range me.Entries() {
			entry := raw.AsMapEntry()
			k, err := l.lowerExpr(entry.Key())
			if err != nil {
				return nil, err
			}
			v, err := l.lowerExpr(entry.Value())
			if err != nil {
				return nil, err
			}
			entries = append(entries, valir.MapEntry{Key: k, Value: v})
		}
		return &valir.MapExpr{ValType: et, Entries: entries}, nil

	case ast.CallKind:
		return l.lowerCall(e, et)

	case ast.ComprehensionKind:
		return l.lowerComprehension(e, et)

	case ast.StructKind:
		return nil, fmt.Errorf("%w: dynamic protobuf struct literal construction in CEL", ErrUnsupportedCELConstruct)

	default:
		return nil, fmt.Errorf("%w: AST kind %v", ErrUnsupportedCELConstruct, e.Kind())
	}
}

func (l *lowerer) lowerCall(e ast.Expr, et valir.ExprType) (valir.Expr, error) {
	call := e.AsCall()
	fn := call.FunctionName()
	args := call.Args()

	// Compile-time getField(rules, 'field') folding for predefined rules.
	if fn == "getField" && len(args) == 2 && l.predef != nil {
		if args[0].Kind() == ast.IdentKind && args[0].AsIdent() == "rules" && args[1].Kind() == ast.LiteralKind {
			return literalFromProtoValue(l.predef.extDesc, l.predef.ruleVal)
		}
		return nil, fmt.Errorf("%w: dynamic getField() outside predefined rules", ErrUnsupportedCELConstruct)
	}

	// Unary operators.
	switch fn {
	case operators.LogicalNot:
		if len(args) == 1 {
			op, err := l.lowerExpr(args[0])
			if err != nil {
				return nil, err
			}
			return &valir.UnaryExpr{ValType: valir.ExprType{Kind: valir.ExprKindBool}, Op: valir.UnaryNot, Operand: op}, nil
		}
	case operators.Negate:
		if len(args) == 1 {
			op, err := l.lowerExpr(args[0])
			if err != nil {
				return nil, err
			}
			return &valir.UnaryExpr{ValType: et, Op: valir.UnaryNeg, Operand: op}, nil
		}
	case operators.NotStrictlyFalse:
		if len(args) == 1 {
			return l.lowerExpr(args[0])
		}
	case operators.Conditional:
		if len(args) == 3 {
			cond, err := l.lowerExpr(args[0])
			if err != nil {
				return nil, err
			}
			tb, err := l.lowerExpr(args[1])
			if err != nil {
				return nil, err
			}
			fb, err := l.lowerExpr(args[2])
			if err != nil {
				return nil, err
			}
			return &valir.TernaryExpr{ValType: et, Cond: cond, TrueBranch: tb, FalseBranch: fb}, nil
		}
	case operators.Index:
		if len(args) == 2 {
			op, err := l.lowerExpr(args[0])
			if err != nil {
				return nil, err
			}
			idx, err := l.lowerExpr(args[1])
			if err != nil {
				return nil, err
			}
			return &valir.IndexExpr{ValType: et, Operand: op, Index: idx}, nil
		}
	}

	// Binary operators.
	if bop, ok := mapBinaryOp(fn); ok && len(args) == 2 {
		left, err := l.lowerExpr(args[0])
		if err != nil {
			return nil, err
		}
		right, err := l.lowerExpr(args[1])
		if err != nil {
			return nil, err
		}
		return &valir.BinaryExpr{ValType: et, Op: bop, Left: left, Right: right}, nil
	}

	// Whitelisted built-in, strings extension, and protovalidate functions.
	if !isSupportedFunction(fn) {
		return nil, fmt.Errorf("%w: function %q", ErrUnsupportedCELConstruct, fn)
	}

	var target valir.Expr
	if call.IsMemberFunction() {
		var err error
		target, err = l.lowerExpr(call.Target())
		if err != nil {
			return nil, err
		}
	}
	loweredArgs := make([]valir.Expr, 0, len(args))
	for _, a := range args {
		la, err := l.lowerExpr(a)
		if err != nil {
			return nil, err
		}
		loweredArgs = append(loweredArgs, la)
	}

	// Constant fold duration("1h") and timestamp("2025-01-01T00:00:00Z").
	if fn == "duration" && target == nil && len(loweredArgs) == 1 {
		if lit, ok := loweredArgs[0].(*valir.LiteralExpr); ok && lit.ValType.Kind == valir.ExprKindString {
			d, err := time.ParseDuration(lit.StringVal)
			if err != nil {
				return nil, fmt.Errorf("invalid duration literal %q: %w", lit.StringVal, err)
			}
			return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindDuration}, DurationVal: d}, nil
		}
	}
	if fn == "timestamp" && target == nil && len(loweredArgs) == 1 {
		if lit, ok := loweredArgs[0].(*valir.LiteralExpr); ok && lit.ValType.Kind == valir.ExprKindString {
			ts, err := time.Parse(time.RFC3339Nano, lit.StringVal)
			if err != nil {
				return nil, fmt.Errorf("invalid timestamp literal %q: %w", lit.StringVal, err)
			}
			return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindTimestamp}, TimestampVal: ts}, nil
		}
	}

	// Hoist constant regexes for matches().
	var regexAssetID string
	if fn == "matches" {
		var patExpr valir.Expr
		if target != nil && len(loweredArgs) == 1 {
			patExpr = loweredArgs[0]
		} else if target == nil && len(loweredArgs) == 2 {
			patExpr = loweredArgs[1]
		}
		if lit, ok := patExpr.(*valir.LiteralExpr); ok && lit.ValType.Kind == valir.ExprKindString {
			id, err := validateHoistedRegex(lit.StringVal, l.regexMap)
			if err != nil {
				return nil, err
			}
			regexAssetID = id
		} else {
			return nil, fmt.Errorf("%w: non-constant regex argument to matches()", ErrUnsupportedCELConstruct)
		}
	}

	return &valir.CallExpr{
		ValType:      et,
		Function:     fn,
		Target:       target,
		Args:         loweredArgs,
		RegexAssetID: regexAssetID,
	}, nil
}

func (l *lowerer) lowerComprehension(e ast.Expr, et valir.ExprType) (valir.Expr, error) {
	comp := e.AsComprehension()
	iterRange, err := l.lowerExpr(comp.IterRange())
	if err != nil {
		return nil, err
	}
	iterVar := comp.IterVar()
	accuInit := comp.AccuInit()
	loopStep := comp.LoopStep()
	result := comp.Result()

	// Unwrap @not_strictly_false(...) around loopStep when present.
	stepUnwrapped := loopStep
	if stepUnwrapped.Kind() == ast.CallKind && stepUnwrapped.AsCall().FunctionName() == operators.NotStrictlyFalse && len(stepUnwrapped.AsCall().Args()) == 1 {
		stepUnwrapped = stepUnwrapped.AsCall().Args()[0]
	}

	// Pattern 1: all(x, pred) -> init=true, step=(__result__ && pred), result=__result__
	if accuInit.Kind() == ast.LiteralKind {
		if bv, ok := accuInit.AsLiteral().Value().(bool); ok && bv {
			if stepUnwrapped.Kind() == ast.CallKind && stepUnwrapped.AsCall().FunctionName() == operators.LogicalAnd && len(stepUnwrapped.AsCall().Args()) == 2 {
				pred, err := l.lowerExpr(stepUnwrapped.AsCall().Args()[1])
				if err != nil {
					return nil, err
				}
				return &valir.ComprehensionExpr{
					ValType:   valir.ExprType{Kind: valir.ExprKindBool},
					Kind:      valir.ComprehensionAll,
					IterRange: iterRange,
					IterVar:   iterVar,
					Predicate: pred,
				}, nil
			}
		}
		// Pattern 2: exists(x, pred) -> init=false, step=(__result__ || pred), result=__result__
		if bv, ok := accuInit.AsLiteral().Value().(bool); ok && !bv {
			if stepUnwrapped.Kind() == ast.CallKind && stepUnwrapped.AsCall().FunctionName() == operators.LogicalOr && len(stepUnwrapped.AsCall().Args()) == 2 {
				pred, err := l.lowerExpr(stepUnwrapped.AsCall().Args()[1])
				if err != nil {
					return nil, err
				}
				return &valir.ComprehensionExpr{
					ValType:   valir.ExprType{Kind: valir.ExprKindBool},
					Kind:      valir.ComprehensionExists,
					IterRange: iterRange,
					IterVar:   iterVar,
					Predicate: pred,
				}, nil
			}
		}
		// Pattern 3: exists_one(x, pred) -> init=0, step=(pred ? __result__+1 : __result__), result=(__result__ == 1)
		if iv, ok := accuInit.AsLiteral().Value().(int64); ok && iv == 0 {
			if stepUnwrapped.Kind() == ast.CallKind && stepUnwrapped.AsCall().FunctionName() == operators.Conditional && len(stepUnwrapped.AsCall().Args()) == 3 &&
				result.Kind() == ast.CallKind && result.AsCall().FunctionName() == operators.Equals {
				pred, err := l.lowerExpr(stepUnwrapped.AsCall().Args()[0])
				if err != nil {
					return nil, err
				}
				return &valir.ComprehensionExpr{
					ValType:   valir.ExprType{Kind: valir.ExprKindBool},
					Kind:      valir.ComprehensionExistsOne,
					IterRange: iterRange,
					IterVar:   iterVar,
					Predicate: pred,
				}, nil
			}
		}
	}

	// Pattern 4 & 5: filter(x, pred) / map(x, [pred,] transform) -> init=[], step=(cond ? __result__+[elem] : __result__) or (__result__+[transform])
	if accuInit.Kind() == ast.ListKind && len(accuInit.AsList().Elements()) == 0 {
		if stepUnwrapped.Kind() == ast.CallKind && stepUnwrapped.AsCall().FunctionName() == operators.Conditional && len(stepUnwrapped.AsCall().Args()) == 3 {
			condNode := stepUnwrapped.AsCall().Args()[0]
			trueNode := stepUnwrapped.AsCall().Args()[1]
			if trueNode.Kind() == ast.CallKind && trueNode.AsCall().FunctionName() == operators.Add && len(trueNode.AsCall().Args()) == 2 {
				rhs := trueNode.AsCall().Args()[1]
				if rhs.Kind() == ast.ListKind && len(rhs.AsList().Elements()) == 1 {
					elemNode := rhs.AsList().Elements()[0]
					pred, err := l.lowerExpr(condNode)
					if err != nil {
						return nil, err
					}
					if elemNode.Kind() == ast.IdentKind && elemNode.AsIdent() == iterVar {
						return &valir.ComprehensionExpr{
							ValType:   et,
							Kind:      valir.ComprehensionFilter,
							IterRange: iterRange,
							IterVar:   iterVar,
							Predicate: pred,
						}, nil
					}
					tr, err := l.lowerExpr(elemNode)
					if err != nil {
						return nil, err
					}
					return &valir.ComprehensionExpr{
						ValType:   et,
						Kind:      valir.ComprehensionMap,
						IterRange: iterRange,
						IterVar:   iterVar,
						Predicate: pred,
						Transform: tr,
					}, nil
				}
			}
		}
		if stepUnwrapped.Kind() == ast.CallKind && stepUnwrapped.AsCall().FunctionName() == operators.Add && len(stepUnwrapped.AsCall().Args()) == 2 {
			rhs := stepUnwrapped.AsCall().Args()[1]
			if rhs.Kind() == ast.ListKind && len(rhs.AsList().Elements()) == 1 {
				tr, err := l.lowerExpr(rhs.AsList().Elements()[0])
				if err != nil {
					return nil, err
				}
				return &valir.ComprehensionExpr{
					ValType:   et,
					Kind:      valir.ComprehensionMap,
					IterRange: iterRange,
					IterVar:   iterVar,
					Transform: tr,
				}, nil
			}
		}
	}

	return nil, fmt.Errorf("%w: unrecognized comprehension form", ErrUnsupportedCELConstruct)
}

func mapBinaryOp(fn string) (valir.BinaryOp, bool) {
	switch fn {
	case operators.LogicalAnd:
		return valir.BinaryAnd, true
	case operators.LogicalOr:
		return valir.BinaryOr, true
	case operators.Equals:
		return valir.BinaryEq, true
	case operators.NotEquals:
		return valir.BinaryNeq, true
	case operators.Less:
		return valir.BinaryLt, true
	case operators.LessEquals:
		return valir.BinaryLte, true
	case operators.Greater:
		return valir.BinaryGt, true
	case operators.GreaterEquals:
		return valir.BinaryGte, true
	case operators.Add:
		return valir.BinaryAdd, true
	case operators.Subtract:
		return valir.BinarySub, true
	case operators.Multiply:
		return valir.BinaryMul, true
	case operators.Divide:
		return valir.BinaryDiv, true
	case operators.Modulo:
		return valir.BinaryMod, true
	case operators.In:
		return valir.BinaryIn, true
	default:
		return 0, false
	}
}

func isSupportedFunction(fn string) bool {
	switch fn {
	case "size",
		"contains", "startsWith", "endsWith", "matches",
		"lowerAscii", "upperAscii", "trim", "split", "replace", "format",
		"indexOf", "lastIndexOf", "substring", "charAt", "reverse", "join",
		"isEmail", "isHostname", "isIp", "isIpPrefix", "isUri", "isUriRef",
		"isHostAndPort", "isNan", "isInf", "unique",
		"int", "uint", "double", "string", "bytes", "bool",
		"duration", "timestamp",
		"getSeconds", "getMilliseconds", "getMinutes", "getHours", "getFullYear", "getMonth", "getDate", "getDayOfWeek":
		return true
	default:
		return false
	}
}

func literalFromRefVal(v any, et valir.ExprType) (valir.Expr, error) {
	type valuer interface{ Value() any }
	raw := v
	if rv, ok := v.(valuer); ok {
		raw = rv.Value()
	}
	switch x := raw.(type) {
	case bool:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBool}, BoolVal: x}, nil
	case int64:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindInt64}, IntVal: x}, nil
	case uint64:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindUint64}, UintVal: x}, nil
	case float64:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindFloat64}, FloatVal: x}, nil
	case string:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindString}, StringVal: x}, nil
	case []byte:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBytes}, BytesVal: append([]byte(nil), x...)}, nil
	case nil:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindNull}}, nil
	default:
		return nil, fmt.Errorf("%w: literal value of Go type %T (ir=%v)", ErrUnsupportedCELConstruct, raw, et.Kind)
	}
}

func literalFromProtoValue(fd protoreflect.FieldDescriptor, v protoreflect.Value) (valir.Expr, error) {
	if fd.IsList() {
		list := v.List()
		elems := make([]valir.Expr, 0, list.Len())
		var elemType valir.ExprType
		for i := 0; i < list.Len(); i++ {
			el, err := scalarProtoLiteral(fd.Kind(), list.Get(i))
			if err != nil {
				return nil, err
			}
			elemType = el.Type()
			elems = append(elems, el)
		}
		return &valir.ListExpr{
			ValType: valir.ExprType{Kind: valir.ExprKindList, ElemType: &elemType},
			Elems:   elems,
		}, nil
	}
	return scalarProtoLiteral(fd.Kind(), v)
}

func scalarProtoLiteral(kind protoreflect.Kind, v protoreflect.Value) (valir.Expr, error) {
	switch kind {
	case protoreflect.BoolKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBool}, BoolVal: v.Bool()}, nil
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindInt64}, IntVal: v.Int()}, nil
	case protoreflect.EnumKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindInt64}, IntVal: int64(v.Enum())}, nil
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindUint64}, UintVal: v.Uint()}, nil
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindFloat64}, FloatVal: v.Float()}, nil
	case protoreflect.StringKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindString}, StringVal: v.String()}, nil
	case protoreflect.BytesKind:
		return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindBytes}, BytesVal: append([]byte(nil), v.Bytes()...)}, nil
	case protoreflect.MessageKind:
		msg := v.Message()
		if !msg.IsValid() {
			return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindNull}}, nil
		}
		md := msg.Descriptor()
		switch string(md.FullName()) {
		case "google.protobuf.BoolValue",
			"google.protobuf.Int32Value", "google.protobuf.Int64Value",
			"google.protobuf.UInt32Value", "google.protobuf.UInt64Value",
			"google.protobuf.FloatValue", "google.protobuf.DoubleValue",
			"google.protobuf.StringValue", "google.protobuf.BytesValue":
			valFD := md.Fields().ByNumber(1)
			return scalarProtoLiteral(valFD.Kind(), msg.Get(valFD))
		case "google.protobuf.Timestamp":
			sec := msg.Get(md.Fields().ByNumber(1)).Int()
			nanos := msg.Get(md.Fields().ByNumber(2)).Int()
			return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindTimestamp}, TimestampVal: time.Unix(sec, nanos).UTC()}, nil
		case "google.protobuf.Duration":
			sec := msg.Get(md.Fields().ByNumber(1)).Int()
			nanos := msg.Get(md.Fields().ByNumber(2)).Int()
			return &valir.LiteralExpr{ValType: valir.ExprType{Kind: valir.ExprKindDuration}, DurationVal: time.Duration(sec)*time.Second + time.Duration(nanos)}, nil
		default:
			return nil, fmt.Errorf("%w: predefined rule literal of message type %s", ErrUnsupportedCELConstruct, md.FullName())
		}
	default:
		return nil, fmt.Errorf("%w: predefined rule literal of kind %s", ErrUnsupportedCELConstruct, kind)
	}
}
