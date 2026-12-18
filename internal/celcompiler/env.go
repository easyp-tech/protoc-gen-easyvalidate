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

const (
	wellKnownTimestamp = "google.protobuf.Timestamp"
	wellKnownDuration  = "google.protobuf.Duration"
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
	for _, fd := range fds {
		err := registerDescriptorTree(reg, seen, fd)
		if err != nil {
			return nil, err
		}
	}

	return New(reg), nil
}

func registerDescriptorTree(reg *protoregistry.Files, seen map[string]struct{}, fd protoreflect.FileDescriptor) error {
	if fd == nil {
		return nil
	}
	if _, ok := seen[fd.Path()]; ok {
		return nil
	}
	seen[fd.Path()] = struct{}{}
	imps := fd.Imports()
	for idx := range imps.Len() {
		err := registerDescriptorTree(reg, seen, imps.Get(idx).FileDescriptor)
		if err != nil {
			return err
		}
	}
	_, err := reg.FindFileByPath(fd.Path())
	if err != nil {
		regErr := reg.RegisterFile(fd)
		if regErr != nil {
			return fmt.Errorf("register proto file %q: %w", fd.Path(), regErr)
		}
	}

	return nil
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
	for _, msgIR := range irFile.Messages {
		diags = append(diags, c.compileMessageTree(irFile.Path, msgIR, regexMap)...)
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

func (c *Compiler) compileMessageTree(filePath string, msgIR *valir.Message, regexMap map[string]string) []valir.Diagnostic {
	diags := c.compileMessageCEL(filePath, msgIR, regexMap)
	for _, fld := range msgIR.Fields {
		diags = append(diags, c.compileFieldRules(filePath, msgIR.Name, fld.Name, fld.Descriptor, fld.Rules, regexMap)...)
	}
	for _, nr := range msgIR.NestedRules {
		if nr.Rules == nil || len(nr.Steps) == 0 {
			continue
		}
		targetFD := nr.Steps[len(nr.Steps)-1]
		diags = append(diags, c.compileFieldRules(filePath, msgIR.Name, nr.Path, targetFD, nr.Rules, regexMap)...)
	}
	for _, nestedMsg := range msgIR.Nested {
		diags = append(diags, c.compileMessageTree(filePath, nestedMsg, regexMap)...)
	}

	return diags
}

func (c *Compiler) compileMessageCEL(filePath string, msgIR *valir.Message, regexMap map[string]string) []valir.Diagnostic {
	if len(msgIR.CEL) == 0 || msgIR.Descriptor == nil {
		return nil
	}
	thisType := cel.ObjectType(string(msgIR.Descriptor.FullName()))

	return c.compileRuleBatch(filePath, msgIR.Name, "", thisType, msgIR.CEL, nil, regexMap)
}

func (c *Compiler) compileFieldRules(
	filePath, msgName, fieldName string,
	fd protoreflect.FieldDescriptor,
	rules *valir.FieldRules,
	regexMap map[string]string,
) []valir.Diagnostic {
	if rules == nil || fd == nil {
		return nil
	}
	thisType := fieldToCELType(fd, false)
	diags := c.compileRuleBatch(filePath, msgName, fieldName, thisType, rules.CEL, rules.Predefined, regexMap)

	if rules.Repeated != nil && rules.Repeated.Items != nil {
		elemType := fieldToCELType(fd, true)
		items := rules.Repeated.Items
		diags = append(diags, c.compileRuleBatch(filePath, msgName, fieldName+"[]", elemType, items.CEL, items.Predefined, regexMap)...)
	}
	if rules.Map != nil && fd.IsMap() {
		diags = append(diags, c.compileFieldRules(filePath, msgName, fieldName+".key", fd.MapKey(), rules.Map.Keys, regexMap)...)
		diags = append(diags, c.compileFieldRules(filePath, msgName, fieldName+".value", fd.MapValue(), rules.Map.Values, regexMap)...)
	}

	return diags
}

func (c *Compiler) compileRuleBatch(
	filePath, msgName, fieldName string,
	thisType *cel.Type,
	celRules []*valir.CELRule,
	predefined []*valir.PredefinedRuleRef,
	regexMap map[string]string,
) []valir.Diagnostic {
	var diags []valir.Diagnostic
	for _, cr := range celRules {
		diag := c.compileRule(filePath, msgName, fieldName, thisType, nil, cr, regexMap)
		if diag != nil {
			diags = append(diags, *diag)
		}
	}
	for _, pr := range predefined {
		binding := &predefinedBinding{
			ruleType: fieldToCELType(pr.Extension, false),
			ruleVal:  pr.Value,
			extDesc:  pr.Extension,
		}
		for _, cr := range pr.Rules {
			diag := c.compileRule(filePath, msgName, fieldName, thisType, binding, cr, regexMap)
			if diag != nil {
				diags = append(diags, *diag)
			}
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
	rule *valir.CELRule,
	regexMap map[string]string,
) *valir.Diagnostic {
	env, err := c.newEnv(thisType, predef)
	if err != nil {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   rule.ID,
			Detail:   fmt.Sprintf("create CEL env: %v", err),
		}
	}

	checked, issues := env.Compile(rule.Expression)
	if issues != nil && issues.Err() != nil {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   rule.ID,
			Detail:   fmt.Sprintf("CEL compile error in %q: %v", rule.Expression, issues.Err()),
		}
	}

	outType := checked.OutputType()
	if outType != cel.BoolType && outType != cel.StringType {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   rule.ID,
			Detail:   fmt.Sprintf("CEL expression %q must evaluate to bool or string, got %s", rule.Expression, outType),
		}
	}

	lowered, err := lowerCheckedAST(checked.NativeRep(), c.files, predef, regexMap)
	if err != nil {
		return &valir.Diagnostic{
			Severity: valir.SeverityError,
			File:     filePath,
			Message:  msgName,
			Field:    fieldName,
			RuleID:   rule.ID,
			Detail:   fmt.Sprintf("strict AOT CEL lowering error in %q: %v", rule.Expression, err),
		}
	}
	rule.Compiled = lowered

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
	env, err := cel.NewEnv(opts...)
	if err != nil {
		return nil, fmt.Errorf("create cel env: %w", err)
	}

	return env, nil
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
		return messageToCELType(string(fd.Message().FullName()))
	default:
		return cel.DynType
	}
}

func messageToCELType(fullName string) *cel.Type {
	wellKnown := map[string]*cel.Type{
		wellKnownTimestamp:            cel.TimestampType,
		wellKnownDuration:             cel.DurationType,
		"google.protobuf.BoolValue":   cel.BoolType,
		"google.protobuf.Int32Value":  cel.IntType,
		"google.protobuf.Int64Value":  cel.IntType,
		"google.protobuf.UInt32Value": cel.UintType,
		"google.protobuf.UInt64Value": cel.UintType,
		"google.protobuf.FloatValue":  cel.DoubleType,
		"google.protobuf.DoubleValue": cel.DoubleType,
		"google.protobuf.StringValue": cel.StringType,
		"google.protobuf.BytesValue":  cel.BytesType,
	}
	if celType, ok := wellKnown[fullName]; ok {
		return celType
	}

	return cel.ObjectType(fullName)
}

func validateHoistedRegex(pattern string, regexMap map[string]string) (string, error) {
	_, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("invalid RE2 regex in CEL matches(%q): %w", pattern, err)
	}

	return valir.RegisterRegexAsset(regexMap, pattern), nil
}
