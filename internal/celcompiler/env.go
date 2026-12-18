package celcompiler

import (
	"fmt"
	"regexp"
	"sort"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/ext"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/easyp-tech/protoc-gen-easyvalidate/valir"
)

// Compiler performs build-time CEL type-checking and strict AOT lowering into valir.Expr.
// It uses cel.dev/cel-go strictly at code generation time; generated code never imports cel-go.
type Compiler struct {
	files *protoregistry.Files
}

// New creates a build-time CEL compiler backed by the provided file descriptor registry.
func New(files *protoregistry.Files) *Compiler {
	return &Compiler{files: files}
}

// NewFromDescriptors constructs a Compiler from a slice of FileDescriptors (including imports).
func NewFromDescriptors(fds []protoreflect.FileDescriptor) (*Compiler, error) {
	reg := new(protoregistry.Files)
	seen := make(map[string]struct{})
	var add func(fd protoreflect.FileDescriptor) error
	add = func(fd protoreflect.FileDescriptor) error {
		if fd == nil {
			return nil
		}
		if _, ok := seen[fd.Path()]; ok {
			return nil
		}
		seen[fd.Path()] = struct{}{}
		imps := fd.Imports()
		for i := 0; i < imps.Len(); i++ {
			if err := add(imps.Get(i).FileDescriptor); err != nil {
				return err
			}
		}
		if _, err := reg.FindFileByPath(fd.Path()); err != nil {
			if err := reg.RegisterFile(fd); err != nil {
				return fmt.Errorf("register proto file %q: %w", fd.Path(), err)
			}
		}
		return nil
	}
	for _, fd := range fds {
		if err := add(fd); err != nil {
			return nil, err
		}
	}
	return New(reg), nil
}

// CompileFile compiles and lowers all message-level, field-level, nested, and predefined
// CEL expressions inside irFile, hoisting any constant regexes from matches("...") calls
// into irFile.Assets.Regexes.
func (c *Compiler) CompileFile(irFile *valir.File) []valir.Diagnostic {
	if irFile == nil {
		return nil
	}
	regexMap := make(map[string]string, len(irFile.Assets.Regexes))
	for _, ra := range irFile.Assets.Regexes {
		regexMap[ra.Pattern] = ra.ID
	}

	var diags []valir.Diagnostic
	for _, m := range irFile.Messages {
		diags = append(diags, c.compileMessageTree(irFile.Path, m, regexMap)...)
	}

	// Rebuild sorted deduplicated regex assets.
	assets := make([]valir.RegexAsset, 0, len(regexMap))
	for pat, id := range regexMap {
		assets = append(assets, valir.RegexAsset{ID: id, Pattern: pat})
	}
	sort.Slice(assets, func(i, j int) bool {
		if assets[i].ID != assets[j].ID {
			return assets[i].ID < assets[j].ID
		}
		return assets[i].Pattern < assets[j].Pattern
	})
	irFile.Assets.Regexes = assets
	return diags
}

func (c *Compiler) compileMessageTree(filePath string, m *valir.Message, regexMap map[string]string) []valir.Diagnostic {
	var diags []valir.Diagnostic

	if len(m.CEL) > 0 && m.Descriptor != nil {
		thisType := cel.ObjectType(string(m.Descriptor.FullName()))
		for _, r := range m.CEL {
			if d := c.compileRule(filePath, m.Name, "", thisType, nil, r, regexMap); d != nil {
				diags = append(diags, *d)
			}
		}
	}

	for _, fld := range m.Fields {
		if fld.Rules == nil {
			continue
		}
		diags = append(diags, c.compileFieldRules(filePath, m.Name, fld.Name, fld.Descriptor, fld.Rules, regexMap)...)
	}

	for _, nr := range m.NestedRules {
		if nr.Rules == nil || len(nr.Steps) == 0 {
			continue
		}
		targetFD := nr.Steps[len(nr.Steps)-1]
		diags = append(diags, c.compileFieldRules(filePath, m.Name, nr.Path, targetFD, nr.Rules, regexMap)...)
	}

	for _, nm := range m.Nested {
		diags = append(diags, c.compileMessageTree(filePath, nm, regexMap)...)
	}
	return diags
}

