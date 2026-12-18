package valir

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	wellKnownFieldMask    = "google.protobuf.FieldMask"
	maxContextsPerMessage = 64
)

var (
	// ErrEmptyNestedPath indicates an empty nested rule or skipped_fields path.
	ErrEmptyNestedPath = errors.New("empty nested rule path")
	// ErrNonMessagePathSegment indicates a path traverses past a non-message field.
	ErrNonMessagePathSegment = errors.New("nested rule path traverses non-message segment")
	// ErrUnknownNestedField indicates a path segment does not exist on the target message.
	ErrUnknownNestedField = errors.New("unknown nested field")
	// ErrNonSingularPathSegment indicates an intermediate path segment is not a singular message.
	ErrNonSingularPathSegment = errors.New("intermediate nested path segment must be a singular message")
)

type resolvedNestedPath struct {
	steps  []protoreflect.FieldDescriptor
	target protoreflect.FieldDescriptor
}

func analyzeFiles(files []*File, msgByFullName map[string]*Message, opts ExtractOptions) []Diagnostic {
	var diags []Diagnostic

	// 1. Validate message & field rules, hoist regex assets, collect contexts, and mark HasOwnRules.
	for _, fileIR := range files {
		regexMap := make(map[string]string) // pattern -> asset ID
		for _, msgIR := range fileIR.Messages {
			diags = append(diags, analyzeMessageTree(fileIR, msgIR, regexMap)...)
		}
		fileIR.Assets.Regexes = finalizeRegexAssets(regexMap)
	}

	// 2. Compute transitive HasValidation across arbitrary cyclic message graphs (fixed-point).
	computeTransitiveValidation(files, msgByFullName)

	// 3. Validate global uniqueness of custom error codes and populate File.ExportedCodes.
	diags = append(diags, analyzeUniqueCodes(files, opts)...)

	return diags
}

func analyzeMessageTree(fileIR *File, msgIR *Message, regexMap map[string]string) []Diagnostic {
	ctxSet := collectMessageContexts(msgIR)

	diags := validateFieldMaskRef(fileIR.Path, msgIR)
	diags = append(diags, validateMessageOneofs(fileIR.Path, msgIR)...)
	diags = append(diags, validateNestedRules(fileIR.Path, msgIR, regexMap, ctxSet)...)
	diags = append(diags, validateDirectFields(fileIR.Path, msgIR, regexMap, ctxSet)...)

	if len(msgIR.CEL) > 0 || len(msgIR.MessageOneofs) > 0 || len(msgIR.NestedRules) > 0 {
		msgIR.HasOwnRules = true
	}
	if msgIR.PGVDisabled || msgIR.PGVIgnored {
		msgIR.HasOwnRules = false
	}

	diags = append(diags, finalizeMessageContexts(fileIR.Path, msgIR, ctxSet)...)

	for _, nestedMsg := range msgIR.Nested {
		diags = append(diags, analyzeMessageTree(fileIR, nestedMsg, regexMap)...)
	}

	return diags
}

func collectMessageContexts(msgIR *Message) map[string]struct{} {
	ctxSet := make(map[string]struct{})
	for _, name := range msgIR.DefaultContexts {
		ctxSet[name] = struct{}{}
	}
	for _, celRule := range msgIR.CEL {
		addContextNames(ctxSet, celRule.Contexts, celRule.SkipContexts)
	}
	for _, oneof := range msgIR.Oneofs {
		if oneof.Required {
			msgIR.HasOwnRules = true
		}
		addContextNames(ctxSet, oneof.Contexts, oneof.SkipContexts)
	}

	return ctxSet
}

func addContextNames(ctxSet map[string]struct{}, include, skip []string) {
	for _, name := range include {
		ctxSet[name] = struct{}{}
	}
	for _, name := range skip {
		ctxSet[name] = struct{}{}
	}
}

