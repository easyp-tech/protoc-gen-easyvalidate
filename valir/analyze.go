package valir

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func analyzeFiles(files []*File, msgByFullName map[string]*Message, opts ExtractOptions) []Diagnostic {
	var diags []Diagnostic

	// 1. Validate message & field rules, hoist regex assets, collect contexts, and mark HasOwnRules.
	for _, f := range files {
		regexMap := make(map[string]string) // pattern -> asset ID
		for _, m := range f.Messages {
			diags = append(diags, analyzeMessageTree(f, m, regexMap)...)
		}
		f.Assets.Regexes = finalizeRegexAssets(regexMap)
	}

	// 2. Compute transitive HasValidation across arbitrary cyclic message graphs (fixed-point).
	computeTransitiveValidation(files, msgByFullName)

	// 3. Validate global uniqueness of custom error codes and populate File.ExportedCodes.
	diags = append(diags, analyzeUniqueCodes(files, opts)...)

	return diags
}

func analyzeMessageTree(f *File, m *Message, regexMap map[string]string) []Diagnostic {
	var diags []Diagnostic

	ctxSet := make(map[string]struct{})
	for _, c := range m.DefaultContexts {
		ctxSet[c] = struct{}{}
	}
	for _, c := range m.CEL {
		for _, n := range c.Contexts {
			ctxSet[n] = struct{}{}
		}
		for _, n := range c.SkipContexts {
			ctxSet[n] = struct{}{}
		}
	}

	// Validate FieldMaskField reference.
	if m.FieldMaskField != "" {
		found := false
		for _, fld := range m.Fields {
			if fld.Name == m.FieldMaskField {
				found = true
				if fld.MessageName != "google.protobuf.FieldMask" {
					diags = append(diags, Diagnostic{
						Severity: SeverityError,
						File:     f.Path,
						Message:  m.Name,
						Field:    fld.Name,
						Detail:   fmt.Sprintf("field_mask_field %q must have type google.protobuf.FieldMask, got %q", m.FieldMaskField, fld.MessageName),
					})
				}
				break
			}
		}
		if !found {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     f.Path,
				Message:  m.Name,
				Detail:   fmt.Sprintf("field_mask_field %q does not exist on message %s", m.FieldMaskField, m.Name),
			})
		}
	}

	// Validate MessageOneofRule field names.
	fieldByName := make(map[string]*Field, len(m.Fields))
	for _, fld := range m.Fields {
		fieldByName[fld.Name] = fld
	}
	for _, mo := range m.MessageOneofs {
		if len(mo.Fields) == 0 {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     f.Path,
				Message:  m.Name,
				Detail:   "message oneof rule must list at least one field",
			})
			continue
		}
		seen := make(map[string]struct{}, len(mo.Fields))
		for _, fn := range mo.Fields {
			if _, ok := fieldByName[fn]; !ok {
				diags = append(diags, Diagnostic{
					Severity: SeverityError,
					File:     f.Path,
					Message:  m.Name,
					Field:    fn,
					Detail:   fmt.Sprintf("message oneof rule references unknown field %q", fn),
				})
			}
			if _, dup := seen[fn]; dup {
				diags = append(diags, Diagnostic{
					Severity: SeverityError,
					File:     f.Path,
					Message:  m.Name,
					Field:    fn,
					Detail:   fmt.Sprintf("message oneof rule lists duplicate field %q", fn),
				})
			}
			seen[fn] = struct{}{}
		}
	}

	// Validate OneofRules contexts.
	for _, o := range m.Oneofs {
		if o.Required {
			m.HasOwnRules = true
		}
		for _, c := range o.Contexts {
			ctxSet[c] = struct{}{}
		}
		for _, c := range o.SkipContexts {
			ctxSet[c] = struct{}{}
		}
	}

	if len(m.CEL) > 0 || len(m.MessageOneofs) > 0 || len(m.NestedRules) > 0 {
		m.HasOwnRules = true
	}

	// Validate NestedFieldRules paths and inner rules.
	for _, nr := range m.NestedRules {
		steps, targetFD, err := resolveNestedPath(m.Descriptor, nr.Path)
		if err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     f.Path,
				Message:  m.Name,
				Field:    nr.Path,
				Detail:   err.Error(),
			})
			continue
		}
		nr.Steps = steps
		diags = append(diags, validateFieldRules(f.Path, m.Name, nr.Path, targetFD, nr.Rules, regexMap, ctxSet)...)
	}

	// Validate direct field rules.
	for _, fld := range m.Fields {
		if fld.Rules == nil {
			continue
		}
		if fld.Rules.HasAnyRule() || len(fld.Rules.SkippedFields) > 0 {
			m.HasOwnRules = true
		}
		diags = append(diags, validateFieldRules(f.Path, m.Name, fld.Name, fld.Descriptor, fld.Rules, regexMap, ctxSet)...)
	}

	if m.PGVDisabled || m.PGVIgnored {
		m.HasOwnRules = false
	}

	m.ContextNames = make([]string, 0, len(ctxSet))
	for c := range ctxSet {
		m.ContextNames = append(m.ContextNames, c)
	}
	sort.Strings(m.ContextNames)
	if len(m.ContextNames) > 64 {
		diags = append(diags, Diagnostic{
			Severity: SeverityError,
			File:     f.Path,
			Message:  m.Name,
			Detail:   fmt.Sprintf("message %s references %d contexts; maximum supported for zero-alloc bitmask is 64", m.Name, len(m.ContextNames)),
		})
	}

	for _, nm := range m.Nested {
		diags = append(diags, analyzeMessageTree(f, nm, regexMap)...)
	}

	return diags
}

