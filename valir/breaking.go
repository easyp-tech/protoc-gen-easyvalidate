package valir

import (
	"fmt"
	"slices"
)

// BreakingFinding describes a backward-incompatible tightening or code change
// between two versions of validation rules on the same schema.
type BreakingFinding struct {
	File    string
	Message string
	Field   string
	RuleID  string
	Reason  string
}

func (b BreakingFinding) String() string {
	return fmt.Sprintf("%s:%s.%s [%s]: %s", b.File, b.Message, b.Field, b.RuleID, b.Reason)
}

// Diff compares previous and current IR versions of a proto file and returns all
// validation-rule breaking changes (tightened constraints, newly required fields,
// narrowed allow-lists, expanded deny-lists, or altered custom error codes).
// Relaxing a constraint is never reported as breaking.
func Diff(prev, curr *File) []BreakingFinding {
	if prev == nil || curr == nil {
		return nil
	}
	prevMsgs := indexMessages(prev.Messages)
	currMsgs := indexMessages(curr.Messages)

	var findings []BreakingFinding
	for fullName, pm := range prevMsgs {
		cm, ok := currMsgs[fullName]
		if !ok {
			continue
		}
		findings = append(findings, diffMessage(curr.Path, pm, cm)...)
	}

	return findings
}

func indexMessages(msgs []*Message) map[string]*Message {
	out := make(map[string]*Message)
	var walk func(msg *Message)
	walk = func(msg *Message) {
		out[msg.FullName] = msg
		for _, nested := range msg.Nested {
			walk(nested)
		}
	}
	for _, msg := range msgs {
		walk(msg)
	}

	return out
}

func diffMessage(file string, pm, cm *Message) []BreakingFinding {
	findings := diffMessageOneofs(file, pm, cm)
	findings = append(findings, diffMessageCEL(file, pm, cm)...)
	findings = append(findings, diffMessageFields(file, pm, cm)...)

	return findings
}

func diffMessageOneofs(file string, pm, cm *Message) []BreakingFinding {
	prevOneofs := make(map[string]*Oneof, len(pm.Oneofs))
	for _, oneof := range pm.Oneofs {
		prevOneofs[oneof.Name] = oneof
	}
	var findings []BreakingFinding
	for _, co := range cm.Oneofs {
		po, ok := prevOneofs[co.Name]
		if !ok {
			continue
		}
		if !po.Required && co.Required {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				Field:   co.Name,
				RuleID:  "oneof.required",
				Reason:  "oneof changed from optional to required",
			})
		}
		if po.Code != "" && co.Code != po.Code {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				Field:   co.Name,
				RuleID:  "oneof.code",
				Reason:  fmt.Sprintf("custom error code changed from %q to %q", po.Code, co.Code),
			})
		}
	}

	return findings
}

func diffMessageCEL(file string, pm, cm *Message) []BreakingFinding {
	prevCEL := make(map[string]string, len(pm.CEL))
	for _, celRule := range pm.CEL {
		prevCEL[celRule.ID] = celRule.Expression
	}
	var findings []BreakingFinding
	for _, cc := range cm.CEL {
		oldExpr, ok := prevCEL[cc.ID]
		if !ok {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				RuleID:  cc.ID,
				Reason:  "new message-level CEL validation rule added",
			})
		} else if oldExpr != cc.Expression {
			findings = append(findings, BreakingFinding{
				File:    file,
				Message: cm.Name,
				RuleID:  cc.ID,
				Reason:  "message-level CEL expression modified",
			})
		}
	}

	return findings
}

func diffMessageFields(file string, pm, cm *Message) []BreakingFinding {
	prevFields := make(map[int32]*Field, len(pm.Fields))
	for _, fld := range pm.Fields {
		prevFields[fld.Number] = fld
	}
	var findings []BreakingFinding
	for _, cf := range cm.Fields {
		pf, ok := prevFields[cf.Number]
		if !ok {
			continue
		}
		findings = append(findings, diffFieldRules(file, cm.Name, cf.Name, pf.Rules, cf.Rules)...)
	}

	return findings
}