func (c *Compiler) compileFieldRules(
	filePath, msgName, fieldName string,
	fd protoreflect.FieldDescriptor,
	r *valir.FieldRules,
	regexMap map[string]string,
) []valir.Diagnostic {
	if r == nil {
		return nil
	}
	var diags []valir.Diagnostic

	if fd != nil {
		thisType := fieldToCELType(fd, false)
		for _, cr := range r.CEL {
			if d := c.compileRule(filePath, msgName, fieldName, thisType, nil, cr, regexMap); d != nil {
				diags = append(diags, *d)
			}
		}
		for _, pr := range r.Predefined {
			ruleType := fieldToCELType(pr.Extension, false)
			for _, cr := range pr.Rules {
				if d := c.compileRule(filePath, msgName, fieldName, thisType, &predefinedBinding{
					ruleType: ruleType,
					ruleVal:  pr.Value,
					extDesc:  pr.Extension,
				}, cr, regexMap); d != nil {
					diags = append(diags, *d)
				}
			}
		}
	}

	if r.Repeated != nil && r.Repeated.Items != nil && fd != nil {
		elemType := fieldToCELType(fd, true)
		for _, cr := range r.Repeated.Items.CEL {
			if d := c.compileRule(filePath, msgName, fieldName+"[]", elemType, nil, cr, regexMap); d != nil {
				diags = append(diags, *d)
			}
		}
		for _, pr := range r.Repeated.Items.Predefined {
			ruleType := fieldToCELType(pr.Extension, false)
			for _, cr := range pr.Rules {
				if d := c.compileRule(filePath, msgName, fieldName+"[]", elemType, &predefinedBinding{
					ruleType: ruleType,
					ruleVal:  pr.Value,
					extDesc:  pr.Extension,
				}, cr, regexMap); d != nil {
					diags = append(diags, *d)
				}
			}
		}
	}

	if r.Map != nil && fd != nil && fd.IsMap() {
		if r.Map.Keys != nil {
			diags = append(diags, c.compileFieldRules(filePath, msgName, fieldName+".key", fd.MapKey(), r.Map.Keys, regexMap)...)
		}
		if r.Map.Values != nil {
			diags = append(diags, c.compileFieldRules(filePath, msgName, fieldName+".value", fd.MapValue(), r.Map.Values, regexMap)...)
		}
	}

	return diags
}

type predefinedBinding struct {
	ruleType *cel.Type
	ruleVal  protoreflect.Value
	extDesc  protoreflect.ExtensionDescriptor
}

func (c *Compiler) compileRule(
	filePath, msgName, fieldName string,
	thisType *cel.Type,
	predef *predefinedBinding,
	r *valir.CELRule,
	regexMap map[string]string,
) *valir.Diagnostic {
	env, err := c.newEnv(thisType, predef)
	if err != nil {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   r.ID,
			Detail:   fmt.Sprintf("create CEL env: %v", err),
		}
	}

	checked, issues := env.Compile(r.Expression)
	if issues != nil && issues.Err() != nil {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   r.ID,
			Detail:   fmt.Sprintf("CEL compile error in %q: %v", r.Expression, issues.Err()),
		}
	}

	outType := checked.OutputType()
	if outType != cel.BoolType && outType != cel.StringType {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   r.ID,
			Detail:   fmt.Sprintf("CEL expression %q must evaluate to bool or string, got %s", r.Expression, outType),
		}
	}

	lowered, err := lowerCheckedAST(checked.NativeRep(), c.files, predef, regexMap)
	if err != nil {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   r.ID,
			Detail:   fmt.Sprintf("strict AOT CEL lowering error in %q: %v", r.Expression, err),
		}
	}
	r.Compiled = lowered
	return nil
}

func (c *Compiler) newEnv(thisType *cel.Type, predef *predefinedBinding) (*cel.Env, error) {
	opts := []cel.EnvOption{
		cel.TypeDescs(c.files),
		ext.Strings(),
		cel.Variable("this", thisType),
		cel.Variable("now", cel.TimestampType),
		protovalidateFunctions(),
	}
	if predef != nil {
		opts = append(opts, cel.Variable("rule", predef.ruleType))
		// Also declare `rules` as dyn for predefined rules calling getField(rules, '...').
		opts = append(opts, cel.Variable("rules", cel.DynType))
	}
	return cel.NewEnv(opts...)
}

func protovalidateFunctions() cel.EnvOption {
	return cel.Lib(pvLib{})
}

type pvLib struct{}