func resolveNestedPath(md protoreflect.MessageDescriptor, path string) ([]protoreflect.FieldDescriptor, protoreflect.FieldDescriptor, error) {
	parts := strings.Split(path, ".")
	if len(parts) == 0 {
		return nil, nil, fmt.Errorf("empty nested rule path")
	}
	cur := md
	steps := make([]protoreflect.FieldDescriptor, 0, len(parts))
	for i, part := range parts {
		if cur == nil {
			return nil, nil, fmt.Errorf("nested rule path %q traverses non-message segment before %q", path, part)
		}
		fd := cur.Fields().ByName(protoreflect.Name(part))
		if fd == nil {
			return nil, nil, fmt.Errorf("nested rule path %q: unknown field %q on %s", path, part, cur.FullName())
		}
		steps = append(steps, fd)
		if i < len(parts)-1 {
			if fd.Kind() != protoreflect.MessageKind || fd.Cardinality() == protoreflect.Repeated {
				return nil, nil, fmt.Errorf("nested rule path %q: intermediate segment %q must be a singular message", path, part)
			}
			cur = fd.Message()
		}
	}
	return steps, steps[len(steps)-1], nil
}

func validateFieldRules(
	file, msg, fieldName string,
	fd protoreflect.FieldDescriptor,
	r *FieldRules,
	regexMap map[string]string,
	ctxSet map[string]struct{},
) []Diagnostic {
	if r == nil {
		return nil
	}
	var diags []Diagnostic

	for _, c := range r.Contexts {
		ctxSet[c] = struct{}{}
	}
	for _, c := range r.SkipContexts {
		ctxSet[c] = struct{}{}
	}
	for _, cel := range r.CEL {
		for _, c := range cel.Contexts {
			ctxSet[c] = struct{}{}
		}
		for _, c := range cel.SkipContexts {
			ctxSet[c] = struct{}{}
		}
	}

	if len(r.SkippedFields) > 0 {
		if fd == nil || fd.Kind() != protoreflect.MessageKind || fd.IsMap() {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				Detail:   "skipped_fields can only be applied to message fields",
			})
		} else {
			for _, sp := range r.SkippedFields {
				if _, _, err := resolveNestedPath(fd.Message(), sp); err != nil {
					diags = append(diags, Diagnostic{
						Severity: SeverityError,
						File:     file,
						Message:  msg,
						Field:    fieldName,
						Detail:   fmt.Sprintf("invalid skipped_fields entry %q: %v", sp, err),
					})
				}
			}
		}
	}

	if fd != nil {
		diags = append(diags, checkTypeRuleMatch(file, msg, fieldName, fd, r)...)
	}

	if r.String != nil && r.String.Pattern != nil {
		if _, err := regexp.Compile(*r.String.Pattern); err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				RuleID:   "string.pattern",
				Detail:   fmt.Sprintf("invalid RE2 regex %q: %v", *r.String.Pattern, err),
			})
		} else {
			r.String.PatternAssetID = RegisterRegexAsset(regexMap, *r.String.Pattern)
		}
	}
	if r.Bytes != nil && r.Bytes.Pattern != nil {
		if _, err := regexp.Compile(*r.Bytes.Pattern); err != nil {
			diags = append(diags, Diagnostic{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				RuleID:   "bytes.pattern",
				Detail:   fmt.Sprintf("invalid RE2 regex %q: %v", *r.Bytes.Pattern, err),
			})
		} else {
			r.Bytes.PatternAssetID = RegisterRegexAsset(regexMap, *r.Bytes.Pattern)
		}
	}

	if r.Repeated != nil && r.Repeated.Items != nil {
		// Validate items rules against the scalar/message kind of the repeated element.
		diags = append(diags, validateElementFieldRules(file, msg, fieldName+"[]", fd, r.Repeated.Items, regexMap, ctxSet)...)
	}
	if r.Map != nil {
		if r.Map.Keys != nil && fd != nil && fd.IsMap() {
			diags = append(diags, validateFieldRules(file, msg, fieldName+".key", fd.MapKey(), r.Map.Keys, regexMap, ctxSet)...)
		}
		if r.Map.Values != nil && fd != nil && fd.IsMap() {
			diags = append(diags, validateFieldRules(file, msg, fieldName+".value", fd.MapValue(), r.Map.Values, regexMap, ctxSet)...)
		}
	}

	return diags
}