func validateFieldMaskRef(filePath string, msgIR *Message) []Diagnostic {
	if msgIR.FieldMaskField == "" {
		return nil
	}
	for _, fld := range msgIR.Fields {
		if fld.Name != msgIR.FieldMaskField {
			continue
		}
		if fld.MessageName != wellKnownFieldMask {
			return []Diagnostic{{
				Severity: SeverityError,
				File:     filePath,
				Message:  msgIR.Name,
				Field:    fld.Name,
				Detail:   fmt.Sprintf("field_mask_field %q must have type %s, got %q", msgIR.FieldMaskField, wellKnownFieldMask, fld.MessageName),
			}}
		}

		return nil
	}

	return []Diagnostic{{
		Severity: SeverityError,
		File:     filePath,
		Message:  msgIR.Name,
		Detail:   fmt.Sprintf("field_mask_field %q does not exist on message %s", msgIR.FieldMaskField, msgIR.Name),
	}}
}

func validateMessageOneofs(filePath string, msgIR *Message) []Diagnostic {
	if len(msgIR.MessageOneofs) == 0 {
		return nil
	}
	fieldByName := make(map[string]*Field, len(msgIR.Fields))
	for _, fld := range msgIR.Fields {
		fieldByName[fld.Name] = fld
	}
	var diags []Diagnostic
	for _, mo := range msgIR.MessageOneofs {
		if len(mo.Fields) == 0 {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     filePath,
				Message:  msgIR.Name,
				Detail:   "message oneof rule must list at least one field",
			})

			continue
		}
		diags = append(diags, validateOneofFieldList(filePath, msgIR.Name, mo.Fields, fieldByName)...)
	}

	return diags
}

func validateOneofFieldList(filePath, msgName string, names []string, fieldByName map[string]*Field) []Diagnostic {
	var diags []Diagnostic
	seen := make(map[string]struct{}, len(names))
	for _, fieldName := range names {
		if _, ok := fieldByName[fieldName]; !ok {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     filePath,
				Message:  msgName,
				Field:    fieldName,
				Detail:   fmt.Sprintf("message oneof rule references unknown field %q", fieldName),
			})
		}
		if _, dup := seen[fieldName]; dup {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     filePath,
				Message:  msgName,
				Field:    fieldName,
				Detail:   fmt.Sprintf("message oneof rule lists duplicate field %q", fieldName),
			})
		}
		seen[fieldName] = struct{}{}
	}

	return diags
}

func validateNestedRules(filePath string, msgIR *Message, regexMap map[string]string, ctxSet map[string]struct{}) []Diagnostic {
	var diags []Diagnostic
	for _, nr := range msgIR.NestedRules {
		resolved, err := resolveNestedPath(msgIR.Descriptor, nr.Path)
		if err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     filePath,
				Message:  msgIR.Name,
				Field:    nr.Path,
				Detail:   err.Error(),
			})

			continue
		}
		nr.Steps = resolved.steps
		diags = append(diags, validateFieldRules(filePath, msgIR.Name, nr.Path, resolved.target, nr.Rules, regexMap, ctxSet)...)
	}

	return diags
}

func validateDirectFields(filePath string, msgIR *Message, regexMap map[string]string, ctxSet map[string]struct{}) []Diagnostic {
	var diags []Diagnostic
	for _, fld := range msgIR.Fields {
		if fld.Rules == nil {
			continue
		}
		if fld.Rules.HasAnyRule() || len(fld.Rules.SkippedFields) > 0 {
			msgIR.HasOwnRules = true
		}
		diags = append(diags, validateFieldRules(filePath, msgIR.Name, fld.Name, fld.Descriptor, fld.Rules, regexMap, ctxSet)...)
	}

	return diags
}

func finalizeMessageContexts(filePath string, msgIR *Message, ctxSet map[string]struct{}) []Diagnostic {
	msgIR.ContextNames = make([]string, 0, len(ctxSet))
	for name := range ctxSet {
		msgIR.ContextNames = append(msgIR.ContextNames, name)
	}
	sort.Strings(msgIR.ContextNames)
	if len(msgIR.ContextNames) <= maxContextsPerMessage {
		return nil
	}

	return []Diagnostic{{
		Severity: SeverityError,
		File:     filePath,
		Message:  msgIR.Name,
		Detail: fmt.Sprintf(
			"message %s references %d contexts; maximum supported for zero-alloc bitmask is %d",
			msgIR.Name, len(msgIR.ContextNames), maxContextsPerMessage,
		),
	}}
}