func diffFieldRules(file, msg, field string, prev, curr *FieldRules) []BreakingFinding {
	if curr == nil {
		return nil
	}
	if prev == nil {
		prev = &FieldRules{}
	}
	var findings []BreakingFinding
	add := func(ruleID, reason string) {
		findings = append(findings, BreakingFinding{
			File:    file,
			Message: msg,
			Field:   field,
			RuleID:  ruleID,
			Reason:  reason,
		})
	}

	diffFieldMetaRules(add, prev, curr)
	diffFieldCELRules(add, prev.CEL, curr.CEL)
	diffStringRules(add, prev.String, curr.String)
	findings = append(findings, diffAllNumericRules(file, msg, field, prev, curr)...)
	diffEnumRules(add, prev.Enum, curr.Enum)
	findings = append(findings, diffCollectionRules(add, file, msg, field, prev, curr)...)
	diffAnyRules(add, prev.Any, curr.Any)

	return findings
}

func diffFieldMetaRules(add func(string, string), prev, curr *FieldRules) {
	if !prev.Required && curr.Required {
		add("required", "field changed from optional to required")
	}
	diffFieldIgnoreTightening(add, prev.Ignore, curr.Ignore)
	if prev.Code != "" && curr.Code != prev.Code {
		add("code", fmt.Sprintf("custom error code changed from %q to %q", prev.Code, curr.Code))
	}
	for key, oldCode := range prev.RuleCodes {
		if curr.RuleCodes[key] != oldCode {
			add(key, fmt.Sprintf("custom rule_code changed from %q to %q", oldCode, curr.RuleCodes[key]))
		}
	}
}

func diffFieldIgnoreTightening(add func(string, string), prev, curr IgnoreMode) {
	if prev == IgnoreAlways && curr != IgnoreAlways {
		add("ignore", "field validation was previously IGNORE_ALWAYS and is now enforced")
	}
	if prev == IgnoreIfZeroValue && curr == IgnoreUnspecified {
		add("ignore", "field ignore tightened from IGNORE_IF_ZERO_VALUE to enforced on zero value")
	}
}

func diffFieldCELRules(add func(string, string), prevCEL, currCEL []*CELRule) {
	prevByID := make(map[string]string, len(prevCEL))
	for _, celRule := range prevCEL {
		prevByID[celRule.ID] = celRule.Expression
	}
	for _, cc := range currCEL {
		oldExpr, ok := prevByID[cc.ID]
		if !ok {
			add(cc.ID, "new field-level CEL rule added")
		} else if oldExpr != cc.Expression {
			add(cc.ID, "field-level CEL expression modified")
		}
	}
}

func diffStringRules(add func(string, string), prev, curr *StringRules) {
	if curr == nil {
		return
	}
	if prev == nil {
		prev = &StringRules{}
	}
	diffStringBounds(add, prev, curr)
	diffStringMatchers(add, prev, curr)
	diffStringFormats(add, prev, curr)
}

func diffStringBounds(add func(string, string), prev, curr *StringRules) {
	checkPtrChanged(add, "string.const", "string.const added or changed", prev.Const, curr.Const)
	checkPtrChanged(add, "string.len", "string.len added or changed", prev.Len, curr.Len)
	checkMinTightened(add, "string.min_len", prev.MinLen, curr.MinLen)
	checkMaxTightened(add, "string.max_len", prev.MaxLen, curr.MaxLen)
	checkMinTightened(add, "string.min_bytes", prev.MinBytes, curr.MinBytes)
	checkMaxTightened(add, "string.max_bytes", prev.MaxBytes, curr.MaxBytes)
}