func validateElementFieldRules(
	file, msg, fieldName string,
	repeatedFD protoreflect.FieldDescriptor,
	r *FieldRules,
	regexMap map[string]string,
	ctxSet map[string]struct{},
) []Diagnostic {
	if r == nil {
		return nil
	}
	var diags []Diagnostic
	if r.Repeated != nil || r.Map != nil {
		diags = append(diags, Diagnostic{
			Severity: SeverityError,
			File:     file,
			Message:  msg,
			Field:    fieldName,
			Detail:   "repeated.items cannot carry nested repeated or map rules",
		})
	}
	if repeatedFD != nil {
		diags = append(diags, checkScalarOrMsgKindMatch(file, msg, fieldName, repeatedFD.Kind(), repeatedMessageFullName(repeatedFD), r)...)
	}
	// Validate inner patterns & contexts.
	diags = append(diags, validateFieldRules(file, msg, fieldName, nil, r, regexMap, ctxSet)...)
	return diags
}

func repeatedMessageFullName(fd protoreflect.FieldDescriptor) string {
	if fd != nil && fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		return string(fd.Message().FullName())
	}
	return ""
}

func checkTypeRuleMatch(file, msg, fieldName string, fd protoreflect.FieldDescriptor, r *FieldRules) []Diagnostic {
	if !r.HasTypeRules() {
		return nil
	}
	if fd.IsMap() {
		if r.Map == nil {
			return []Diagnostic{{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				Detail:   "map field only accepts map rules",
			}}
		}
		return nil
	}
	if fd.Cardinality() == protoreflect.Repeated {
		if r.Repeated == nil {
			return []Diagnostic{{
				Severity: SeverityError,
				File:     file,
				Message:  msg,
				Field:    fieldName,
				Detail:   "repeated field only accepts repeated rules",
			}}
		}
		return nil
	}
	if r.Repeated != nil {
		return []Diagnostic{{
			Severity: SeverityError,
			File:     file,
			Message:  msg,
			Field:    fieldName,
			Detail:   "repeated rules can only be applied to repeated fields",
		}}
	}
	if r.Map != nil {
		return []Diagnostic{{
			Severity: SeverityError,
			File:     file,
			Message:  msg,
			Field:    fieldName,
			Detail:   "map rules can only be applied to map fields",
		}}
	}
	msgName := ""
	if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
		msgName = string(fd.Message().FullName())
	}
	return checkScalarOrMsgKindMatch(file, msg, fieldName, fd.Kind(), msgName, r)
}