func resolveNestedPath(md protoreflect.MessageDescriptor, path string) (resolvedNestedPath, error) {
	if path == "" {
		return resolvedNestedPath{}, ErrEmptyNestedPath
	}
	parts := strings.Split(path, ".")
	cur := md
	steps := make([]protoreflect.FieldDescriptor, 0, len(parts))
	for idx, part := range parts {
		if cur == nil {
			return resolvedNestedPath{}, fmt.Errorf("%w: path %q before %q", ErrNonMessagePathSegment, path, part)
		}
		fd := cur.Fields().ByName(protoreflect.Name(part))
		if fd == nil {
			return resolvedNestedPath{}, fmt.Errorf("%w: path %q field %q on %s", ErrUnknownNestedField, path, part, cur.FullName())
		}
		steps = append(steps, fd)
		if idx < len(parts)-1 {
			if fd.Kind() != protoreflect.MessageKind || fd.Cardinality() == protoreflect.Repeated {
				return resolvedNestedPath{}, fmt.Errorf("%w: path %q segment %q", ErrNonSingularPathSegment, path, part)
			}
			cur = fd.Message()
		}
	}

	return resolvedNestedPath{steps: steps, target: steps[len(steps)-1]}, nil
}

func validateFieldRules(
	file, msg, fieldName string,
	fd protoreflect.FieldDescriptor,
	rules *FieldRules,
	regexMap map[string]string,
	ctxSet map[string]struct{},
) []Diagnostic {
	if rules == nil {
		return nil
	}
	var diags []Diagnostic

	collectFieldRuleContexts(rules, ctxSet)
	diags = append(diags, validateSkippedFields(file, msg, fieldName, fd, rules.SkippedFields)...)
	if fd != nil {
		diags = append(diags, checkTypeRuleMatch(file, msg, fieldName, fd, rules)...)
	}
	diags = append(diags, validateFieldPatterns(file, msg, fieldName, rules, regexMap)...)
	diags = append(diags, validateCompositeFieldRules(file, msg, fieldName, fd, rules, regexMap, ctxSet)...)

	return diags
}

func collectFieldRuleContexts(rules *FieldRules, ctxSet map[string]struct{}) {
	addContextNames(ctxSet, rules.Contexts, rules.SkipContexts)
	for _, celRule := range rules.CEL {
		addContextNames(ctxSet, celRule.Contexts, celRule.SkipContexts)
	}
}

func validateSkippedFields(file, msg, fieldName string, fd protoreflect.FieldDescriptor, skipped []string) []Diagnostic {
	if len(skipped) == 0 {
		return nil
	}
	if fd == nil || fd.Kind() != protoreflect.MessageKind || fd.IsMap() {
		return []Diagnostic{{
			Severity: SeverityError,
			File:     file,
			Message:  msg,
			Field:    fieldName,
			Detail:   "skipped_fields can only be applied to message fields",
		}}
	}
	var diags []Diagnostic
	for _, skipPath := range skipped {
		_, err := resolveNestedPath(fd.Message(), skipPath)
		if err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				Detail:   fmt.Sprintf("invalid skipped_fields entry %q: %v", skipPath, err),
			})
		}
	}

	return diags
}

func validateFieldPatterns(file, msg, fieldName string, rules *FieldRules, regexMap map[string]string) []Diagnostic {
	var diags []Diagnostic
	if rules.String != nil && rules.String.Pattern != nil {
		_, err := regexp.Compile(*rules.String.Pattern)
		if err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				RuleID:   "string.pattern",
				Detail:   fmt.Sprintf("invalid RE2 regex %q: %v", *rules.String.Pattern, err),
			})
		} else {
			rules.String.PatternAssetID = RegisterRegexAsset(regexMap, *rules.String.Pattern)
		}
	}
	if rules.Bytes != nil && rules.Bytes.Pattern != nil {
		_, err := regexp.Compile(*rules.Bytes.Pattern)
		if err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				RuleID:   "bytes.pattern",
				Detail:   fmt.Sprintf("invalid RE2 regex %q: %v", *rules.Bytes.Pattern, err),
			})
		} else {
			rules.Bytes.PatternAssetID = RegisterRegexAsset(regexMap, *rules.Bytes.Pattern)
		}
	}

	return diags
}