func diffStringMatchers(add func(string, string), prev, curr *StringRules) {
	checkPtrChanged(add, "string.pattern", "string.pattern added or modified", prev.Pattern, curr.Pattern)
	checkPtrChanged(add, "string.prefix", "string.prefix added or modified", prev.Prefix, curr.Prefix)
	checkPtrChanged(add, "string.suffix", "string.suffix added or modified", prev.Suffix, curr.Suffix)
	checkPtrChanged(add, "string.contains", "string.contains added or modified", prev.Contains, curr.Contains)
	checkPtrChanged(add, "string.not_contains", "string.not_contains added or modified", prev.NotContains, curr.NotContains)
	diffSliceAllowDeny(add, "string", prev.In, curr.In, prev.NotIn, curr.NotIn)
}

func diffStringFormats(add func(string, string), prev, curr *StringRules) {
	checkBoolTightened(add, "string.email", prev.Email, curr.Email)
	checkBoolTightened(add, "string.hostname", prev.Hostname, curr.Hostname)
	checkBoolTightened(add, "string.ip", prev.IP, curr.IP)
	checkBoolTightened(add, "string.ipv4", prev.IPv4, curr.IPv4)
	checkBoolTightened(add, "string.ipv6", prev.IPv6, curr.IPv6)
	checkBoolTightened(add, "string.uri", prev.URI, curr.URI)
	checkBoolTightened(add, "string.uri_ref", prev.URIRef, curr.URIRef)
	checkBoolTightened(add, "string.address", prev.Address, curr.Address)
	checkBoolTightened(add, "string.uuid", prev.UUID, curr.UUID)
	checkBoolTightened(add, "string.tuuid", prev.TUUID, curr.TUUID)
	checkBoolTightened(add, "string.ulid", prev.ULID, curr.ULID)
	checkBoolTightened(add, "string.host_and_port", prev.HostAndPort, curr.HostAndPort)
	checkBoolTightened(add, "string.ip_prefix", prev.IPPrefix, curr.IPPrefix)
	checkBoolTightened(add, "string.protobuf_fqn", prev.ProtobufFQN, curr.ProtobufFQN)
}

func diffAllNumericRules(file, msg, field string, prev, curr *FieldRules) []BreakingFinding {
	findings := diffNumeric(file, msg, field, prev.Float, curr.Float)
	findings = append(findings, diffNumeric(file, msg, field, prev.Double, curr.Double)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.Int32, curr.Int32)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.Int64, curr.Int64)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.UInt32, curr.UInt32)...)
	findings = append(findings, diffNumeric(file, msg, field, prev.UInt64, curr.UInt64)...)

	return findings
}

func diffEnumRules(add func(string, string), prev, curr *EnumRules) {
	if curr == nil {
		return
	}
	if prev == nil {
		prev = &EnumRules{}
	}
	checkPtrChanged(add, "enum.const", "enum.const added or changed", prev.Const, curr.Const)
	checkBoolTightened(add, "enum.defined_only", prev.DefinedOnly, curr.DefinedOnly)
	diffSliceAllowDeny(add, "enum", prev.In, curr.In, prev.NotIn, curr.NotIn)
}

func diffCollectionRules(add func(string, string), file, msg, field string, prev, curr *FieldRules) []BreakingFinding {
	var findings []BreakingFinding
	if curr.Repeated != nil {
		pr := prev.Repeated
		if pr == nil {
			pr = &RepeatedRules{}
		}
		cr := curr.Repeated
		checkMinTightened(add, "repeated.min_items", pr.MinItems, cr.MinItems)
		checkMaxTightened(add, "repeated.max_items", pr.MaxItems, cr.MaxItems)
		checkBoolTightened(add, "repeated.unique", pr.Unique, cr.Unique)
		findings = append(findings, diffFieldRules(file, msg, field+"[]", pr.Items, cr.Items)...)
	}
	if curr.Map != nil {
		pm := prev.Map
		if pm == nil {
			pm = &MapRules{}
		}
		cm := curr.Map
		checkMinTightened(add, "map.min_pairs", pm.MinPairs, cm.MinPairs)
		checkMaxTightened(add, "map.max_pairs", pm.MaxPairs, cm.MaxPairs)
		findings = append(findings, diffFieldRules(file, msg, field+".key", pm.Keys, cm.Keys)...)
		findings = append(findings, diffFieldRules(file, msg, field+".value", pm.Values, cm.Values)...)
	}

	return findings
}