func checkScalarOrMsgKindMatch(file, msg, fieldName string, kind protoreflect.Kind, msgFullName string, r *FieldRules) []Diagnostic {
	effKind := kind
	if kind == protoreflect.MessageKind {
		if wk, ok := wrapperKind(msgFullName); ok {
			effKind = wk
		}
	}

	mismatch := func(ruleKind string) []Diagnostic {
		return []Diagnostic{{
			Severity: SeverityError,
			File:     file,
			Message:  msg,
			Field:    fieldName,
			Detail:   fmt.Sprintf("%s rules cannot be applied to field of kind %s (%s)", ruleKind, kind, msgFullName),
		}}
	}

	switch {
	case r.Float != nil && effKind != protoreflect.FloatKind:
		return mismatch("float")
	case r.Double != nil && effKind != protoreflect.DoubleKind:
		return mismatch("double")
	case r.Int32 != nil && effKind != protoreflect.Int32Kind && effKind != protoreflect.Sint32Kind && effKind != protoreflect.Sfixed32Kind:
		return mismatch(r.Int32.RulePrefix)
	case r.Int64 != nil && effKind != protoreflect.Int64Kind && effKind != protoreflect.Sint64Kind && effKind != protoreflect.Sfixed64Kind:
		return mismatch(r.Int64.RulePrefix)
	case r.UInt32 != nil && effKind != protoreflect.Uint32Kind && effKind != protoreflect.Fixed32Kind:
		return mismatch(r.UInt32.RulePrefix)
	case r.UInt64 != nil && effKind != protoreflect.Uint64Kind && effKind != protoreflect.Fixed64Kind:
		return mismatch(r.UInt64.RulePrefix)
	case r.Bool != nil && effKind != protoreflect.BoolKind:
		return mismatch("bool")
	case r.String != nil && effKind != protoreflect.StringKind:
		return mismatch("string")
	case r.Bytes != nil && effKind != protoreflect.BytesKind:
		return mismatch("bytes")
	case r.Enum != nil && effKind != protoreflect.EnumKind:
		return mismatch("enum")
	case r.Any != nil && msgFullName != "google.protobuf.Any":
		return mismatch("any")
	case r.Duration != nil && msgFullName != "google.protobuf.Duration":
		return mismatch("duration")
	case r.Timestamp != nil && msgFullName != "google.protobuf.Timestamp":
		return mismatch("timestamp")
	case r.FieldMask != nil && msgFullName != "google.protobuf.FieldMask":
		return mismatch("field_mask")
	}
	return nil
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
	var all []*Message
	var collect func(m *Message)
	collect = func(m *Message) {
		m.HasValidation = m.HasOwnRules
		all = append(all, m)
		for _, nm := range m.Nested {
			collect(nm)
		}
	}
	for _, f := range files {
		for _, m := range f.Messages {
			collect(m)
		}
	}

	changed := true
	for changed {
		changed = false
		for _, m := range all {
			if m.HasValidation || m.PGVDisabled || m.PGVIgnored {
				continue
			}
			for _, fld := range m.Fields {
				if fld.Rules != nil && (fld.Rules.Ignore == IgnoreAlways || fld.Rules.PGVMessageSkip) {
					continue
				}
				if fld.MessageName == "" || fld.IsWrapper || isWellKnownLeaf(fld.MessageName) {
					continue
				}
				// Cross-file imported messages might validate themselves even if not in targetFiles.
				child, ok := msgByFullName[fld.MessageName]
				if !ok || child.HasValidation {
					m.HasValidation = true
					changed = true
					break
				}
			}
		}
	}
}

func isWellKnownLeaf(fullName string) bool {
	switch fullName {
	case "google.protobuf.Timestamp",
		"google.protobuf.Duration",
		"google.protobuf.Any",
		"google.protobuf.FieldMask",
		"google.protobuf.Empty",
		"google.protobuf.Struct",
		"google.protobuf.Value",
		"google.protobuf.ListValue":
		return true
	default:
		return false
	}
}