func validateCompositeFieldRules(
	file, msg, fieldName string,
	fd protoreflect.FieldDescriptor,
	rules *FieldRules,
	regexMap map[string]string,
	ctxSet map[string]struct{},
) []Diagnostic {
	var diags []Diagnostic
	if rules.Repeated != nil && rules.Repeated.Items != nil {
		diags = append(diags, validateElementFieldRules(file, msg, fieldName+"[]", fd, rules.Repeated.Items, regexMap, ctxSet)...)
	}
	if rules.Map != nil && fd != nil && fd.IsMap() {
		if rules.Map.Keys != nil {
			diags = append(diags, validateFieldRules(file, msg, fieldName+".key", fd.MapKey(), rules.Map.Keys, regexMap, ctxSet)...)
		}
		if rules.Map.Values != nil {
			diags = append(diags, validateFieldRules(file, msg, fieldName+".value", fd.MapValue(), rules.Map.Values, regexMap, ctxSet)...)
		}
	}

	return diags
}

func validateElementFieldRules(
	file, msg, fieldName string,
	repeatedFD protoreflect.FieldDescriptor,
	rules *FieldRules,
	regexMap map[string]string,
	ctxSet map[string]struct{},
) []Diagnostic {
	if rules == nil {
		return nil
	}
	var diags []Diagnostic
	if rules.Repeated != nil || rules.Map != nil {
		diags = append(diags, Diagnostic{
			Severity: SeverityError,
			File:     file,
			Message:  msg,
			Field:    fieldName,
			Detail:   "repeated.items cannot carry nested repeated or map rules",
		})
	}
	if repeatedFD != nil {
		diags = append(diags, checkScalarOrMsgKindMatch(file, msg, fieldName, repeatedFD.Kind(), repeatedMessageFullName(repeatedFD), rules)...)
	}
	diags = append(diags, validateFieldRules(file, msg, fieldName, nil, rules, regexMap, ctxSet)...)

	return diags
}

func repeatedMessageFullName(fd protoreflect.FieldDescriptor) string {
	if fd != nil && fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		return string(fd.Message().FullName())
	}

	return ""
}

func checkTypeRuleMatch(file, msg, fieldName string, fd protoreflect.FieldDescriptor, rules *FieldRules) []Diagnostic {
	if !rules.HasTypeRules() {
		return nil
	}
	if fd.IsMap() {
		if rules.Map == nil {
			return singleErrorDiag(file, msg, fieldName, "map field only accepts map rules")
		}

		return nil
	}
	if fd.Cardinality() == protoreflect.Repeated {
		if rules.Repeated == nil {
			return singleErrorDiag(file, msg, fieldName, "repeated field only accepts repeated rules")
		}

		return nil
	}
	if rules.Repeated != nil {
		return singleErrorDiag(file, msg, fieldName, "repeated rules can only be applied to repeated fields")
	}
	if rules.Map != nil {
		return singleErrorDiag(file, msg, fieldName, "map rules can only be applied to map fields")
	}
	msgName := ""
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		msgName = string(fd.Message().FullName())
	}

	return checkScalarOrMsgKindMatch(file, msg, fieldName, fd.Kind(), msgName, rules)
}

func singleErrorDiag(file, msg, fieldName, detail string) []Diagnostic {
	return []Diagnostic{{
		Severity: SeverityError,
		File:     file,
		Message:  msg,
		Field:    fieldName,
		Detail:   detail,
	}}
}