func diffAnyRules(add func(string, string), prev, curr *AnyRules) {
	if curr == nil {
		return
	}
	if prev == nil {
		prev = &AnyRules{}
	}
	diffSliceAllowDeny(add, "any", prev.In, curr.In, prev.NotIn, curr.NotIn)
}

func diffNumeric[T NumericType](file, msg, field string, prev, curr *NumericRules[T]) []BreakingFinding {
	if curr == nil {
		return nil
	}
	if prev == nil {
		prev = &NumericRules[T]{RulePrefix: curr.RulePrefix}
	}
	prefix := curr.RulePrefix
	var findings []BreakingFinding
	add := func(ruleID, reason string) {
		findings = append(findings, BreakingFinding{File: file, Message: msg, Field: field, RuleID: ruleID, Reason: reason})
	}
	checkPtrChanged(add, prefix+".const", "const added or changed", prev.Const, curr.Const)
	checkUpperBoundTightened(add, prefix+".lt", "upper bound lt", prev.Lt, curr.Lt)
	checkUpperBoundTightened(add, prefix+".lte", "upper bound lte", prev.Lte, curr.Lte)
	checkLowerBoundTightened(add, prefix+".gt", "lower bound gt", prev.Gt, curr.Gt)
	checkLowerBoundTightened(add, prefix+".gte", "lower bound gte", prev.Gte, curr.Gte)
	if curr.Finite != nil && *curr.Finite && (prev.Finite == nil || !*prev.Finite) {
		add(prefix+".finite", "finite requirement added")
	}
	diffSliceAllowDeny(add, prefix, prev.In, curr.In, prev.NotIn, curr.NotIn)

	return findings
}

func checkPtrChanged[T comparable](add func(string, string), ruleID, reason string, prev, curr *T) {
	if curr != nil && (prev == nil || *prev != *curr) {
		add(ruleID, reason)
	}
}

func checkMinTightened(add func(string, string), ruleID string, prev, curr *uint64) {
	if curr != nil && (prev == nil || *curr > *prev) {
		add(ruleID, fmt.Sprintf("%s tightened to %d", ruleID, *curr))
	}
}

func checkMaxTightened(add func(string, string), ruleID string, prev, curr *uint64) {
	if curr != nil && (prev == nil || *curr < *prev) {
		add(ruleID, fmt.Sprintf("%s tightened to %d", ruleID, *curr))
	}
}

func checkUpperBoundTightened[T NumericType](add func(string, string), ruleID, label string, prev, curr *T) {
	if curr != nil && (prev == nil || *curr < *prev) {
		add(ruleID, fmt.Sprintf("%s tightened to %v", label, *curr))
	}
}

func checkLowerBoundTightened[T NumericType](add func(string, string), ruleID, label string, prev, curr *T) {
	if curr != nil && (prev == nil || *curr > *prev) {
		add(ruleID, fmt.Sprintf("%s tightened to %v", label, *curr))
	}
}

func checkBoolTightened(add func(string, string), ruleID string, prev, curr bool) {
	if !prev && curr {
		add(ruleID, "constraint added")
	}
}

func diffSliceAllowDeny[T comparable](add func(string, string), prefix string, prevIn, currIn, prevNotIn, currNotIn []T) {
	if len(currIn) > 0 {
		if len(prevIn) == 0 {
			add(prefix+".in", "allow-list constraint added")
		} else {
			for _, item := range prevIn {
				if !slices.Contains(currIn, item) {
					add(prefix+".in", fmt.Sprintf("allowed value %v removed from in-list", item))

					break
				}
			}
		}
	}
	for _, item := range currNotIn {
		if !slices.Contains(prevNotIn, item) {
			add(prefix+".not_in", fmt.Sprintf("value %v added to not_in-list", item))

			break
		}
	}
}