func analyzeUniqueCodes(files []*File, opts ExtractOptions) []Diagnostic {
	var diags []Diagnostic
	globalOwners := make(map[string]string) // custom code -> first location

	recordCode := func(f *File, loc, code string, exported map[string]CodeDef) {
		if code == "" {
			return
		}
		if prev, exists := globalOwners[code]; exists && prev != loc {
			if opts.UniqueCodes != UniqueCodesOff {
				sev := SeverityError
				if opts.UniqueCodes == UniqueCodesWarn {
					sev = SeverityWarning
				}
				diags = append(diags, Diagnostic{
					Severity: sev,
					File:     f.Path,
					Code:     code,
					Detail:   fmt.Sprintf("duplicate custom validation code %q (first defined at %s, also at %s)", code, prev, loc),
				})
			}
		} else {
			globalOwners[code] = loc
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

	var walkMsg func(f *File, m *Message, exported map[string]CodeDef)
	walkMsg = func(f *File, m *Message, exported map[string]CodeDef) {
		for _, c := range m.CEL {
			if c.CustomCode && c.Code != "" {
				resolved := applyPrefixIfNeeded(f.CodePrefix, c.Code)
				c.Code = resolved
				recordCode(f, fmt.Sprintf("%s:%s[cel:%s]", f.Path, m.Name, c.ID), resolved, exported)
			} else if c.Code == "" {
				c.Code, _ = ResolveCode(f.CodePrefix, "", nil, c.ID)
			}
		}
		for i, mo := range m.MessageOneofs {
			if mo.Code != "" {
				mo.Code = applyPrefixIfNeeded(f.CodePrefix, mo.Code)
				recordCode(f, fmt.Sprintf("%s:%s[oneof#%d]", f.Path, m.Name, i), mo.Code, exported)
			}
		}
		for _, o := range m.Oneofs {
			if o.Code != "" {
				o.Code = applyPrefixIfNeeded(f.CodePrefix, o.Code)
				recordCode(f, fmt.Sprintf("%s:%s.%s", f.Path, m.Name, o.Name), o.Code, exported)
			}
		}
		for _, fld := range m.Fields {
			if fld.Rules == nil {
				continue
			}
			loc := fmt.Sprintf("%s:%s.%s", f.Path, m.Name, fld.Name)
			walkFieldRuleCodes(f, loc, fld.Rules, exported, recordCode)
		}
		for _, nr := range m.NestedRules {
			if nr.Rules == nil {
				continue
			}
			loc := fmt.Sprintf("%s:%s.%s", f.Path, m.Name, nr.Path)
			walkFieldRuleCodes(f, loc, nr.Rules, exported, recordCode)
		}
		for _, nm := range m.Nested {
			walkMsg(f, nm, exported)
		}
	}

	for _, f := range files {
		exported := make(map[string]CodeDef)
		for _, m := range f.Messages {
			walkMsg(f, m, exported)
		}
		defs := make([]CodeDef, 0, len(exported))
		for _, def := range exported {
			defs = append(defs, def)
		}
		slices.SortFunc(defs, func(a, b CodeDef) int {
			return strings.Compare(a.ConstName, b.ConstName)
		})
		f.ExportedCodes = defs
	}

	return diags
}

func walkFieldRuleCodes(
	f *File,
	loc string,
	r *FieldRules,
	exported map[string]CodeDef,
	record func(f *File, loc, code string, exported map[string]CodeDef),
) {
	if r == nil {
		return
	}
	if r.Code != "" {
		r.Code = applyPrefixIfNeeded(f.CodePrefix, r.Code)
		record(f, loc, r.Code, exported)
	}
	if len(r.RuleCodes) > 0 {
		keys := make([]string, 0, len(r.RuleCodes))
		for k := range r.RuleCodes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			c := applyPrefixIfNeeded(f.CodePrefix, r.RuleCodes[k])
			r.RuleCodes[k] = c
			record(f, loc+"["+k+"]", c, exported)
		}
	}
	for _, c := range r.CEL {
		if c.CustomCode && c.Code != "" {
			c.Code = applyPrefixIfNeeded(f.CodePrefix, c.Code)
			record(f, loc+"[cel:"+c.ID+"]", c.Code, exported)
		} else if c.Code == "" {
			c.Code, _ = ResolveCode(f.CodePrefix, r.Code, r.RuleCodes, c.ID)
		}
	}
	if r.Repeated != nil && r.Repeated.Items != nil {
		walkFieldRuleCodes(f, loc+"[]", r.Repeated.Items, exported, record)
	}
	if r.Map != nil {
		if r.Map.Keys != nil {
			walkFieldRuleCodes(f, loc+".key", r.Map.Keys, exported, record)
		}
		if r.Map.Values != nil {
			walkFieldRuleCodes(f, loc+".value", r.Map.Values, exported, record)
		}
	}
}