func checkScalarOrMsgKindMatch(file, msg, fieldName string, kind protoreflect.Kind, msgFullName string, rules *FieldRules) []Diagnostic {
	effKind := kind
	if kind == protoreflect.MessageKind {
		if wk, ok := wrapperKind(msgFullName); ok {
			effKind = wk
		}
	}
	if mismatched := mismatchedRuleKind(effKind, msgFullName, rules); mismatched != "" {
		detail := fmt.Sprintf("%s rules cannot be applied to field of kind %s (%s)", mismatched, kind, msgFullName)

		return singleErrorDiag(file, msg, fieldName, detail)
	}

	return nil
}

func mismatchedRuleKind(effKind protoreflect.Kind, msgFullName string, rules *FieldRules) string {
	if kind := mismatchedNumericRuleKind(effKind, rules); kind != "" {
		return kind
	}

	return mismatchedOtherRuleKind(effKind, msgFullName, rules)
}

func mismatchedNumericRuleKind(effKind protoreflect.Kind, rules *FieldRules) string {
	switch {
	case rules.Float != nil && effKind != protoreflect.FloatKind:
		return rulePrefixFloat
	case rules.Double != nil && effKind != protoreflect.DoubleKind:
		return rulePrefixDouble
	case rules.Int32 != nil && !isInt32Kind(effKind):
		return rules.Int32.RulePrefix
	case rules.Int64 != nil && !isInt64Kind(effKind):
		return rules.Int64.RulePrefix
	case rules.UInt32 != nil && effKind != protoreflect.Uint32Kind && effKind != protoreflect.Fixed32Kind:
		return rules.UInt32.RulePrefix
	case rules.UInt64 != nil && effKind != protoreflect.Uint64Kind && effKind != protoreflect.Fixed64Kind:
		return rules.UInt64.RulePrefix
	default:
		return ""
	}
}

func mismatchedOtherRuleKind(effKind protoreflect.Kind, msgFullName string, rules *FieldRules) string {
	switch {
	case rules.Bool != nil && effKind != protoreflect.BoolKind:
		return "bool"
	case rules.String != nil && effKind != protoreflect.StringKind:
		return "string"
	case rules.Bytes != nil && effKind != protoreflect.BytesKind:
		return "bytes"
	case rules.Enum != nil && effKind != protoreflect.EnumKind:
		return "enum"
	case rules.Any != nil && msgFullName != "google.protobuf.Any":
		return "any"
	case rules.Duration != nil && msgFullName != "google.protobuf.Duration":
		return "duration"
	case rules.Timestamp != nil && msgFullName != "google.protobuf.Timestamp":
		return "timestamp"
	case rules.FieldMask != nil && msgFullName != wellKnownFieldMask:
		return "field_mask"
	default:
		return ""
	}
}

func isInt32Kind(kind protoreflect.Kind) bool {
	return kind == protoreflect.Int32Kind || kind == protoreflect.Sint32Kind || kind == protoreflect.Sfixed32Kind
}

func isInt64Kind(kind protoreflect.Kind) bool {
	return kind == protoreflect.Int64Kind || kind == protoreflect.Sint64Kind || kind == protoreflect.Sfixed64Kind
}

// RegisterRegexAsset assigns a deterministic package-level Go identifier to a regex pattern.
func RegisterRegexAsset(regexMap map[string]string, pattern string) string {
	if id, ok := regexMap[pattern]; ok {
		return id
	}
	sum := sha256.Sum256([]byte(pattern))
	id := "_evRe_" + hex.EncodeToString(sum[:6])
	regexMap[pattern] = id

	return id
}

func finalizeRegexAssets(regexMap map[string]string) []RegexAsset {
	if len(regexMap) == 0 {
		return nil
	}
	assets := make([]RegexAsset, 0, len(regexMap))
	for pat, id := range regexMap {
		assets = append(assets, RegexAsset{ID: id, Pattern: pat})
	}
	sort.Slice(assets, func(i, j int) bool {
		if assets[i].ID != assets[j].ID {
			return assets[i].ID < assets[j].ID
		}

		return assets[i].Pattern < assets[j].Pattern
	})

	return assets
}