func (pvLib) CompileOptions() []cel.EnvOption {
	return []cel.EnvOption{
		cel.Function("isEmail",
			cel.MemberOverload("string_is_email_bool", []*cel.Type{cel.StringType}, cel.BoolType),
		),
		cel.Function("isHostname",
			cel.MemberOverload("string_is_hostname_bool", []*cel.Type{cel.StringType}, cel.BoolType),
		),
		cel.Function("isIp",
			cel.MemberOverload("string_is_ip_bool", []*cel.Type{cel.StringType}, cel.BoolType),
			cel.MemberOverload("string_is_ip_int_bool", []*cel.Type{cel.StringType, cel.IntType}, cel.BoolType),
		),
		cel.Function("isIpPrefix",
			cel.MemberOverload("string_is_ip_prefix_bool", []*cel.Type{cel.StringType}, cel.BoolType),
			cel.MemberOverload("string_is_ip_prefix_int_bool", []*cel.Type{cel.StringType, cel.IntType}, cel.BoolType),
			cel.MemberOverload("string_is_ip_prefix_bool_bool", []*cel.Type{cel.StringType, cel.BoolType}, cel.BoolType),
			cel.MemberOverload("string_is_ip_prefix_int_bool_bool", []*cel.Type{cel.StringType, cel.IntType, cel.BoolType}, cel.BoolType),
		),
		cel.Function("isUri",
			cel.MemberOverload("string_is_uri_bool", []*cel.Type{cel.StringType}, cel.BoolType),
		),
		cel.Function("isUriRef",
			cel.MemberOverload("string_is_uri_ref_bool", []*cel.Type{cel.StringType}, cel.BoolType),
		),
		cel.Function("isHostAndPort",
			cel.MemberOverload("string_is_host_and_port_bool", []*cel.Type{cel.StringType, cel.BoolType}, cel.BoolType),
		),
		cel.Function("isNan",
			cel.MemberOverload("double_is_nan_bool", []*cel.Type{cel.DoubleType}, cel.BoolType),
		),
		cel.Function("isInf",
			cel.MemberOverload("double_is_inf_bool", []*cel.Type{cel.DoubleType}, cel.BoolType),
			cel.MemberOverload("double_is_inf_int_bool", []*cel.Type{cel.DoubleType, cel.IntType}, cel.BoolType),
		),
		cel.Function("unique",
			cel.MemberOverload("list_unique_bool", []*cel.Type{cel.ListType(cel.TypeParamType("T"))}, cel.BoolType),
		),
		cel.Function("getField",
			cel.Overload("get_field_any", []*cel.Type{cel.DynType, cel.StringType}, cel.DynType),
		),
	}
}

func (pvLib) ProgramOptions() []cel.ProgramOption { return nil }

func fieldToCELType(fd protoreflect.FieldDescriptor, unwrapRepeated bool) *cel.Type {
	if fd == nil {
		return cel.DynType
	}
	if fd.IsMap() && !unwrapRepeated {
		return cel.MapType(scalarToCELType(fd.MapKey()), scalarToCELType(fd.MapValue()))
	}
	if fd.Cardinality() == protoreflect.Repeated && !unwrapRepeated {
		return cel.ListType(scalarToCELType(fd))
	}
	return scalarToCELType(fd)
}

func scalarToCELType(fd protoreflect.FieldDescriptor) *cel.Type {
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return cel.BoolType
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind,
		protoreflect.EnumKind:
		return cel.IntType
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return cel.UintType
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return cel.DoubleType
	case protoreflect.StringKind:
		return cel.StringType
	case protoreflect.BytesKind:
		return cel.BytesType
	case protoreflect.MessageKind, protoreflect.GroupKind:
		fullName := string(fd.Message().FullName())
		switch fullName {
		case "google.protobuf.Timestamp":
			return cel.TimestampType
		case "google.protobuf.Duration":
			return cel.DurationType
		case "google.protobuf.BoolValue":
			return cel.BoolType
		case "google.protobuf.Int32Value", "google.protobuf.Int64Value":
			return cel.IntType
		case "google.protobuf.UInt32Value", "google.protobuf.UInt64Value":
			return cel.UintType
		case "google.protobuf.FloatValue", "google.protobuf.DoubleValue":
			return cel.DoubleType
		case "google.protobuf.StringValue":
			return cel.StringType
		case "google.protobuf.BytesValue":
			return cel.BytesType
		default:
			return cel.ObjectType(fullName)
		}
	default:
		return cel.DynType
	}
}

func validateHoistedRegex(pattern string, regexMap map[string]string) (string, error) {
	if _, err := regexp.Compile(pattern); err != nil {
		return "", fmt.Errorf("invalid RE2 regex in CEL matches(%q): %w", pattern, err)
	}
	return valir.RegisterRegexAsset(regexMap, pattern), nil
}