// computeTransitiveValidation propagates HasValidation through message reference
// edges using fixed-point iteration so mutually recursive cycles (A <-> B)
// terminate cleanly without recursion limits.
func computeTransitiveValidation(files []*File, msgByFullName map[string]*Message) {
	all := collectAllMessages(files)
	for changed := true; changed; {
		changed = false
		for _, msgIR := range all {
			if msgIR.HasValidation || msgIR.PGVDisabled || msgIR.PGVIgnored {
				continue
			}
			if messageHasValidatedChild(msgIR, msgByFullName) {
				msgIR.HasValidation = true
				changed = true
			}
		}
	}
}

func collectAllMessages(files []*File) []*Message {
	var all []*Message
	var collect func(msgIR *Message)
	collect = func(msgIR *Message) {
		msgIR.HasValidation = msgIR.HasOwnRules
		all = append(all, msgIR)
		for _, nestedMsg := range msgIR.Nested {
			collect(nestedMsg)
		}
	}
	for _, fileIR := range files {
		for _, msgIR := range fileIR.Messages {
			collect(msgIR)
		}
	}

	return all
}

func messageHasValidatedChild(msgIR *Message, msgByFullName map[string]*Message) bool {
	for _, fld := range msgIR.Fields {
		if fld.Rules != nil && (fld.Rules.Ignore == IgnoreAlways || fld.Rules.PGVMessageSkip) {
			continue
		}
		if fld.MessageName == "" || fld.IsWrapper || isWellKnownLeaf(fld.MessageName) {
			continue
		}
		// Cross-file imported messages might validate themselves even if not in targetFiles.
		child, ok := msgByFullName[fld.MessageName]
		if !ok || child.HasValidation {
			return true
		}
	}

	return false
}

func isWellKnownLeaf(fullName string) bool {
	switch fullName {
	case "google.protobuf.Timestamp",
		"google.protobuf.Duration",
		"google.protobuf.Any",
		wellKnownFieldMask,
		"google.protobuf.Empty",
		"google.protobuf.Struct",
		"google.protobuf.Value",
		"google.protobuf.ListValue":
		return true
	default:
		return false
	}
}

type codeAnalyzer struct {
	opts         ExtractOptions
	globalOwners map[string]string
	diags        []Diagnostic
}

func analyzeUniqueCodes(files []*File, opts ExtractOptions) []Diagnostic {
	analyzer := &codeAnalyzer{
		opts:         opts,
		globalOwners: make(map[string]string),
	}
	for _, fileIR := range files {
		exported := make(map[string]CodeDef)
		for _, msgIR := range fileIR.Messages {
			analyzer.walkMessage(fileIR, msgIR, exported)
		}
		fileIR.ExportedCodes = sortedCodeDefs(exported)
	}

	return analyzer.diags
}

func (a *codeAnalyzer) record(fileIR *File, loc, code string, exported map[string]CodeDef) {
	if code == "" {
		return
	}
	if prev, exists := a.globalOwners[code]; exists && prev != loc {
		if a.opts.UniqueCodes != UniqueCodesOff {
			sev := SeverityError
			if a.opts.UniqueCodes == UniqueCodesWarn {
				sev = SeverityWarning
			}
			a.diags = append(a.diags, Diagnostic{
				Severity: sev,
				File:     fileIR.Path,
				Code:     code,
				Detail:   fmt.Sprintf("duplicate custom validation code %q (first defined at %s, also at %s)", code, prev, loc),
			})
		}
	} else {
		a.globalOwners[code] = loc
	}
	constName := GoConstName(code)
	if _, ok := exported[constName]; !ok {
		exported[constName] = CodeDef{
			ConstName: constName,
			Code:      code,
			Location:  loc,
		}
	}
}

func (a *codeAnalyzer) walkMessage(fileIR *File, msgIR *Message, exported map[string]CodeDef) {
	for _, celRule := range msgIR.CEL {
		a.walkCELRuleCode(fileIR, fmt.Sprintf("%s:%s[cel:%s]", fileIR.Path, msgIR.Name, celRule.ID), "", nil, celRule, exported)
	}
	for idx, mo := range msgIR.MessageOneofs {
		if mo.Code != "" {
			mo.Code = applyPrefixIfNeeded(fileIR.CodePrefix, mo.Code)
			a.record(fileIR, fmt.Sprintf("%s:%s[oneof#%d]", fileIR.Path, msgIR.Name, idx), mo.Code, exported)
		}
	}
	for _, oneof := range msgIR.Oneofs {
		if oneof.Code != "" {
			oneof.Code = applyPrefixIfNeeded(fileIR.CodePrefix, oneof.Code)
			a.record(fileIR, fmt.Sprintf("%s:%s.%s", fileIR.Path, msgIR.Name, oneof.Name), oneof.Code, exported)
		}
	}
	for _, fld := range msgIR.Fields {
		a.walkFieldRuleCodes(fileIR, fmt.Sprintf("%s:%s.%s", fileIR.Path, msgIR.Name, fld.Name), fld.Rules, exported)
	}
	for _, nr := range msgIR.NestedRules {
		a.walkFieldRuleCodes(fileIR, fmt.Sprintf("%s:%s.%s", fileIR.Path, msgIR.Name, nr.Path), nr.Rules, exported)
	}
	for _, nestedMsg := range msgIR.Nested {
		a.walkMessage(fileIR, nestedMsg, exported)
	}
}

func (a *codeAnalyzer) walkFieldRuleCodes(fileIR *File, loc string, rules *FieldRules, exported map[string]CodeDef) {
	if rules == nil {
		return
	}
	if rules.Code != "" {
		rules.Code = applyPrefixIfNeeded(fileIR.CodePrefix, rules.Code)
		a.record(fileIR, loc, rules.Code, exported)
	}
	a.walkRuleCodeMap(fileIR, loc, rules.RuleCodes, exported)
	for _, celRule := range rules.CEL {
		a.walkCELRuleCode(fileIR, loc+"[cel:"+celRule.ID+"]", rules.Code, rules.RuleCodes, celRule, exported)
	}
	if rules.Repeated != nil {
		a.walkFieldRuleCodes(fileIR, loc+"[]", rules.Repeated.Items, exported)
	}
	if rules.Map != nil {
		a.walkFieldRuleCodes(fileIR, loc+".key", rules.Map.Keys, exported)
		a.walkFieldRuleCodes(fileIR, loc+".value", rules.Map.Values, exported)
	}
}

func (a *codeAnalyzer) walkRuleCodeMap(fileIR *File, loc string, ruleCodes map[string]string, exported map[string]CodeDef) {
	if len(ruleCodes) == 0 {
		return
	}
	keys := make([]string, 0, len(ruleCodes))
	for key := range ruleCodes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		resolved := applyPrefixIfNeeded(fileIR.CodePrefix, ruleCodes[key])
		ruleCodes[key] = resolved
		a.record(fileIR, loc+"["+key+"]", resolved, exported)
	}
}

func (a *codeAnalyzer) walkCELRuleCode(
	fileIR *File,
	loc, fieldCode string,
	ruleCodes map[string]string,
	celRule *CELRule,
	exported map[string]CodeDef,
) {
	if celRule.CustomCode && celRule.Code != "" {
		celRule.Code = applyPrefixIfNeeded(fileIR.CodePrefix, celRule.Code)
		a.record(fileIR, loc, celRule.Code, exported)

		return
	}
	if celRule.Code == "" {
		celRule.Code, _ = ResolveCode(fileIR.CodePrefix, fieldCode, ruleCodes, celRule.ID)
	}
}

func sortedCodeDefs(exported map[string]CodeDef) []CodeDef {
	defs := make([]CodeDef, 0, len(exported))
	for _, def := range exported {
		defs = append(defs, def)
	}
	slices.SortFunc(defs, func(left, right CodeDef) int {
		return strings.Compare(left.ConstName, right.ConstName)
	})

	return defs
}
